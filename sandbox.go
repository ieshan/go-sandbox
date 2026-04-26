package sandbox

import "context"

// FS is a filesystem sandbox interface that provides secure filesystem operations.
// All methods respect the sandbox root directory and prevent path escape attempts.
// Path traversal attacks (e.g., "../etc/passwd") are detected and blocked.
//
// All paths are relative to the sandbox root. Absolute paths are validated
// to ensure they remain within the sandbox boundaries.
//
// Example usage:
//
//	fs, err := local.New(local.Config{RootDir: "/tmp/sandbox"})
//	if err != nil {
//	    log.Fatal(err)
//	}
//	defer fs.Close()
//
//	ctx := context.Background()
//	data, err := fs.ReadFile(ctx, "config.json")
//	if err != nil {
//	    	// Handle error - use erm.Status(err) to get HTTP status code
//	}
type FS interface {
	// ReadFile reads the entire contents of the named file.
	// If the file does not exist, it returns an error with status 404 (Not Found).
	// If path escapes the sandbox root, it returns an error with status 400 (Bad Request).
	//
	// Example:
	//	data, err := fs.ReadFile(ctx, "data.txt")
	ReadFile(ctx context.Context, path string) ([]byte, error)

	// WriteFile writes data to the named file, creating it if necessary.
	// The file is truncated before writing. Parent directories are created
	// automatically if they do not exist.
	//
	// If path escapes the sandbox root, it returns an error with status 400 (Bad Request).
	// If permission is denied, it returns an error with status 403 (Forbidden).
	//
	// Example:
	//	err := fs.WriteFile(ctx, "output.txt", []byte("hello"), 0644)
	WriteFile(ctx context.Context, path string, data []byte, perm FileMode) error

	// Mkdir creates a new directory with the specified name and permission bits.
	// The parent directory must already exist.
	//
	// If the directory already exists, it returns an error with status 409 (Conflict).
	// If the parent does not exist, it returns an error with status 404 (Not Found).
	// If path escapes the sandbox root, it returns an error with status 400 (Bad Request).
	//
	// Example:
	//	err := fs.Mkdir(ctx, "newdir", 0755)
	Mkdir(ctx context.Context, path string, perm FileMode) error

	// MkdirAll creates a directory named path, along with any necessary parents.
	// It is idempotent - calling it multiple times with the same path succeeds.
	//
	// If path escapes the sandbox root, it returns an error with status 400 (Bad Request).
	//
	// Example:
	//	err := fs.MkdirAll(ctx, "a/b/c", 0755)
	MkdirAll(ctx context.Context, path string, perm FileMode) error

	// Remove removes the named file or empty directory.
	// It does not remove non-empty directories; use RemoveAll for that.
	//
	// If the file does not exist, it returns an error with status 404 (Not Found).
	// If path escapes the sandbox root, it returns an error with status 400 (Bad Request).
	//
	// Example:
	//	err := fs.Remove(ctx, "oldfile.txt")
	Remove(ctx context.Context, path string) error

	// RemoveAll removes path and any children it contains.
	// It removes everything it can but returns the first error it encounters.
	// If the path does not exist, RemoveAll returns nil (no error).
	//
	// If path escapes the sandbox root, it returns an error with status 400 (Bad Request).
	//
	// Example:
	//	err := fs.RemoveAll(ctx, "tempdir")
	RemoveAll(ctx context.Context, path string) error

	// Rename renames (moves) oldpath to newpath.
	// Both paths must be within the sandbox. If newpath already exists and
	// is not a directory, Rename replaces it.
	//
	// If oldpath does not exist, it returns an error with status 404 (Not Found).
	// If either path escapes the sandbox root, it returns an error with status 400 (Bad Request).
	//
	// Example:
	//	err := fs.Rename(ctx, "old.txt", "new.txt")
	Rename(ctx context.Context, oldpath, newpath string) error

	// Stat returns a FileInfo describing the named file.
	// The returned FileInfo includes name, size, permissions, and modification time.
	//
	// If the file does not exist, it returns an error with status 404 (Not Found).
	// If path escapes the sandbox root, it returns an error with status 400 (Bad Request).
	//
	// Example:
	//	info, err := fs.Stat(ctx, "document.pdf")
	//	if err == nil {
	//	    fmt.Printf("Size: %d bytes\n", info.Size)
	//	}
	Stat(ctx context.Context, path string) (FileInfo, error)

	// ReadDir returns a slice of FileInfo, sorted by Name in ascending order,
	// describing the contents of the directory named by path.
	//
	// If the directory does not exist, it returns an error with status 404 (Not Found).
	// If path escapes the sandbox root, it returns an error with status 400 (Bad Request).
	//
	// Example:
	//	entries, err := fs.ReadDir(ctx, ".")
	//	for _, entry := range entries {
	//	    fmt.Println(entry.Name)
	//	}
	ReadDir(ctx context.Context, path string) ([]FileInfo, error)
}

// Sandbox extends FS with command execution capabilities.
// It provides all filesystem operations plus the ability to execute commands
// within the sandbox environment.
//
// Command execution is performed through a restricted shell wrapper that:
//   - Validates path arguments to file commands
//   - Intercepts cd/pwd to maintain virtual working directory
//   - Blocks dangerous operations (exec, eval)
//
// Example usage:
//
//	fs, err := local.New(local.Config{RootDir: "/tmp/sandbox"})
//	if err != nil {
//	    log.Fatal(err)
//	}
//	defer fs.Close()
//
//	ctx := context.Background()
//	result, err := fs.Execute(ctx, sandbox.Command{
//	    Args: []string{"cat", "file.txt"},
//	})
//	if err != nil {
//	    log.Fatal(err)
//	}
//	fmt.Println(string(result.Stdout))
type Sandbox interface {
	FS

	// Execute runs a command in the sandbox with filesystem access restricted
	// to the sandbox root. The command executes through a restricted shell
	// wrapper that validates path arguments.
	//
	// Commands run with a minimal environment where:
	//   - PATH is restricted to standard system directories
	//   - HOME is set to the sandbox root
	//   - Custom environment variables can be provided via Command.Env
	//
	// If the command times out, it returns an error with status 408 (Request Timeout).
	// If command execution fails, it returns an error with status 500 (Internal Server Error).
	//
	// Example:
	//	result, err := fs.Execute(ctx, sandbox.Command{
	//	    Args:    []string{"sh", "-c", "cat file.txt | grep pattern"},
	//	    Timeout: 30 * time.Second,
	//	    Env:     map[string]string{"MY_VAR": "value"},
	//	})
	Execute(ctx context.Context, cmd Command) (ExecResult, error)

	// Close releases resources associated with the sandbox.
	// After Close is called, all operations on the sandbox will fail.
	// Close is safe to call multiple times.
	//
	// Example:
	//	fs, err := local.New(config)
	//	if err != nil {
	//	    log.Fatal(err)
	//	}
	//	defer fs.Close() // Ensure cleanup
	Close() error
}
