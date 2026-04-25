// Package pathutil provides path validation utilities for sandbox implementations.
package pathutil

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/ieshan/go-sandbox"
)

// SecureJoin resolves a path relative to root and ensures it cannot escape.
// It handles:
//   - Path traversal (../, ..\)
//   - Absolute paths from root
//   - Symlink resolution
//   - Null byte injection
//   - Very long paths
//
// Returns the cleaned absolute path or an error if path escape is detected.
func SecureJoin(root, unsafePath string) (string, error) {
	// Validate root exists and is absolute
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", sandbox.NewError(sandbox.ErrInvalidPath, "securejoin", root, "failed to resolve root", err)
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
		return "", sandbox.NewError(sandbox.ErrInvalidPath, "securejoin", root, "root does not exist", err)
	}
	if !info.IsDir() {
		return "", sandbox.NewError(sandbox.ErrInvalidPath, "securejoin", root, "root is not a directory", nil)
	}

	// Ensure root ends with separator for prefix check
	rootPrefix := rootAbs + string(filepath.Separator)

	// Check for null bytes
	if strings.Contains(unsafePath, "\x00") {
		return "", sandbox.NewError(sandbox.ErrInvalidPath, "securejoin", unsafePath, "null byte in path", nil)
	}

	// Check for invalid UTF-8
	if !utf8.ValidString(unsafePath) {
		return "", sandbox.NewError(sandbox.ErrInvalidPath, "securejoin", unsafePath, "invalid UTF-8 in path", nil)
	}

	// Check path length (prevent very long paths)
	const maxPathLen = 4096
	if len(unsafePath) > maxPathLen {
		return "", sandbox.NewError(sandbox.ErrInvalidPath, "securejoin", unsafePath, "path too long", nil)
	}

	// Normalize backslashes to forward slashes for consistency on Unix
	// On Windows, filepath.Clean will handle both
	normalizedPath := unsafePath
	if filepath.Separator == '/' {
		normalizedPath = strings.ReplaceAll(normalizedPath, "\\", "/")
	}

	var cleaned string

	// Handle absolute paths
	if filepath.IsAbs(normalizedPath) {
		// Clean the absolute path
		cleaned = filepath.Clean(normalizedPath)
	} else {
		// Join with root using intermediate "." to prevent leading .. from escaping
		// This ensures even "../../../etc/passwd" starts from root
		joined := filepath.Join(rootAbs, ".", normalizedPath)
		cleaned = filepath.Clean(joined)
	}

	// First check: cleaned path must start with root prefix (or equal root)
	if !isWithinRoot(cleaned, rootAbs, rootPrefix) {
		return "", sandbox.NewError(sandbox.ErrPathEscape, "securejoin", unsafePath, "path outside root", nil)
	}

	// Now resolve symlinks for additional security
	// If the path exists, verify the resolved path is also within root
	resolved, err := resolveSymlinks(cleaned)
	if err != nil {
		// If the path doesn't exist, check its parent
		if os.IsNotExist(err) {
			parent := filepath.Dir(cleaned)
			// Check if parent is the root or within root
			if parent == rootAbs || strings.HasPrefix(parent, rootPrefix) {
				// Verify parent directory exists and is within root (symlink check)
				if parent != rootAbs {
					parentResolved, parentErr := resolveSymlinks(parent)
					if parentErr != nil {
						return "", sandbox.NewError(sandbox.ErrInvalidPath, "securejoin", unsafePath, "failed to resolve parent directory", parentErr)
					}
					if !isWithinRoot(parentResolved, rootAbs, rootPrefix) {
						return "", sandbox.NewError(sandbox.ErrPathEscape, "securejoin", unsafePath, "parent resolves outside root", nil)
					}
				}
				// Parent is safe, return the non-existent path
				return cleaned, nil
			}
			return "", sandbox.NewError(sandbox.ErrPathEscape, "securejoin", unsafePath, "parent outside root", nil)
		}
		return "", sandbox.NewError(sandbox.ErrInvalidPath, "securejoin", unsafePath, "failed to resolve path", err)
	}

	// Verify resolved path is within root
	if !isWithinRoot(resolved, rootAbs, rootPrefix) {
		return "", sandbox.NewError(sandbox.ErrPathEscape, "securejoin", unsafePath, "symlink resolves outside root", nil)
	}

	return resolved, nil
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
		if os.IsNotExist(err) {
			return path, nil
		}
		// Check if it's a "file does not exist" wrapped in PathError
		if pathErr, ok := err.(*os.PathError); ok && os.IsNotExist(pathErr) {
			return path, nil
		}
		return "", err
	}
	return resolved, nil
}

// RelPath returns the relative path from root to the given path.
// Both paths must be within the same sandbox root.
func RelPath(root, fullPath string) (string, error) {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	rootAbs = filepath.Clean(rootAbs)

	fullAbs, err := filepath.Abs(fullPath)
	if err != nil {
		return "", err
	}
	fullAbs = filepath.Clean(fullAbs)

	// Ensure fullPath starts with root
	rootPrefix := rootAbs + string(filepath.Separator)
	if fullAbs == rootAbs {
		return ".", nil
	}
	if !strings.HasPrefix(fullAbs, rootPrefix) {
		return "", fmt.Errorf("path %q is not within root %q", fullPath, root)
	}

	// Get relative path
	rel, err := filepath.Rel(rootAbs, fullAbs)
	if err != nil {
		return "", err
	}

	return rel, nil
}

// SafeBaseName returns a safe base name for a file.
// It removes path separators and null bytes.
func SafeBaseName(name string) string {
	// Remove null bytes
	name = strings.ReplaceAll(name, "\x00", "")
	// Remove path separators
	name = strings.ReplaceAll(name, "/", "_")
	name = strings.ReplaceAll(name, "\\", "_")
	// Remove leading dots (hidden files)
	name = strings.TrimLeft(name, ".")
	// Limit length
	if len(name) > 255 {
		name = name[:255]
	}
	return name
}
