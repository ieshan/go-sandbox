package sandbox

import "time"

// Command represents a command to be executed in a sandbox.
type Command struct {
	// Args is the command and its arguments.
	// Args[0] is the command name.
	Args []string

	// WorkingDir is the working directory for the command.
	// If empty, the sandbox root is used.
	WorkingDir string

	// Env is the environment variables for the command.
	// If nil, a minimal safe environment is used.
	Env map[string]string

	// Timeout is the maximum time to wait for the command.
	// If zero, no timeout is applied.
	Timeout time.Duration

	// Stdin is the input to the command.
	// If nil, no input is provided.
	// Not implemented in all drivers.
	Stdin []byte
}

// ExecResult is the result of executing a command.
type ExecResult struct {
	// ExitCode is the exit code of the command.
	// 0 indicates success.
	ExitCode int

	// Stdout is the standard output of the command.
	Stdout []byte

	// Stderr is the standard error of the command.
	Stderr []byte
}

// Success returns true if the command exited with code 0.
func (r ExecResult) Success() bool {
	return r.ExitCode == 0
}
