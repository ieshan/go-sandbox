// Package sandbox provides a filesystem sandbox abstraction with pluggable driver implementations.
//
// The sandbox package provides a unified interface for filesystem operations and
// command execution with strict root directory control. It prevents path traversal
// attacks, symlink escapes, and ensures all operations remain within the configured
// sandbox root.
//
// # Drivers
//
// The package includes two built-in drivers:
//
//   - local: Local filesystem sandbox with shell-wrapped command execution.
//     All filesystem operations use path validation to prevent escape.
//     Commands execute through a restricted shell wrapper that intercepts
//     file operations and validates path arguments.
//     Supports command filtering with glob patterns: "ls", "git" matches git.
//     Import: github.com/ieshan/go-sandbox/local
//
//   - memory: In-memory filesystem for testing.
//     Zero external dependencies. Fast operations. No command execution.
//     Import: github.com/ieshan/go-sandbox/memory
//
// # Security Model
//
// Filesystem Operations:
// All filesystem operations (ReadFile, WriteFile, Mkdir, etc.) are guaranteed to
// remain within the configured root directory. Protection includes:
//
//   - Path traversal attacks (../, ..\, absolute paths)
//   - Symlink resolution and chain attacks
//   - Race condition attacks (TOCTOU)
//   - Null byte injection
//   - Unicode normalization attacks
//
// Command Execution:
// Commands execute through a restricted shell wrapper that:
//
//   - Intercepts cd, pwd, pushd, popd to maintain virtual working directory
//   - Validates path arguments to file commands (cat, ls, cp, mv, etc.)
//   - Resolves relative paths against the sandbox root
//   - Blocks dangerous operations (exec, eval, source)
//
// Limitations:
// Without root privileges or containerization, command execution provides
// best-effort protection only:
//
//   - Compiled binaries can potentially access any path via direct syscalls
//   - Network access is unrestricted
//   - Resource limits (CPU, memory) are not enforced
//
// For true process isolation, use a container-based driver.
//
// # Error Handling
//
// All errors are compatible with github.com/c3p0-box/utils/erm and include:
//
//   - HTTP status codes for API responses (404 for not found, 400 for bad requests, etc.)
//   - Structured error messages with operation context
//   - Wrapped underlying errors for debugging
//
// Use erm.Status(err) to extract HTTP status codes:
//
//	data, err := fs.ReadFile(ctx, "../etc/passwd")
//	if err != nil {
//	    status := erm.Status(err)
//	    if status == http.StatusBadRequest {
//	        log.Println("Path escape attempt detected!")
//	    }
//	}
//
// Common status codes:
//   - 404 (Not Found): File or directory not found
//   - 400 (Bad Request): Invalid path or path escape attempt
//   - 403 (Forbidden): Permission denied
//   - 409 (Conflict): File or directory already exists
//   - 408 (Request Timeout): Command execution timed out
//   - 500 (Internal Server Error): Command execution failed
//
// Example usage:
//
//	import (
//	    "github.com/ieshan/go-sandbox/local"
//	    "github.com/ieshan/go-sandbox/memory"
//	)
//
//	// Local filesystem sandbox
//	fs, err := local.New(local.Config{
//	    RootDir: "/tmp/sandbox",
//	})
//	if err != nil {
//	    log.Fatal(err)
//	}
//	defer fs.Close()
//
//	ctx := context.Background()
//	fs.WriteFile(ctx, "hello.txt", []byte("Hello, World!"), 0644)
//	data, err := fs.ReadFile(ctx, "hello.txt")
//
//	// Execute command
//	result, err := fs.Execute(ctx, sandbox.Command{
//	    Args: []string{"cat", "hello.txt"},
//	})
//
//	// In-memory sandbox (for testing)
//	mem, err := memory.New(memory.Config{})
//	if err != nil {
//	    log.Fatal(err)
//	}
//	defer mem.Close()
package sandbox

import "time"

// Command represents a command to be executed in a sandbox environment.
// It specifies the command arguments, working directory, environment variables,
// timeout, and optional stdin input.
//
// Example:
//
//	cmd := sandbox.Command{
//	    Args:       []string{"go", "build", "-o", "output", "."},
//	    WorkingDir: "project",
//	    Env:        map[string]string{"CGO_ENABLED": "0"},
//	    Timeout:    5 * time.Minute,
//	}
type Command struct {
	// Args is the command and its arguments.
	// Args[0] is the command name (e.g., "echo", "cat").
	// The command executes through a restricted shell wrapper that validates
	// path arguments to file commands.
	//
	// Example: []string{"cat", "file.txt"}
	Args []string

	// WorkingDir is the working directory for the command, relative to the
	// sandbox root. If empty, the sandbox root is used.
	// Path validation is applied to prevent directory escape.
	//
	// Example: "subdir" (refers to /sandboxroot/subdir)
	WorkingDir string

	// Env is the environment variables for the command.
	// If nil, a minimal safe environment is used with restricted PATH and HOME.
	// Values that are absolute paths outside the sandbox may be rewritten
	// or filtered for security.
	//
	// Example: map[string]string{"MY_VAR": "value", "CGO_ENABLED": "0"}
	Env map[string]string

	// Timeout is the maximum time to wait for the command.
	// If zero, no timeout is applied. The command may run indefinitely.
	// When timeout is reached, the command is terminated and an error with
	// HTTP status 408 (Request Timeout) is returned.
	//
	// Example: 30 * time.Second
	Timeout time.Duration

	// Stdin is the input to the command written to stdin.
	// If nil, no input is provided and stdin is empty.
	// Not all sandbox drivers support stdin; memory sandbox does not support
	// command execution at all.
	//
	// Example: []byte("input data\n")
	Stdin []byte
}

// ExecResult contains the result of executing a command in a sandbox.
// It includes the exit code, stdout, and stderr output.
//
// Example:
//
//	result, err := fs.Execute(ctx, cmd)
//	if err != nil {
//	    log.Fatal(err)
//	}
//	if result.Success() {
//	    fmt.Println(string(result.Stdout))
//	} else {
//	    fmt.Fprintf(os.Stderr, "Exit code %d: %s\n", result.ExitCode, result.Stderr)
//	}
type ExecResult struct {
	// ExitCode is the exit code of the command.
	// 0 indicates success. Non-zero values indicate failure.
	// Exit codes follow standard Unix conventions where:
	//   - 0: Success
	//   - 1-125: Command-specific error codes
	//   - 126: Command not executable
	//   - 127: Command not found
	ExitCode int

	// Stdout is the standard output of the command.
	// May be empty even on success (e.g., "echo -n "").
	Stdout []byte

	// Stderr is the standard error output of the command.
	// Contains error messages and diagnostic output.
	Stderr []byte
}

// Success reports whether the command exited with code 0.
// This is a convenience method for checking successful execution.
//
// Example:
//
//	result, _ := fs.Execute(ctx, cmd)
//	if !result.Success() {
//	    log.Printf("Command failed with exit code %d\n", result.ExitCode)
//	}
func (r ExecResult) Success() bool {
	return r.ExitCode == 0
}
