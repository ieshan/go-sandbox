// Package errutil provides sandbox-specific error helpers using erm.
package errutil

import (
	"net/http"

	"github.com/c3p0-box/utils/erm"
)

// PathNotFound creates a 404 error for path operations.
// Maps sandbox.ErrNotFound to erm.NotFound.
func PathNotFound(op, path string, err error) error {
	return erm.NotFound(path, err).
		WithParam("op", op)
}

// PathAlreadyExists creates a 409 error for existing paths.
// Maps sandbox.ErrExists to erm.Conflict.
func PathAlreadyExists(op, path string, err error) error {
	return erm.Conflict("path already exists", err).
		WithFieldName(path).
		WithParam("op", op)
}

// PathPermissionDenied creates a 403 error for permission issues.
// Maps sandbox.ErrPermission to erm.Forbidden.
func PathPermissionDenied(op, path string, err error) error {
	return erm.Forbidden("permission denied", err).
		WithFieldName(path).
		WithParam("op", op)
}

// PathEscape creates a 400 error for path traversal attempts.
// Maps sandbox.ErrPathEscape to erm.BadRequest with field name.
func PathEscape(op, path string) error {
	return erm.BadRequest("path escapes sandbox root", nil).
		WithFieldName(path).
		WithParam("op", op)
}

// InvalidPath creates a 400 error for invalid path syntax.
// Maps sandbox.ErrInvalidPath to erm.BadRequest with field name.
func InvalidPath(op, path, reason string, err error) error {
	return erm.BadRequest(reason, err).
		WithFieldName(path).
		WithParam("op", op)
}

// SandboxClosed creates a 400 error for operations on closed sandbox.
// Maps sandbox.ErrClosed to erm.BadRequest.
func SandboxClosed(op string) error {
	return erm.BadRequest("sandbox is closed", nil).
		WithParam("op", op)
}

// ExecFailed creates a 500 error for command execution failures.
// Maps sandbox.ErrExecFailed to erm.Internal.
func ExecFailed(op, msg string, err error) error {
	return erm.Internal(msg, err).
		WithParam("op", op)
}

// ExecTimeout creates a 408 error for command timeouts.
// Maps sandbox.ErrExecTimeout to erm.New with custom status.
func ExecTimeout(op string, err error) error {
	return erm.New(http.StatusRequestTimeout, "command timed out", err).
		WithParam("op", op)
}

// InvalidCommand creates a 400 error for invalid command format.
// Maps sandbox.ErrInvalidCommand to erm.BadRequest.
func InvalidCommand(op, msg string) error {
	return erm.BadRequest(msg, nil).
		WithParam("op", op)
}

// CommandBlocked creates a 403 error for blocked commands.
// Maps sandbox.ErrCommandBlocked to erm.Forbidden.
func CommandBlocked(op, cmd string) error {
	return erm.Forbidden("command blocked by security policy", nil).
		WithParam("op", op).
		WithParam("command", cmd)
}

// CommandForbidden creates a 403 error for commands not in the allowed list.
func CommandForbidden(op, cmd string) error {
	return erm.Forbidden("command not allowed", nil).
		WithParam("op", op).
		WithParam("command", cmd)
}
