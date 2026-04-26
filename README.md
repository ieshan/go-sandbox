# go-sandbox

[![Go Reference](https://pkg.go.dev/badge/github.com/ieshan/go-sandbox.svg)](https://pkg.go.dev/github.com/ieshan/go-sandbox)
[![Go Report Card](https://goreportcard.com/badge/github.com/ieshan/go-sandbox)](https://goreportcard.com/report/github.com/ieshan/go-sandbox)

A reusable Go package for filesystem sandboxing with strict root directory control and pluggable driver implementations.

## Overview

`go-sandbox` provides a unified interface for filesystem operations and command execution that guarantees all operations remain within a configured root directory. It prevents path traversal attacks, symlink escapes, and provides defense-in-depth for running untrusted code.

## Features

- **Root Directory Control**: All filesystem operations are strictly confined to the sandbox root
- **Path Traversal Protection**: Blocks `../`, absolute paths, and complex escape patterns
- **Symlink Security**: Resolves and validates symlink chains, prevents symlink escapes
- **Shell Wrapper**: Restricted shell for command execution with path argument validation
- **Pluggable Drivers**: Local filesystem and in-memory implementations
- **Race Condition Safety**: TOCTOU (time-of-check-time-of-use) attack prevention
- **Structured Errors**: HTTP status codes via github.com/c3p0-box/utils/erm

## Installation

```bash
go get github.com/ieshan/go-sandbox
```

## Quick Start

### Local Filesystem Sandbox

```go
package main

import (
    "context"
    "log"

    "github.com/ieshan/go-sandbox"
    "github.com/ieshan/go-sandbox/local"
)

func main() {
    // Create sandbox with root directory
    fs, err := local.New(local.Config{
        RootDir: "/tmp/sandbox",
    })
    if err != nil {
        log.Fatal(err)
    }
    defer fs.Close()

    ctx := context.Background()

    // Write file (created inside /tmp/sandbox)
    err = fs.WriteFile(ctx, "hello.txt", []byte("Hello, World!"), 0644)
    if err != nil {
        log.Fatal(err)
    }

    // Read file
    data, err := fs.ReadFile(ctx, "hello.txt")
    if err != nil {
        log.Fatal(err)
    }
    log.Println(string(data)) // Hello, World!

    // Execute command (runs through restricted shell)
    result, err := fs.Execute(ctx, sandbox.Command{
        Args: []string{"cat", "hello.txt"},
    })
    if err != nil {
        log.Fatal(err)
    }
    log.Println(string(result.Stdout)) // Hello, World!
}
```

### In-Memory Sandbox (Testing)

```go
package main

import (
    "context"
    "log"

    "github.com/ieshan/go-sandbox"
    "github.com/ieshan/go-sandbox/memory"
)

func main() {
    // Create in-memory sandbox
    fs, err := memory.New(memory.Config{})
    if err != nil {
        log.Fatal(err)
    }
    defer fs.Close()

    ctx := context.Background()

    // All operations in memory, no filesystem side effects
    fs.WriteFile(ctx, "test.txt", []byte("test data"), 0644)
    data, _ := fs.ReadFile(ctx, "test.txt")
    log.Println(string(data))

    // Note: Execute() is not supported in memory sandbox
}
```

## Security Model

### Filesystem Operations (Strong Guarantees)

All filesystem operations are guaranteed to remain within the configured root directory:

- **Path Traversal**: Blocks `../`, `..\`, and complex traversal patterns
- **Absolute Paths**: Rejects absolute paths outside the root
- **Symlinks**: Resolves and validates symlink chains, prevents escapes
- **TOCTOU Protection**: Uses atomic file descriptor operations (`openat`, `fstatat`) to prevent race condition attacks
- **Mount Point Crossing**: Detects and blocks attempts to traverse across mount boundaries
- **Edge Cases**: Handles null bytes, Unicode normalization, very long paths

### Command Execution (Best-Effort)

Commands execute through a restricted shell wrapper that provides defense-in-depth:

- **Virtual Working Directory**: Tracks `cd`, `pwd` with sandbox-relative paths
- **Path Validation**: Intercepts file commands (cat, ls, cp, mv, etc.) and validates arguments
- **Blocked Operations**: Prevents `exec`, `eval`, `source`, and similar dangerous operations
- **Process Substitution**: Blocks `<(command)` and `>(command)` syntax that bypasses path validation
- **Environment Sanitization**: Minimal PATH, restricted HOME variable with configurable external path handling
- **Command Filtering**: Allowlist-based command filtering with glob pattern support
- **Network Command Blocking**: Restricts `nc`, `curl`, `wget`, `ssh`, `scp`, `docker`, `kubectl`, and related tools
- **Dangerous find Predicates**: Blocks `-exec`, `-execdir`, `-delete`, `-ok`, `-printf` in find command
- **Archive Extraction**: Validates paths in `tar` and `unzip` to prevent extraction outside sandbox
- **Arithmetic Expansion Control**: Optional blocking of `$((expression))` syntax
- **Parser Limits**: Configurable depth and breadth limits (default: depth 20, count 100) to prevent DoS attacks
- **ANSI-C Quoting**: Properly handles `$'...'` quoted strings in command parsing

### Limitations

**Without root privileges or containers, command execution provides best-effort protection:**

- Compiled binaries can potentially access any path via direct syscalls
- Fork bombs are possible
- Advanced users may find ways to bypass shell-level restrictions

**Security improvements in this version:**

- File descriptor-based TOCTOU protection prevents symlink race attacks
- Environment variable path validation uses SecureJoin for safety
- Process substitution blocking prevents /dev/fd-based escapes
- Network and container tool restrictions limit data exfiltration

**For true process isolation**, use a container-based driver (coming soon) or run the sandbox as root with chroot/containers.

## Drivers

### Local Driver

```go
import "github.com/ieshan/go-sandbox/local"

fs, err := local.New(local.Config{
    RootDir:   "/path/to/sandbox",  // Required
    ShellPath: "/bin/bash",         // Optional, auto-detected
    Strict:    true,                 // Block unknown commands with paths
})
```

#### Command Filtering

The shell wrapper supports allowlist-based command filtering with glob patterns:

```go
import "github.com/ieshan/go-sandbox/shell"

w, err := shell.New(shell.Config{
    Root:            "/sandbox",
    AllowedCommands: []string{"echo", "cat", "git", "ls"},
    // Patterns use filepath.Match glob syntax against base command names:
    //   "ls"       - exact match
    //   "*"        - wildcard (any command)
    //   "[cm]at"   - character class
})
```

#### Arithmetic Expansion Control

Block potentially dangerous arithmetic expansion syntax:

```go
w, err := shell.New(shell.Config{
    Root:                     "/sandbox",
    BlockArithmeticExpansion: true,  // Block $((expression)) syntax
})
```

#### Environment Variable Handling

Control how environment variables with external paths are handled:

```go
w, err := shell.New(shell.Config{
    Root:               "/sandbox",
    ExternalPathAction: shell.ExternalPathSkip,  // Options:
    // ExternalPathRewrite (default) - rewrite /usr/bin to /sandbox/usr/bin
    // ExternalPathSkip              - skip external path vars
    // ExternalPathReject            - fail if external paths found
})
```

#### Parser Limits

Configure command parser depth and breadth limits to prevent DoS attacks:

```go
w, err := shell.New(shell.Config{
    Root:            "/sandbox",
    MaxCommandDepth: 20,   // Maximum recursion depth for command substitution (default: 20)
    MaxCommandCount: 100,  // Maximum commands per parse (default: 100)
})
```

### Memory Driver

```go
import "github.com/ieshan/go-sandbox/memory"

fs, err := memory.New(memory.Config{
    Root: "/",  // Virtual root (default: "/")
})
```

## API Reference

See [pkg.go.dev](https://pkg.go.dev/github.com/ieshan/go-sandbox) for complete API documentation.

### Core Interfaces

```go
// FS defines filesystem operations
type FS interface {
    ReadFile(ctx context.Context, path string) ([]byte, error)
    WriteFile(ctx context.Context, path string, data []byte, perm FileMode) error
    Mkdir(ctx context.Context, path string, perm FileMode) error
    MkdirAll(ctx context.Context, path string, perm FileMode) error
    Remove(ctx context.Context, path string) error
    RemoveAll(ctx context.Context, path string) error
    Rename(ctx context.Context, oldpath, newpath string) error
    Stat(ctx context.Context, path string) (FileInfo, error)
    ReadDir(ctx context.Context, path string) ([]FileInfo, error)
}

// Sandbox adds command execution
type Sandbox interface {
    FS
    Execute(ctx context.Context, cmd Command) (ExecResult, error)
    Close() error
}
```

### Command Parser Security

The shell command parser provides best-effort detection of:

- **Command substitution**: `$(cmd)` and `` `cmd` ``
- **Logical operators**: `&&`, `||`, `;`
- **Pipes**: `|`
- **Arithmetic expansion**: `$((expr))` (detected, optionally blocked)

**Parser Limits:**
- Maximum recursion depth: 20 levels (default)
- Maximum command count: 100 commands (default)

**Note:** Complex shell constructs may bypass validation. Use with containerization for untrusted code.

### Error Handling

All errors are compatible with [github.com/c3p0-box/utils/erm](https://github.com/c3p0-box/utils) and include HTTP status codes for API responses:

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
        // Path traversal attempt detected or invalid path
    case http.StatusNotFound:
        // File or directory not found
    case http.StatusForbidden:
        // Permission denied
    case http.StatusConflict:
        // File or directory already exists
    case http.StatusRequestTimeout:
        // Command execution timed out
    case http.StatusInternalServerError:
        // Command execution failed
    }
}
```

**Common HTTP Status Codes:**

| Status | Meaning | When Returned |
|--------|---------|---------------|
| 400 | Bad Request | Invalid path syntax, path traversal attempts, sandbox closed |
| 404 | Not Found | File or directory does not exist |
| 403 | Forbidden | Permission denied, command blocked by security policy |
| 409 | Conflict | File or directory already exists |
| 408 | Request Timeout | Command execution exceeded timeout |
| 500 | Internal Server Error | Command execution failed |

**Error Details:**

Errors include additional context via the erm package:

```go
// Get user-safe error message
msg := erm.Message(err)

// Check if error wraps a specific error
if errors.Is(err, fs.ErrNotExist) {
    // Handle not found
}

// Get full error details for logging
log.Printf("Operation failed: %v (status: %d)", err, erm.Status(err))
```

## Testing

Run tests with race detection:

```bash
go test -race ./...
```

Run with coverage:

```bash
go test -coverprofile=coverage.out ./...
go tool cover -html=coverage.out
```

## Quality Standards

- **Go 1.26.1+** - Uses modern Go features available from Go 1.21+:
  - `slices` package for efficient sorting
  - `cmp` package for comparisons
  - `maps` package for map operations
- Race condition detection enabled
- Comprehensive security tests
- Shell wrapper integration tests
- `golangci-lint` with security scanners

## Go Language Features Used

This project leverages modern Go features:

### Standard Library Enhancements
- **`slices` package** - Efficient sorting with `slices.SortFunc` (Go 1.21+)
- **`cmp` package** - Type-safe comparisons with `cmp.Compare` (Go 1.21+)
- **`maps` package** - Map manipulation utilities such as `maps.Copy` (Go 1.21+)

### Error Handling
- **`errors.Is`/`errors.As`** - Robust error chain inspection
- **Structured errors** - All errors include operation, path, and error codes

## Contributing

Contributions are welcome! Areas for contribution:

- Additional drivers (container-based, remote, etc.)
- Performance optimizations
- Additional shell wrapper command coverage
- Documentation improvements

Please ensure:
- Tests pass with `-race` flag
- Code passes `golangci-lint`
- Security tests cover new functionality

## License

This project is licensed under the Mozilla Public License 2.0 (MPL 2.0) - see the [LICENSE](LICENSE) file for details.
