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
//   - TOCTOU (time-of-check-time-of-use) attacks via file descriptor operations
//
// On Unix systems, SecureJoin uses atomic file descriptor operations (openat,
// fstat) to prevent race condition attacks where a malicious actor swaps a
// symlink between validation and use. This ensures that the path resolved at
// validation time is the same path used for the actual operation.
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

	// Verify root is a directory with atomic check
	rootInfo, err := os.Stat(rootAbs)
	if err != nil {
		return "", errutil.InvalidPath("securejoin", root, "root does not exist", err)
	}
	if !rootInfo.IsDir() {
		return "", errutil.InvalidPath("securejoin", root, "root is not a directory", nil)
	}

	// Validate path syntax first
	if err := ValidatePathSyntax(unsafePath); err != nil {
		return "", err
	}

	// Check path traversal at semantic level
	cleaned, err := CheckPathTraversal(rootAbs, unsafePath)
	if err != nil {
		return "", err
	}

	// TOCTOU-safe validation: use file descriptor operations
	resolved, err := secureResolvePath(rootAbs, cleaned)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			// Path doesn't exist, validate parent directory
			return validateParentAndReturn(rootAbs, cleaned, unsafePath)
		}
		return "", errutil.InvalidPath("securejoin", unsafePath, "failed to resolve path", err)
	}

	// Final validation with resolved path
	rootPrefix := rootAbs + string(filepath.Separator)
	if !isWithinRoot(resolved, rootAbs, rootPrefix) {
		return "", errutil.PathEscape("securejoin", unsafePath)
	}

	return resolved, nil
}

// validateParentAndReturn validates parent directory exists within root
// and returns the non-existent path for creation operations.
func validateParentAndReturn(rootAbs, cleanedPath, unsafePath string) (string, error) {
	parent := filepath.Dir(cleanedPath)
	rootPrefix := rootAbs + string(filepath.Separator)

	// Check if parent is root or within root
	if parent != rootAbs && !strings.HasPrefix(parent, rootPrefix) {
		return "", errutil.PathEscape("securejoin", unsafePath)
	}

	// Walk up the path until we find an existing directory
	// This handles cases like "a/b/c/file.txt" where a, b, c don't exist yet
	current := parent
	for current != rootAbs && strings.HasPrefix(current, rootPrefix) {
		parentResolved, err := secureResolvePath(rootAbs, current)
		if err == nil {
			// Found an existing parent, verify it's within root
			if !isWithinRoot(parentResolved, rootAbs, rootPrefix) {
				return "", errutil.PathEscape("securejoin", unsafePath)
			}
			// Parent is valid, return the cleaned path
			return cleanedPath, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			// Some other error occurred
			return "", errutil.InvalidPath("securejoin", unsafePath, "failed to resolve parent directory", err)
		}
		// Parent doesn't exist, try its parent
		current = filepath.Dir(current)
	}

	// If we reached root, check that root exists
	if current == rootAbs {
		if _, err := os.Stat(rootAbs); err != nil {
			return "", errutil.InvalidPath("securejoin", unsafePath, "root directory not accessible", err)
		}
		return cleanedPath, nil
	}

	return "", errutil.PathEscape("securejoin", unsafePath)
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
