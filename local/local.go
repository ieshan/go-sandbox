// Package local provides a local filesystem sandbox with root directory control.
// All filesystem operations are restricted to the configured root directory.
package local

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/ieshan/go-sandbox"
	"github.com/ieshan/go-sandbox/internal/errutil"
	"github.com/ieshan/go-sandbox/internal/pathutil"
	"github.com/ieshan/go-sandbox/shell"
)

// Config configures the local filesystem sandbox.
type Config struct {
	// RootDir is the mandatory sandbox root directory.
	// All operations are restricted to this path.
	RootDir string

	// ShellPath is the path to the shell binary (optional, default: auto-detect).
	ShellPath string

	// Strict enables strict mode for command execution.
	Strict bool

	// Env is the default environment for command execution.
	Env map[string]string

	// AllowedCommands is a list of allowed command patterns for command execution.
	// Empty/nil means allow all commands (wildcard default).
	// Patterns use filepath.Match glob syntax and are matched against resolved
	// command names (including inner commands for sh/bash -c). Supports:
	//   - Exact match: "ls" matches "ls"
	//   - Wildcard: "*" matches any command
	//   - Character classes: "[cm]at" matches "cat", "mat"
	AllowedCommands []string
}

// LocalFS implements sandbox.Sandbox for local filesystem.
type LocalFS struct {
	root   string
	shell  *shell.Wrapper
	config Config
	closed bool
	mu     sync.RWMutex
}

// New creates a new LocalFS sandbox with root directory control.
// Returns an error if root directory does not exist or is not a directory.
func New(cfg Config) (sandbox.Sandbox, error) {
	// Resolve root to absolute path
	rootAbs, err := filepath.Abs(cfg.RootDir)
	if err != nil {
		return nil, errutil.InvalidPath("new", cfg.RootDir, "failed to resolve root path", err)
	}

	rootAbs = filepath.Clean(rootAbs)

	// Verify root exists and is a directory
	info, err := os.Stat(rootAbs)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, errutil.PathNotFound("new", cfg.RootDir, err)
		}
		return nil, errutil.InvalidPath("new", cfg.RootDir, "cannot access root directory", err)
	}

	if !info.IsDir() {
		return nil, errutil.InvalidPath("new", cfg.RootDir, "root path is not a directory", nil)
	}

	// Create shell wrapper for command execution
	shellCfg := shell.Config{
		Root:            rootAbs,
		Shell:           cfg.ShellPath,
		Strict:          cfg.Strict,
		AllowedCommands: cfg.AllowedCommands,
	}

	wrapper, err := shell.New(shellCfg)
	if err != nil {
		return nil, fmt.Errorf("failed to create shell wrapper: %w", err)
	}

	return &LocalFS{
		root:   rootAbs,
		shell:  wrapper,
		config: cfg,
	}, nil
}

// ReadFile reads the named file.
func (lfs *LocalFS) ReadFile(ctx context.Context, path string) ([]byte, error) {
	lfs.mu.RLock()
	defer lfs.mu.RUnlock()
	if err := lfs.checkClosed(); err != nil {
		return nil, err
	}

	securePath, err := pathutil.SecureJoin(lfs.root, path)
	if err != nil {
		return nil, err
	}

	data, err := os.ReadFile(securePath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, errutil.PathNotFound("read", path, err)
		}
		if errors.Is(err, fs.ErrPermission) {
			return nil, errutil.PathPermissionDenied("read", path, err)
		}
		return nil, errutil.InvalidPath("read", path, "read failed", err)
	}

	return data, nil
}

// WriteFile writes data to the named file.
func (lfs *LocalFS) WriteFile(ctx context.Context, path string, data []byte, perm sandbox.FileMode) error {
	lfs.mu.RLock()
	defer lfs.mu.RUnlock()
	if err := lfs.checkClosed(); err != nil {
		return err
	}

	securePath, err := pathutil.SecureJoin(lfs.root, path)
	if err != nil {
		return err
	}

	// Ensure parent directory exists
	dir := filepath.Dir(securePath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return errutil.InvalidPath("write", path, "failed to create parent directory", err)
	}

	err = os.WriteFile(securePath, data, os.FileMode(perm))
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return errutil.PathPermissionDenied("write", path, err)
		}
		return errutil.InvalidPath("write", path, "write failed", err)
	}

	return nil
}

// Mkdir creates a new directory.
func (lfs *LocalFS) Mkdir(ctx context.Context, path string, perm sandbox.FileMode) error {
	lfs.mu.RLock()
	defer lfs.mu.RUnlock()
	if err := lfs.checkClosed(); err != nil {
		return err
	}

	securePath, err := pathutil.SecureJoin(lfs.root, path)
	if err != nil {
		return err
	}

	err = os.Mkdir(securePath, os.FileMode(perm))
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return errutil.PathAlreadyExists("mkdir", path, err)
		}
		if errors.Is(err, fs.ErrNotExist) {
			return errutil.PathNotFound("mkdir", path, err)
		}
		return errutil.InvalidPath("mkdir", path, "mkdir failed", err)
	}

	return nil
}

// MkdirAll creates a directory and all necessary parents.
func (lfs *LocalFS) MkdirAll(ctx context.Context, path string, perm sandbox.FileMode) error {
	lfs.mu.RLock()
	defer lfs.mu.RUnlock()
	if err := lfs.checkClosed(); err != nil {
		return err
	}

	securePath, err := pathutil.SecureJoin(lfs.root, path)
	if err != nil {
		return err
	}

	err = os.MkdirAll(securePath, os.FileMode(perm))
	if err != nil {
		return errutil.InvalidPath("mkdirall", path, "mkdirall failed", err)
	}

	return nil
}

