// Package memory provides an in-memory filesystem sandbox implementation.
// This is useful for testing without filesystem side effects.
package memory

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ieshan/go-sandbox"
	"github.com/ieshan/go-sandbox/internal/errutil"
	"github.com/ieshan/go-sandbox/internal/pathutil"
)

// Config configures the memory sandbox.
type Config struct {
	// Root is the virtual root directory (default: "/")
	Root string
}

// New creates a new in-memory filesystem sandbox.
func New(cfg Config) (sandbox.Sandbox, error) {
	root := cfg.Root
	if root == "" {
		root = "/"
	}

	fs := &MemoryFS{
		root: root,
		nodes: map[string]*memNode{
			root: {
				name:     root,
				isDir:    true,
				mode:     sandbox.ModeDir | 0755,
				modTime:  time.Now(),
				children: make(map[string]*memNode),
			},
		},
	}

	return fs, nil
}

// memNode represents a file or directory in the in-memory filesystem.
type memNode struct {
	name     string
	isDir    bool
	mode     sandbox.FileMode
	modTime  time.Time
	content  []byte              // files only
	children map[string]*memNode // directories only
}

// MemoryFS implements sandbox.Sandbox using an in-memory map.
type MemoryFS struct {
	mu     sync.RWMutex
	root   string
	nodes  map[string]*memNode
	closed bool
}

// normalizePath normalizes and validates a path using shared validation logic.
func (fs *MemoryFS) normalizePath(path string) (string, error) {
	if path == "" {
		return "", errutil.InvalidPath("normalize", path, "empty path", nil)
	}

	// Use shared validation for null bytes, UTF-8, and path length
	if err := pathutil.ValidatePathSyntax(path); err != nil {
		return "", err
	}

	// Clean the path first
	path = filepath.Clean(path)

	// Handle root "/" specially - paths must be absolute and not escape via ..
	if fs.root == "/" {
		if !strings.HasPrefix(path, "/") {
			return "", errutil.PathEscape("normalize", path)
		}
		// Check for escape via .. (e.g., "/../etc" would escape)
		if path != "/" && strings.HasPrefix(path, "/..") {
			return "", errutil.PathEscape("normalize", path)
		}
		return path, nil
	}

	// For non-root roots, use shared path traversal check with virtual root
	cleaned, err := pathutil.CheckPathTraversal(fs.root, path)
	if err != nil {
		return "", err
	}

	return cleaned, nil
}

// getNode returns a node at the given path.
func (fs *MemoryFS) getNode(path string) (*memNode, error) {
	path, err := fs.normalizePath(path)
	if err != nil {
		return nil, err
	}

	node, ok := fs.nodes[path]
	if !ok {
		return nil, errutil.PathNotFound("get", path, nil)
	}

	return node, nil
}

// ReadFile reads the named file.
func (fs *MemoryFS) ReadFile(ctx context.Context, path string) ([]byte, error) {
	fs.mu.RLock()
	defer fs.mu.RUnlock()

	if fs.closed {
		return nil, errutil.SandboxClosed("read")
	}

	node, err := fs.getNode(path)
	if err != nil {
		return nil, err
	}

	if node.isDir {
		return nil, errutil.InvalidPath("read", path, "is a directory", nil)
	}

	// Return a copy to prevent external modification
	return append([]byte(nil), node.content...), nil
}

// WriteFile writes data to the named file.
func (fs *MemoryFS) WriteFile(ctx context.Context, path string, data []byte, perm sandbox.FileMode) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	if fs.closed {
		return errutil.SandboxClosed("write")
	}

	path, err := fs.normalizePath(path)
	if err != nil {
		return err
	}

	// Get parent directory
	dir := filepath.Dir(path)
	parent, err := fs.getNode(dir)
	if err != nil {
		return errutil.PathNotFound("write", path, nil)
	}

	if !parent.isDir {
		return errutil.InvalidPath("write", path, "parent is not a directory", nil)
	}

	name := filepath.Base(path)

	// Check if node exists
	if node, exists := fs.nodes[path]; exists {
		if node.isDir {
			return errutil.InvalidPath("write", path, "is a directory", nil)
		}
		// Update existing file
		node.content = append([]byte(nil), data...)
		node.modTime = time.Now()
		node.mode = perm
		return nil
	}

	// Create new file
	node := &memNode{
		name:    name,
		isDir:   false,
		mode:    perm &^ sandbox.ModeDir,
		modTime: time.Now(),
		content: append([]byte(nil), data...),
	}

	parent.children[name] = node
	fs.nodes[path] = node
	return nil
}

