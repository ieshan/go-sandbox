# Error Utilities

Package `errutil` provides sandbox-specific error helpers using the `erm` package.

## Overview

This internal package provides standardized error creation functions that map sandbox error conditions to appropriate HTTP status codes via `github.com/c3p0-box/utils/erm`.

## Error Functions

All functions return `error` values compatible with `erm.Status()` for HTTP status extraction.

### Path Errors

```go
// PathNotFound creates a 404 error for path operations
func PathNotFound(op, path string, err error) error

// PathAlreadyExists creates a 409 error for existing paths
func PathAlreadyExists(op, path string, err error) error

// PathPermissionDenied creates a 403 error for permission issues
func PathPermissionDenied(op, path string, err error) error

// PathEscape creates a 400 error for path traversal attempts
func PathEscape(op, path string) error

// InvalidPath creates a 400 error for invalid path syntax
func InvalidPath(op, path, reason string, err error) error
```

### Sandbox State Errors

```go
// SandboxClosed creates a 400 error for operations on closed sandbox
func SandboxClosed(op string) error
```

### Command Execution Errors

```go
// ExecFailed creates a 500 error for command execution failures
func ExecFailed(op, msg string, err error) error

// ExecTimeout creates a 408 error for command timeouts
func ExecTimeout(op string, err error) error

// InvalidCommand creates a 400 error for invalid command format
func InvalidCommand(op, msg string) error

// CommandBlocked creates a 403 error for blocked commands
func CommandBlocked(op, cmd string) error

// CommandForbidden creates a 403 error for commands not in allowlist
func CommandForbidden(op, cmd string) error
```

## Usage

This package is for internal use by sandbox implementations:

```go
import "github.com/ieshan/go-sandbox/internal/errutil"

func (fs *MyFS) ReadFile(ctx context.Context, path string) ([]byte, error) {
    // ... validation ...
    if err != nil {
        return nil, errutil.PathNotFound("read", path, err)
    }
    // ...
}
```

## Error Handling

All errors can be inspected with `erm` functions:

```go
import (
    "net/http"
    "github.com/c3p0-box/utils/erm"
)

data, err := fs.ReadFile(ctx, "../etc/passwd")
if err != nil {
    status := erm.Status(err)
    switch status {
    case http.StatusBadRequest:
        // Path traversal detected
    case http.StatusNotFound:
        // File doesn't exist
    case http.StatusForbidden:
        // Permission denied
    }
}
```

## HTTP Status Mapping

| Error Function | HTTP Status | Meaning |
|----------------|-------------|---------|
| `PathNotFound` | 404 | File or directory not found |
| `PathAlreadyExists` | 409 | File or directory already exists |
| `PathPermissionDenied` | 403 | Permission denied |
| `PathEscape` | 400 | Path traversal attempt |
| `InvalidPath` | 400 | Invalid path syntax |
| `SandboxClosed` | 400 | Operation on closed sandbox |
| `ExecFailed` | 500 | Command execution failed |
| `ExecTimeout` | 408 | Command timed out |
| `InvalidCommand` | 400 | Invalid command format |
| `CommandBlocked` | 403 | Command blocked by policy |
| `CommandForbidden` | 403 | Command not in allowlist |
