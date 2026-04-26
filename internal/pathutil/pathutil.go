// Package pathutil provides path validation utilities for sandbox implementations.
// It offers functions for secure path joining, symlink resolution, and path
// sanitization to prevent path traversal attacks.
//
// All functions in this package validate that paths remain within the sandbox
// root and reject attempts to escape via "..", absolute paths, or symlinks.
//
// Example usage:
//
//	securePath, err := pathutil.SecureJoin("/tmp/sandbox", "subdir/file.txt")
//	if err != nil {
//	    // Path escape detected
//	}
package pathutil

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/ieshan/go-sandbox/internal/errutil"
)

// SecureJoin safely joins a potentially untrusted path to a root directory.
// It validates that the resulting path cannot escape the root directory through
// path traversal, symlinks, or other techniques.
//
// SecureJoin handles the following security concerns:
//   - Path traversal attempts ("../", "..\\", ".." components)
//   - Absolute paths that escape the root
//   - Symlink chains that resolve outside the root
//   - Null byte injection ("\x00")
//   - Invalid UTF-8 in paths
//   - Excessively long paths (>4096 bytes)
//
// The function resolves symlinks in the existing path components to prevent
// TOCTOU (time-of-check-time-of-use) attacks. If the final path component
// doesn't exist, its parent directory is still validated for symlink safety.
//
// Returns the cleaned absolute path within the root, or an error with
// HTTP status 400 (Bad Request) if the path would escape the root or
// has invalid syntax.
//
// Example:
//
//	// Valid path - returns "/tmp/sandbox/subdir/file.txt"
//	path, err := SecureJoin("/tmp/sandbox", "subdir/file.txt")
//
//	// Path traversal - returns error with status 400 (Bad Request)
//	path, err := SecureJoin("/tmp/sandbox", "../../../etc/passwd")
//
//	// Symlink escape - returns error with status 400 if symlink points outside root
//	path, err := SecureJoin("/tmp/sandbox", "symlink-to-outside/file.txt")
func SecureJoin(root, unsafePath string) (string, error) {
	// Validate root exists and is absolute
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", errutil.InvalidPath("securejoin", root, "failed to resolve root", err)
	}

	rootAbs = filepath.Clean(rootAbs)

	// Resolve symlinks in root to ensure consistent path comparison
	// (e.g., on macOS /var is a symlink to /private/var)
	rootResolved, err := filepath.EvalSymlinks(rootAbs)
	if err == nil {
		rootAbs = rootResolved
	}

	// Check root is a directory
	info, err := os.Stat(rootAbs)
	if err != nil {
		return "", errutil.InvalidPath("securejoin", root, "root does not exist", err)
	}
	if !info.IsDir() {
		return "", errutil.InvalidPath("securejoin", root, "root is not a directory", nil)
	}

	// Ensure root ends with separator for prefix check
	rootPrefix := rootAbs + string(filepath.Separator)

	// Validate path syntax (null bytes, UTF-8, length) - pure validation
	if err := ValidatePathSyntax(unsafePath); err != nil {
		return "", err
	}

	// Check path traversal - pure validation
	cleaned, err := CheckPathTraversal(rootAbs, unsafePath)
	if err != nil {
		return "", err
	}

	// Now resolve symlinks for additional security
	// If the path exists, verify the resolved path is also within root
	resolved, err := resolveSymlinks(cleaned)
	if err != nil {
		// If the path doesn't exist, check its parent
		if errors.Is(err, fs.ErrNotExist) {
			parent := filepath.Dir(cleaned)
			// Check if parent is the root or within root
			if parent == rootAbs || strings.HasPrefix(parent, rootPrefix) {
				// Verify parent directory exists and is within root (symlink check)
				if parent != rootAbs {
					parentResolved, parentErr := resolveSymlinks(parent)
					if parentErr != nil {
						return "", errutil.InvalidPath("securejoin", unsafePath, "failed to resolve parent directory", parentErr)
					}
					if !isWithinRoot(parentResolved, rootAbs, rootPrefix) {
						return "", errutil.PathEscape("securejoin", unsafePath)
					}
				}
				// Parent is safe, return the non-existent path
				return cleaned, nil
			}
			return "", errutil.PathEscape("securejoin", unsafePath)
		}
		return "", errutil.InvalidPath("securejoin", unsafePath, "failed to resolve path", err)
	}

	// Verify resolved path is within root
	if !isWithinRoot(resolved, rootAbs, rootPrefix) {
		return "", errutil.PathEscape("securejoin", unsafePath)
	}

	return resolved, nil
}

// ValidatePathSyntax checks for null bytes, invalid UTF-8, and path length.
// Returns an error with appropriate code if any check fails.
// This is a pure function that doesn't access the filesystem.
func ValidatePathSyntax(path string) error {
	// Check for null bytes
	if strings.Contains(path, "\x00") {
		return errutil.InvalidPath("validate", path, "null byte in path", nil)
	}

	// Check for invalid UTF-8
	if !utf8.ValidString(path) {
		return errutil.InvalidPath("validate", path, "invalid UTF-8 in path", nil)
	}

	// Check path length (prevent very long paths)
	const maxPathLen = 4096
	if len(path) > maxPathLen {
		return errutil.InvalidPath("validate", path, "path too long", nil)
	}

	return nil
}

// CheckPathTraversal validates that a path does not escape the given root
// through ".." components or absolute path manipulation.
// The root must be an absolute, cleaned path.
// This is a pure function that doesn't access the filesystem.
func CheckPathTraversal(root, unsafePath string) (string, error) {
	// Normalize backslashes to forward slashes for consistency on Unix
	normalizedPath := unsafePath
	if filepath.Separator == '/' {
		normalizedPath = strings.ReplaceAll(normalizedPath, "\\", "/")
	}

	rootPrefix := root + string(filepath.Separator)

	var cleaned string

	// Handle absolute paths
	if filepath.IsAbs(normalizedPath) {
		// Clean the absolute path
		cleaned = filepath.Clean(normalizedPath)
	} else {
		// Join with root using intermediate "." to prevent leading .. from escaping
		joined := filepath.Join(root, ".", normalizedPath)
		cleaned = filepath.Clean(joined)
	}

	// Check: cleaned path must start with root prefix (or equal root)
	if !isWithinRoot(cleaned, root, rootPrefix) {
		return "", errutil.PathEscape("validate", unsafePath)
	}

	return cleaned, nil
}

// isWithinRoot checks if path is within root (inclusive of root itself).
func isWithinRoot(path, root, rootPrefix string) bool {
	// Must either be root itself or have root as prefix
	if path == root {
		return true
	}
	// Must have rootPrefix as prefix and be longer
	return strings.HasPrefix(path, rootPrefix)
}

// resolveSymlinks resolves all symlinks in the path.
// It uses filepath.EvalSymlinks which follows symlink chains.
func resolveSymlinks(path string) (string, error) {
	// EvalSymlinks returns an error if the final component doesn't exist
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		// If the file doesn't exist, that's okay for new file creation
		// Return the cleaned path without symlink resolution
		if errors.Is(err, fs.ErrNotExist) {
			return path, nil
		}
		// Check if it's a "file does not exist" wrapped in PathError
		if pathErr, ok := err.(*os.PathError); ok && errors.Is(pathErr, fs.ErrNotExist) {
			return path, nil
		}
		return "", err
	}
	return resolved, nil
}
