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
	// When timeout is reached, the command is terminated and ErrExecTimeout
	// is returned.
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
