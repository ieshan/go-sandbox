// Package memory provides an in-memory filesystem sandbox implementation.
// This is useful for testing without filesystem side effects.
package memory

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ieshan/go-sandbox"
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

// normalizePath normalizes and validates a path.
func (fs *MemoryFS) normalizePath(path string) (string, error) {
	if path == "" {
		return "", sandbox.NewError(sandbox.ErrInvalidPath, "normalize", path, "empty path", nil)
	}

	// Clean the path
	path = filepath.Clean(path)

	// Handle root "/" specially
	if fs.root == "/" {
		// Path must be absolute (start with /)
		if !strings.HasPrefix(path, "/") {
			return "", sandbox.NewError(sandbox.ErrPathEscape, "normalize", path, "path must be absolute", nil)
		}
		// Check for escape via ..
		// Cleaned path like /../etc would become /etc, but /.. stays as /
		if path != "/" && strings.HasPrefix(path, "/..") {
			return "", sandbox.NewError(sandbox.ErrPathEscape, "normalize", path, "path escapes root", nil)
		}
		return path, nil
	}

	// For non-root roots, ensure it starts with root
	if !strings.HasPrefix(path, fs.root) {
		return "", sandbox.NewError(sandbox.ErrPathEscape, "normalize", path, "path outside root", nil)
	}

	// Handle root itself
	if path == fs.root {
		return path, nil
	}

	// Ensure it's within root (check for ../ escaping)
	if !strings.HasPrefix(path+string(filepath.Separator), fs.root+string(filepath.Separator)) {
		return "", sandbox.NewError(sandbox.ErrPathEscape, "normalize", path, "path escapes root", nil)
	}

	return path, nil
}

// getNode returns a node at the given path.
func (fs *MemoryFS) getNode(path string) (*memNode, error) {
	path, err := fs.normalizePath(path)
	if err != nil {
		return nil, err
	}

	node, ok := fs.nodes[path]
	if !ok {
		return nil, sandbox.NewError(sandbox.ErrNotFound, "get", path, "no such file or directory", nil)
	}

	return node, nil
}

// createNode creates a new node at path with the given parent.
func (fs *MemoryFS) createNode(path string, parent *memNode, name string, node *memNode) error {
	if _, exists := fs.nodes[path]; exists {
		return sandbox.NewError(sandbox.ErrExists, "create", path, "file exists", nil)
	}

	parent.children[name] = node
	fs.nodes[path] = node
	return nil
}

// removeNode removes a node from the filesystem.
func (fs *MemoryFS) removeNode(path string, parent *memNode, name string) error {
	node, ok := fs.nodes[path]
	if !ok {
		return sandbox.NewError(sandbox.ErrNotFound, "remove", path, "no such file or directory", nil)
	}

	if node.isDir && len(node.children) > 0 {
		return sandbox.NewError(sandbox.ErrExists, "remove", path, "directory not empty", nil)
	}

	delete(parent.children, name)
	delete(fs.nodes, path)
	return nil
}

// ReadFile reads the named file.
func (fs *MemoryFS) ReadFile(ctx context.Context, path string) ([]byte, error) {
	fs.mu.RLock()
	defer fs.mu.RUnlock()

	if fs.closed {
		return nil, sandbox.NewError(sandbox.ErrClosed, "read", path, "sandbox is closed", nil)
	}

	node, err := fs.getNode(path)
	if err != nil {
		return nil, err
	}

	if node.isDir {
		return nil, sandbox.NewError(sandbox.ErrInvalidPath, "read", path, "is a directory", nil)
	}

	// Return a copy to prevent external modification
	return append([]byte(nil), node.content...), nil
}

