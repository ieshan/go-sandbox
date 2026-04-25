package sandbox

import "context"

// FS is a filesystem sandbox interface.
// All methods must respect the sandbox root directory and prevent path escape.
type FS interface {
	// ReadFile reads the named file.
	ReadFile(ctx context.Context, path string) ([]byte, error)

	// WriteFile writes data to the named file, creating it if necessary.
	// The file is truncated before writing.
	WriteFile(ctx context.Context, path string, data []byte, perm FileMode) error

	// Mkdir creates a new directory with the specified name and permission bits.
	Mkdir(ctx context.Context, path string, perm FileMode) error

	// MkdirAll creates a directory named path, along with any necessary parents.
	MkdirAll(ctx context.Context, path string, perm FileMode) error

	// Remove removes the named file or empty directory.
	Remove(ctx context.Context, path string) error

	// RemoveAll removes path and any children it contains.
	RemoveAll(ctx context.Context, path string) error

	// Rename renames (moves) oldpath to newpath.
	Rename(ctx context.Context, oldpath, newpath string) error

	// Stat returns a FileInfo describing the named file.
	Stat(ctx context.Context, path string) (FileInfo, error)

	// ReadDir returns a slice of FileInfo, sorted by Name,
	// describing the contents of the directory named by path.
	ReadDir(ctx context.Context, path string) ([]FileInfo, error)
}

// Sandbox extends FS with command execution capabilities.
type Sandbox interface {
	FS

	// Execute runs a command in the sandbox.
	// The command's filesystem access is restricted to the sandbox root.
	Execute(ctx context.Context, cmd Command) (ExecResult, error)

	// Close releases resources associated with the sandbox.
	Close() error
}