// Mkdir creates a new directory.
func (fs *MemoryFS) Mkdir(ctx context.Context, path string, perm sandbox.FileMode) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	if fs.closed {
		return errutil.SandboxClosed("mkdir")
	}

	path, err := fs.normalizePath(path)
	if err != nil {
		return err
	}

	// Get parent directory
	dir := filepath.Dir(path)
	parent, err := fs.getNode(dir)
	if err != nil {
		return errutil.PathNotFound("mkdir", path, nil)
	}

	if !parent.isDir {
		return errutil.InvalidPath("mkdir", path, "parent is not a directory", nil)
	}

	name := filepath.Base(path)

	if _, exists := fs.nodes[path]; exists {
		return errutil.PathAlreadyExists("mkdir", path, nil)
	}

	node := &memNode{
		name:     name,
		isDir:    true,
		mode:     perm | sandbox.ModeDir,
		modTime:  time.Now(),
		children: make(map[string]*memNode),
	}

	parent.children[name] = node
	fs.nodes[path] = node
	return nil
}

// MkdirAll creates a directory and all necessary parents.
func (fs *MemoryFS) MkdirAll(ctx context.Context, path string, perm sandbox.FileMode) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	if fs.closed {
		return errutil.SandboxClosed("mkdirall")
	}

	path, err := fs.normalizePath(path)
	if err != nil {
		return err
	}

	// Build up path components
	components := strings.Split(strings.TrimPrefix(path, fs.root), string(filepath.Separator))
	current := fs.root

	for _, comp := range components {
		if comp == "" || comp == "." {
			continue
		}
		current = filepath.Join(current, comp)

		if _, exists := fs.nodes[current]; !exists {
			// Create directory directly (we already hold the lock)
			parentPath := filepath.Dir(current)
			parent, ok := fs.nodes[parentPath]
			if !ok {
				return errutil.PathNotFound("mkdirall", current, nil)
			}
			if !parent.isDir {
				return errutil.InvalidPath("mkdirall", current, "parent is not a directory", nil)
			}

			name := filepath.Base(current)
			node := &memNode{
				name:     name,
				isDir:    true,
				mode:     perm | sandbox.ModeDir,
				modTime:  time.Now(),
				children: make(map[string]*memNode),
			}
			parent.children[name] = node
			fs.nodes[current] = node
		}
	}

	return nil
}

// Remove removes the named file or empty directory.
func (fs *MemoryFS) Remove(ctx context.Context, path string) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	if fs.closed {
		return errutil.SandboxClosed("remove")
	}

	path, err := fs.normalizePath(path)
	if err != nil {
		return err
	}

	if path == fs.root {
		return errutil.PathPermissionDenied("remove", path, nil)
	}

	dir := filepath.Dir(path)
	parent, err := fs.getNode(dir)
	if err != nil {
		return err
	}

	// Check if node exists and is empty directory
	node, ok := fs.nodes[path]
	if !ok {
		return errutil.PathNotFound("remove", path, nil)
	}

	if node.isDir && len(node.children) > 0 {
		return errutil.InvalidPath("remove", path, "directory not empty", nil)
	}

	name := filepath.Base(path)
	delete(parent.children, name)
	delete(fs.nodes, path)
	return nil
}

// RemoveAll removes path and any children.
func (fs *MemoryFS) RemoveAll(ctx context.Context, path string) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	return fs.removeAllLocked(ctx, path)
}

// removeAllLocked is the internal implementation of RemoveAll.
// Caller must hold fs.mu lock.
func (fs *MemoryFS) removeAllLocked(ctx context.Context, path string) error {
	if fs.closed {
		return errutil.SandboxClosed("removeall")
	}

	path, err := fs.normalizePath(path)
	if err != nil {
		return err
	}

	if path == fs.root {
		return errutil.PathPermissionDenied("removeall", path, nil)
	}

	// Get the node
	node, ok := fs.nodes[path]
	if !ok {
		return nil // Nothing to remove
	}

	// Recursively remove children if directory (lock is already held)
	if node.isDir {
		for name, child := range node.children {
			childPath := filepath.Join(path, name)
			if child.isDir {
				if err := fs.removeAllLocked(ctx, childPath); err != nil {
					return err
				}
			} else {
				delete(fs.nodes, childPath)
			}
		}
	}

	// Remove from parent
	dir := filepath.Dir(path)
	if parent, ok := fs.nodes[dir]; ok {
		delete(parent.children, filepath.Base(path))
	}
	delete(fs.nodes, path)

	return nil
}

