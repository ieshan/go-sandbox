// Package sandbox provides a filesystem sandbox abstraction.
package sandbox

// ErrorCode represents a machine-readable error code.
type ErrorCode string

const (
	// ErrNotFound indicates a file or directory was not found.
	ErrNotFound ErrorCode = "not_found"
	// ErrExists indicates a file or directory already exists.
	ErrExists ErrorCode = "exists"
	// ErrPermission indicates permission was denied.
	ErrPermission ErrorCode = "permission_denied"
	// ErrPathEscape indicates an attempt to escape the sandbox root.
	ErrPathEscape ErrorCode = "path_escape"
	// ErrInvalidPath indicates an invalid path.
	ErrInvalidPath ErrorCode = "invalid_path"
	// ErrInvalidCommand indicates an invalid command.
	ErrInvalidCommand ErrorCode = "invalid_command"
	// ErrCommandBlocked indicates a command was blocked by security policy.
	ErrCommandBlocked ErrorCode = "command_blocked"
	// ErrPathValidation indicates path validation failed.
	ErrPathValidation ErrorCode = "path_validation_failed"
	// ErrExecFailed indicates command execution failed.
	ErrExecFailed ErrorCode = "exec_failed"
	// ErrExecTimeout indicates command execution timed out.
	ErrExecTimeout ErrorCode = "exec_timeout"
	// ErrClosed indicates the sandbox is closed.
	ErrClosed ErrorCode = "sandbox_closed"
	// ErrShellWrapper indicates a shell wrapper error.
	ErrShellWrapper ErrorCode = "shell_wrapper_error"
)

// Error is a structured error with error codes.
type Error struct {
	Code    ErrorCode
	Op      string // operation: "read", "write", "execute", etc.
	Path    string // affected path (if applicable)
	Message string
	Err     error // wrapped error
}

// Error implements the error interface.
func (e *Error) Error() string {
	if e.Path != "" {
		if e.Err != nil {
			return "sandbox " + e.Op + " [" + e.Path + "]: " + string(e.Code) + ": " + e.Message + ": " + e.Err.Error()
		}
		return "sandbox " + e.Op + " [" + e.Path + "]: " + string(e.Code) + ": " + e.Message
	}
	if e.Err != nil {
		return "sandbox " + e.Op + ": " + string(e.Code) + ": " + e.Message + ": " + e.Err.Error()
	}
	return "sandbox " + e.Op + ": " + string(e.Code) + ": " + e.Message
}

// Unwrap returns the wrapped error.
func (e *Error) Unwrap() error {
	return e.Err
}

// NewError creates a new Error.
func NewError(code ErrorCode, op, path, message string, err error) *Error {
	return &Error{
		Code:    code,
		Op:      op,
		Path:    path,
		Message: message,
		Err:     err,
	}
}