// Remove removes the named file or empty directory.
func (lfs *LocalFS) Remove(ctx context.Context, path string) error {
	lfs.mu.RLock()
	defer lfs.mu.RUnlock()
	if err := lfs.checkClosed(); err != nil {
		return err
	}

	securePath, err := pathutil.SecureJoin(lfs.root, path)
	if err != nil {
		return err
	}

	err = os.Remove(securePath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return errutil.PathNotFound("remove", path, err)
		}
		return errutil.InvalidPath("remove", path, "remove failed", err)
	}

	return nil
}

// RemoveAll removes path and any children.
func (lfs *LocalFS) RemoveAll(ctx context.Context, path string) error {
	lfs.mu.RLock()
	defer lfs.mu.RUnlock()
	if err := lfs.checkClosed(); err != nil {
		return err
	}

	securePath, err := pathutil.SecureJoin(lfs.root, path)
	if err != nil {
		return err
	}

	err = os.RemoveAll(securePath)
	if err != nil {
		return errutil.InvalidPath("removeall", path, "removeall failed", err)
	}

	return nil
}

// Rename renames (moves) oldpath to newpath.
func (lfs *LocalFS) Rename(ctx context.Context, oldpath, newpath string) error {
	lfs.mu.RLock()
	defer lfs.mu.RUnlock()
	if err := lfs.checkClosed(); err != nil {
		return err
	}

	oldSecure, err := pathutil.SecureJoin(lfs.root, oldpath)
	if err != nil {
		return err
	}

	newSecure, err := pathutil.SecureJoin(lfs.root, newpath)
	if err != nil {
		return err
	}

	err = os.Rename(oldSecure, newSecure)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return errutil.PathNotFound("rename", oldpath, err)
		}
		return errutil.InvalidPath("rename", oldpath, "rename failed", err)
	}

	return nil
}

// Stat returns FileInfo for the named file.
func (lfs *LocalFS) Stat(ctx context.Context, path string) (sandbox.FileInfo, error) {
	lfs.mu.RLock()
	defer lfs.mu.RUnlock()
	if err := lfs.checkClosed(); err != nil {
		return sandbox.FileInfo{}, err
	}

	securePath, err := pathutil.SecureJoin(lfs.root, path)
	if err != nil {
		return sandbox.FileInfo{}, err
	}

	info, err := os.Stat(securePath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return sandbox.FileInfo{}, errutil.PathNotFound("stat", path, err)
		}
		return sandbox.FileInfo{}, errutil.InvalidPath("stat", path, "stat failed", err)
	}

	return sandbox.FileInfo{
		Name:    info.Name(),
		Size:    info.Size(),
		Mode:    sandbox.FileMode(info.Mode()),
		ModTime: info.ModTime(),
		IsDir:   info.IsDir(),
	}, nil
}

// ReadDir returns a slice of FileInfo describing the directory contents.
func (lfs *LocalFS) ReadDir(ctx context.Context, path string) ([]sandbox.FileInfo, error) {
	lfs.mu.RLock()
	defer lfs.mu.RUnlock()
	if err := lfs.checkClosed(); err != nil {
		return nil, err
	}

	securePath, err := pathutil.SecureJoin(lfs.root, path)
	if err != nil {
		return nil, err
	}

	entries, err := os.ReadDir(securePath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, errutil.PathNotFound("readdir", path, err)
		}
		if errors.Is(err, fs.ErrPermission) {
			return nil, errutil.PathPermissionDenied("readdir", path, err)
		}
		return nil, errutil.InvalidPath("readdir", path, "readdir failed", err)
	}

	var infos []sandbox.FileInfo
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			continue
		}
		infos = append(infos, sandbox.FileInfo{
			Name:    info.Name(),
			Size:    info.Size(),
			Mode:    sandbox.FileMode(info.Mode()),
			ModTime: info.ModTime(),
			IsDir:   info.IsDir(),
		})
	}

	// Sort by name using slices.SortFunc for better performance (Go 1.21+)
	slices.SortFunc(infos, func(a, b sandbox.FileInfo) int {
		return cmp.Compare(a.Name, b.Name)
	})

	return infos, nil
}

// Execute runs a command in the sandbox.
// The command executes through a restricted shell wrapper that:
// - Validates all path arguments to file commands
// - Intercepts cd/pwd to maintain virtual working directory
// - Blocks access to paths outside the sandbox root
func (lfs *LocalFS) Execute(ctx context.Context, cmd sandbox.Command) (sandbox.ExecResult, error) {
	lfs.mu.RLock()
	defer lfs.mu.RUnlock()
	if err := lfs.checkClosed(); err != nil {
		return sandbox.ExecResult{}, err
	}

	// Merge config env with command env
	mergedEnv := make(map[string]string)
	maps.Copy(mergedEnv, lfs.config.Env)
	maps.Copy(mergedEnv, cmd.Env)

	cmd.Env = mergedEnv

	return lfs.shell.Exec(ctx, cmd)
}

// Close releases resources associated with the sandbox.
// After Close is called, all operations on the sandbox will fail with an error
// having HTTP status 400 (Bad Request).
func (lfs *LocalFS) Close() error {
	lfs.mu.Lock()
	defer lfs.mu.Unlock()
	if lfs.closed {
		return nil
	}
	lfs.closed = true
	return lfs.shell.Close()
}

// checkClosed returns an error if the sandbox is closed.
func (lfs *LocalFS) checkClosed() error {
	if lfs.closed {
		return errutil.SandboxClosed("operation")
	}
	return nil
}