// Rename renames (moves) oldpath to newpath.
func (fs *MemoryFS) Rename(ctx context.Context, oldpath, newpath string) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	if fs.closed {
		return errutil.SandboxClosed("rename")
	}

	oldpath, err := fs.normalizePath(oldpath)
	if err != nil {
		return err
	}

	newpath, err = fs.normalizePath(newpath)
	if err != nil {
		return err
	}

	if oldpath == fs.root {
		return errutil.PathPermissionDenied("rename", oldpath, nil)
	}

	// Get the node
	node, ok := fs.nodes[oldpath]
	if !ok {
		return errutil.PathNotFound("rename", oldpath, nil)
	}

	// Get parents
	oldDir := filepath.Dir(oldpath)
	oldParent, ok := fs.nodes[oldDir]
	if !ok {
		return errutil.PathNotFound("rename", oldpath, nil)
	}

	newDir := filepath.Dir(newpath)
	newParent, ok := fs.nodes[newDir]
	if !ok {
		return errutil.PathNotFound("rename", newpath, nil)
	}

	if !newParent.isDir {
		return errutil.InvalidPath("rename", newpath, "target parent is not a directory", nil)
	}

	// If newpath exists, remove it (if empty directory)
	if existing, ok := fs.nodes[newpath]; ok {
		if existing.isDir && len(existing.children) > 0 {
			return errutil.PathAlreadyExists("rename", newpath, nil)
		}
		delete(newParent.children, filepath.Base(newpath))
		delete(fs.nodes, newpath)
	}

	oldName := filepath.Base(oldpath)
	newName := filepath.Base(newpath)

	// Move the node
	delete(oldParent.children, oldName)
	node.name = newName
	newParent.children[newName] = node

	// Update path in map (need to update all children too if directory)
	delete(fs.nodes, oldpath)
	fs.nodes[newpath] = node

	// Update children paths if directory
	if node.isDir {
		fs.updateChildrenPaths(oldpath, newpath)
	}

	return nil
}

// updateChildrenPaths updates the paths of all children after a rename.
func (fs *MemoryFS) updateChildrenPaths(oldPrefix, newPrefix string) {
	for path, node := range fs.nodes {
		if strings.HasPrefix(path, oldPrefix+string(filepath.Separator)) {
			newPath := newPrefix + strings.TrimPrefix(path, oldPrefix)
			fs.nodes[newPath] = node
			delete(fs.nodes, path)
		}
	}
}

// Stat returns FileInfo for the named file.
func (fs *MemoryFS) Stat(ctx context.Context, path string) (sandbox.FileInfo, error) {
	fs.mu.RLock()
	defer fs.mu.RUnlock()

	if fs.closed {
		return sandbox.FileInfo{}, errutil.SandboxClosed("stat")
	}

	node, err := fs.getNode(path)
	if err != nil {
		return sandbox.FileInfo{}, err
	}

	return sandbox.FileInfo{
		Name:    node.name,
		Size:    int64(len(node.content)),
		Mode:    node.mode,
		ModTime: node.modTime,
		IsDir:   node.isDir,
	}, nil
}

// ReadDir returns a slice of FileInfo describing the directory contents.
func (fs *MemoryFS) ReadDir(ctx context.Context, path string) ([]sandbox.FileInfo, error) {
	fs.mu.RLock()
	defer fs.mu.RUnlock()

	if fs.closed {
		return nil, errutil.SandboxClosed("readdir")
	}

	node, err := fs.getNode(path)
	if err != nil {
		return nil, err
	}

	if !node.isDir {
		return nil, errutil.InvalidPath("readdir", path, "not a directory", nil)
	}

	var infos []sandbox.FileInfo
	for name, child := range node.children {
		infos = append(infos, sandbox.FileInfo{
			Name:    name,
			Size:    int64(len(child.content)),
			Mode:    child.mode,
			ModTime: child.modTime,
			IsDir:   child.isDir,
		})
	}

	// Sort by name using slices.SortFunc for better performance (Go 1.21+)
	slices.SortFunc(infos, func(a, b sandbox.FileInfo) int {
		return cmp.Compare(a.Name, b.Name)
	})

	return infos, nil
}

// Execute runs a command in the sandbox.
// MemoryFS does not support command execution.
func (fs *MemoryFS) Execute(ctx context.Context, cmd sandbox.Command) (sandbox.ExecResult, error) {
	return sandbox.ExecResult{}, errutil.ExecFailed("execute", "command execution not supported in memory sandbox", nil)
}

// Close releases resources.
func (fs *MemoryFS) Close() error {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	fs.closed = true
	fs.nodes = nil
	return nil
}

// dump returns a string representation of the filesystem for debugging purposes.
// The output shows the directory tree structure with file sizes.
//
// Example output:
//
//	/
//	  dir1/
//	  file1.txt (12 bytes)
//	  file2.txt (0 bytes)
//
// This method is not part of the public API and is intended for internal
// debugging and testing only.
func (fs *MemoryFS) dump() string {
	fs.mu.RLock()
	defer fs.mu.RUnlock()

	var buf bytes.Buffer
	var dumpNode func(path string, node *memNode, prefix string)
	dumpNode = func(path string, node *memNode, prefix string) {
		if node.isDir {
			fmt.Fprintf(&buf, "%s%s/\n", prefix, node.name)
			for name, child := range node.children {
				childPath := filepath.Join(path, name)
				dumpNode(childPath, child, prefix+"  ")
			}
		} else {
			fmt.Fprintf(&buf, "%s%s (%d bytes)\n", prefix, node.name, len(node.content))
		}
	}

	rootNode := fs.nodes[fs.root]
	if rootNode != nil {
		dumpNode(fs.root, rootNode, "")
	}

	return buf.String()
}