// WriteFile writes data to the named file.
func (fs *MemoryFS) WriteFile(ctx context.Context, path string, data []byte, perm sandbox.FileMode) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	if fs.closed {
		return sandbox.NewError(sandbox.ErrClosed, "write", path, "sandbox is closed", nil)
	}

	path, err := fs.normalizePath(path)
	if err != nil {
		return err
	}

	// Get parent directory
	dir := filepath.Dir(path)
	parent, err := fs.getNode(dir)
	if err != nil {
		return sandbox.NewError(sandbox.ErrNotFound, "write", path, "parent directory does not exist", nil)
	}

	if !parent.isDir {
		return sandbox.NewError(sandbox.ErrInvalidPath, "write", path, "parent is not a directory", nil)
	}

	name := filepath.Base(path)

	// Check if node exists
	if node, exists := fs.nodes[path]; exists {
		if node.isDir {
			return sandbox.NewError(sandbox.ErrInvalidPath, "write", path, "is a directory", nil)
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
		return sandbox.NewError(sandbox.ErrClosed, "mkdir", path, "sandbox is closed", nil)
	}

	path, err := fs.normalizePath(path)
	if err != nil {
		return err
	}

	// Get parent directory
	dir := filepath.Dir(path)
	parent, err := fs.getNode(dir)
	if err != nil {
		return sandbox.NewError(sandbox.ErrNotFound, "mkdir", path, "parent directory does not exist", nil)
	}

	if !parent.isDir {
		return sandbox.NewError(sandbox.ErrInvalidPath, "mkdir", path, "parent is not a directory", nil)
	}

	name := filepath.Base(path)

	if _, exists := fs.nodes[path]; exists {
		return sandbox.NewError(sandbox.ErrExists, "mkdir", path, "file exists", nil)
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
		return sandbox.NewError(sandbox.ErrClosed, "mkdirall", path, "sandbox is closed", nil)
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
				return sandbox.NewError(sandbox.ErrNotFound, "mkdirall", current, "parent directory does not exist", nil)
			}
			if !parent.isDir {
				return sandbox.NewError(sandbox.ErrInvalidPath, "mkdirall", current, "parent is not a directory", nil)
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
		return sandbox.NewError(sandbox.ErrClosed, "remove", path, "sandbox is closed", nil)
	}

	path, err := fs.normalizePath(path)
	if err != nil {
		return err
	}

	if path == fs.root {
		return sandbox.NewError(sandbox.ErrPermission, "remove", path, "cannot remove root directory", nil)
	}

	dir := filepath.Dir(path)
	parent, err := fs.getNode(dir)
	if err != nil {
		return err
	}

	name := filepath.Base(path)
	return fs.removeNode(path, parent, name)
}

// RemoveAll removes path and any children.
func (fs *MemoryFS) RemoveAll(ctx context.Context, path string) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	if fs.closed {
		return sandbox.NewError(sandbox.ErrClosed, "removeall", path, "sandbox is closed", nil)
	}

	path, err := fs.normalizePath(path)
	if err != nil {
		return err
	}

	if path == fs.root {
		return sandbox.NewError(sandbox.ErrPermission, "removeall", path, "cannot remove root directory", nil)
	}

	// Get the node
	node, ok := fs.nodes[path]
	if !ok {
		return nil // Nothing to remove
	}

	// Recursively remove children if directory
	if node.isDir {
		for name, child := range node.children {
			childPath := filepath.Join(path, name)
			if child.isDir {
				// Need to unlock/relock for recursive call
				fs.mu.Unlock()
				if err := fs.RemoveAll(ctx, childPath); err != nil {
					fs.mu.Lock()
					return err
				}
				fs.mu.Lock()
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
		return sandbox.NewError(sandbox.ErrClosed, "rename", oldpath, "sandbox is closed", nil)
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
		return sandbox.NewError(sandbox.ErrPermission, "rename", oldpath, "cannot rename root directory", nil)
	}

	// Get the node
	node, ok := fs.nodes[oldpath]
	if !ok {
		return sandbox.NewError(sandbox.ErrNotFound, "rename", oldpath, "no such file or directory", nil)
	}

	// Get parents
	oldDir := filepath.Dir(oldpath)
	oldParent, ok := fs.nodes[oldDir]
	if !ok {
		return sandbox.NewError(sandbox.ErrNotFound, "rename", oldpath, "parent directory not found", nil)
	}

	newDir := filepath.Dir(newpath)
	newParent, ok := fs.nodes[newDir]
	if !ok {
		return sandbox.NewError(sandbox.ErrNotFound, "rename", newpath, "target parent directory not found", nil)
	}

	if !newParent.isDir {
		return sandbox.NewError(sandbox.ErrInvalidPath, "rename", newpath, "target parent is not a directory", nil)
	}

	// If newpath exists, remove it (if empty directory)
	if existing, ok := fs.nodes[newpath]; ok {
		if existing.isDir && len(existing.children) > 0 {
			return sandbox.NewError(sandbox.ErrExists, "rename", newpath, "target directory not empty", nil)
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
		return sandbox.FileInfo{}, sandbox.NewError(sandbox.ErrClosed, "stat", path, "sandbox is closed", nil)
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
		return nil, sandbox.NewError(sandbox.ErrClosed, "readdir", path, "sandbox is closed", nil)
	}

	node, err := fs.getNode(path)
	if err != nil {
		return nil, err
	}

	if !node.isDir {
		return nil, sandbox.NewError(sandbox.ErrInvalidPath, "readdir", path, "not a directory", nil)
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

	// Sort by name
	sort.Slice(infos, func(i, j int) bool {
		return infos[i].Name < infos[j].Name
	})

	return infos, nil
}

// Execute runs a command in the sandbox.
// MemoryFS does not support command execution.
func (fs *MemoryFS) Execute(ctx context.Context, cmd sandbox.Command) (sandbox.ExecResult, error) {
	return sandbox.ExecResult{}, sandbox.NewError(
		sandbox.ErrExecFailed, "execute", "", "command execution not supported in memory sandbox", nil)
}

// Close releases resources.
func (fs *MemoryFS) Close() error {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	fs.closed = true
	fs.nodes = nil
	return nil
}

// dump returns a string representation of the filesystem (for debugging).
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
