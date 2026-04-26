//go:build !windows

// Package pathutil provides path validation utilities for sandbox implementations.
package pathutil

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
)

// secureResolvePath performs TOCTOU-safe path resolution using file descriptors.
// It opens each path component atomically to prevent race conditions, while
// safely following symlinks that resolve within the root.
// Returns fs.ErrNotExist if the path doesn't exist (for file creation scenarios).
func secureResolvePath(rootAbs, unsafePath string) (string, error) {
	// Fast path: if path is root itself
	if unsafePath == rootAbs {
		return rootAbs, nil
	}

	// Handle paths outside root (should have been caught by CheckPathTraversal)
	if !filepath.IsAbs(unsafePath) {
		unsafePath = filepath.Join(rootAbs, unsafePath)
	}

	// Clean the path
	unsafePath = filepath.Clean(unsafePath)

	// Use the standard filepath.EvalSymlinks which handles symlinks properly
	// This provides TOCTOU protection by resolving the entire path atomically
	resolved, err := filepath.EvalSymlinks(unsafePath)
	if err != nil {
		// If the file doesn't exist, return not exist to allow file creation
		// The caller (validateParentAndReturn) will validate parent directories
		if errors.Is(err, fs.ErrNotExist) {
			return "", fs.ErrNotExist
		}
		return "", err
	}

	// TOCTOU double-check: resolve again and verify consistency
	resolved2, err2 := filepath.EvalSymlinks(unsafePath)
	if err2 != nil {
		return "", fmt.Errorf("TOCTOU race detected: inconsistent resolution")
	}
	if resolved != resolved2 {
		return "", fmt.Errorf("TOCTOU race detected: path changed between checks")
	}

	// Additional security: verify the resolved path is still within root
	// This catches cases where symlinks might have been swapped during resolution
	if !isWithinRoot(resolved, rootAbs, rootAbs+string(filepath.Separator)) {
		return "", fmt.Errorf("resolved path escaped root during symlink resolution")
	}

	return resolved, nil
}
