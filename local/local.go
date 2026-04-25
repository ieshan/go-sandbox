// Package local provides a local filesystem sandbox with root directory control.
// All filesystem operations are restricted to the configured root directory.
package local

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/ieshan/go-sandbox"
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
}

// LocalFS implements sandbox.Sandbox for local filesystem.
type LocalFS struct {
	root   string
	shell  *shell.Wrapper
	config Config
}

// New creates a new LocalFS sandbox with root directory control.
// Returns an error if root directory does not exist or is not a directory.
func New(cfg Config) (sandbox.Sandbox, error) {
	// Resolve root to absolute path
	rootAbs, err := filepath.Abs(cfg.RootDir)
	if err != nil {
		return nil, sandbox.NewError(sandbox.ErrInvalidPath, "new", cfg.RootDir, "failed to resolve root path", err)
	}

	rootAbs = filepath.Clean(rootAbs)

	// Verify root exists and is a directory
	info, err := os.Stat(rootAbs)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, sandbox.NewError(sandbox.ErrNotFound, "new", cfg.RootDir, "root directory does not exist", err)
		}
		return nil, sandbox.NewError(sandbox.ErrInvalidPath, "new", cfg.RootDir, "cannot access root directory", err)
	}

	if !info.IsDir() {
		return nil, sandbox.NewError(sandbox.ErrInvalidPath, "new", cfg.RootDir, "root path is not a directory", nil)
	}

	// Create shell wrapper for command execution
	shellCfg := shell.Config{
		Root:   rootAbs,
		Shell:  cfg.ShellPath,
		Strict: cfg.Strict,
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
func (fs *LocalFS) ReadFile(ctx context.Context, path string) ([]byte, error) {
	securePath, err := pathutil.SecureJoin(fs.root, path)
	if err != nil {
		return nil, err
	}

	data, err := os.ReadFile(securePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, sandbox.NewError(sandbox.ErrNotFound, "read", path, "file not found", err)
		}
		if os.IsPermission(err) {
			return nil, sandbox.NewError(sandbox.ErrPermission, "read", path, "permission denied", err)
		}
		return nil, sandbox.NewError(sandbox.ErrInvalidPath, "read", path, "read failed", err)
	}

	return data, nil
}

// WriteFile writes data to the named file.
func (fs *LocalFS) WriteFile(ctx context.Context, path string, data []byte, perm sandbox.FileMode) error {
	securePath, err := pathutil.SecureJoin(fs.root, path)
	if err != nil {
		return err
	}

	// Ensure parent directory exists
	dir := filepath.Dir(securePath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return sandbox.NewError(sandbox.ErrInvalidPath, "write", path, "failed to create parent directory", err)
	}

	err = os.WriteFile(securePath, data, os.FileMode(perm))
	if err != nil {
		if os.IsPermission(err) {
			return sandbox.NewError(sandbox.ErrPermission, "write", path, "permission denied", err)
		}
		return sandbox.NewError(sandbox.ErrInvalidPath, "write", path, "write failed", err)
	}

	return nil
}

// Mkdir creates a new directory.
func (fs *LocalFS) Mkdir(ctx context.Context, path string, perm sandbox.FileMode) error {
	securePath, err := pathutil.SecureJoin(fs.root, path)
	if err != nil {
		return err
	}

	err = os.Mkdir(securePath, os.FileMode(perm))
	if err != nil {
		if os.IsExist(err) {
			return sandbox.NewError(sandbox.ErrExists, "mkdir", path, "directory already exists", err)
		}
		if os.IsNotExist(err) {
			return sandbox.NewError(sandbox.ErrNotFound, "mkdir", path, "parent directory does not exist", err)
		}
		return sandbox.NewError(sandbox.ErrInvalidPath, "mkdir", path, "mkdir failed", err)
	}

	return nil
}

// MkdirAll creates a directory and all necessary parents.
func (fs *LocalFS) MkdirAll(ctx context.Context, path string, perm sandbox.FileMode) error {
	securePath, err := pathutil.SecureJoin(fs.root, path)
	if err != nil {
		return err
	}

	err = os.MkdirAll(securePath, os.FileMode(perm))
	if err != nil {
		return sandbox.NewError(sandbox.ErrInvalidPath, "mkdirall", path, "mkdirall failed", err)
	}

	return nil
}

// Remove removes the named file or empty directory.
func (fs *LocalFS) Remove(ctx context.Context, path string) error {
	securePath, err := pathutil.SecureJoin(fs.root, path)
	if err != nil {
		return err
	}

	err = os.Remove(securePath)
	if err != nil {
		if os.IsNotExist(err) {
			return sandbox.NewError(sandbox.ErrNotFound, "remove", path, "file not found", err)
		}
		return sandbox.NewError(sandbox.ErrInvalidPath, "remove", path, "remove failed", err)
	}

	return nil
}

// RemoveAll removes path and any children.
func (fs *LocalFS) RemoveAll(ctx context.Context, path string) error {
	securePath, err := pathutil.SecureJoin(fs.root, path)
	if err != nil {
		return err
	}

	err = os.RemoveAll(securePath)
	if err != nil {
		return sandbox.NewError(sandbox.ErrInvalidPath, "removeall", path, "removeall failed", err)
	}

	return nil
}

// Rename renames (moves) oldpath to newpath.
func (fs *LocalFS) Rename(ctx context.Context, oldpath, newpath string) error {
	oldSecure, err := pathutil.SecureJoin(fs.root, oldpath)
	if err != nil {
		return err
	}

	newSecure, err := pathutil.SecureJoin(fs.root, newpath)
	if err != nil {
		return err
	}

	err = os.Rename(oldSecure, newSecure)
	if err != nil {
		if os.IsNotExist(err) {
			return sandbox.NewError(sandbox.ErrNotFound, "rename", oldpath, "source not found", err)
		}
		return sandbox.NewError(sandbox.ErrInvalidPath, "rename", oldpath, "rename failed", err)
	}

	return nil
}

// Stat returns FileInfo for the named file.
func (fs *LocalFS) Stat(ctx context.Context, path string) (sandbox.FileInfo, error) {
	securePath, err := pathutil.SecureJoin(fs.root, path)
	if err != nil {
		return sandbox.FileInfo{}, err
	}

	info, err := os.Stat(securePath)
	if err != nil {
		if os.IsNotExist(err) {
			return sandbox.FileInfo{}, sandbox.NewError(sandbox.ErrNotFound, "stat", path, "file not found", err)
		}
		return sandbox.FileInfo{}, sandbox.NewError(sandbox.ErrInvalidPath, "stat", path, "stat failed", err)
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
func (fs *LocalFS) ReadDir(ctx context.Context, path string) ([]sandbox.FileInfo, error) {
	securePath, err := pathutil.SecureJoin(fs.root, path)
	if err != nil {
		return nil, err
	}

	entries, err := os.ReadDir(securePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, sandbox.NewError(sandbox.ErrNotFound, "readdir", path, "directory not found", err)
		}
		if os.IsPermission(err) {
			return nil, sandbox.NewError(sandbox.ErrPermission, "readdir", path, "permission denied", err)
		}
		return nil, sandbox.NewError(sandbox.ErrInvalidPath, "readdir", path, "readdir failed", err)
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

	// Sort by name
	sort.Slice(infos, func(i, j int) bool {
		return infos[i].Name < infos[j].Name
	})

	return infos, nil
}

// Execute runs a command in the sandbox.
// The command executes through a restricted shell wrapper that:
// - Validates all path arguments to file commands
// - Intercepts cd/pwd to maintain virtual working directory
// - Blocks access to paths outside the sandbox root
func (fs *LocalFS) Execute(ctx context.Context, cmd sandbox.Command) (sandbox.ExecResult, error) {
	// Merge config env with command env
	mergedEnv := make(map[string]string)
	for k, v := range fs.config.Env {
		mergedEnv[k] = v
	}
	for k, v := range cmd.Env {
		mergedEnv[k] = v
	}

	cmd.Env = mergedEnv

	return fs.shell.Exec(ctx, cmd)
}

// Close releases resources associated with the sandbox.
func (fs *LocalFS) Close() error {
	return fs.shell.Close()
}
