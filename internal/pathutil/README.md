# Path Utilities

Package `pathutil` provides path validation utilities for sandbox implementations.

## Overview

This internal package offers functions for secure path joining, symlink resolution, and path sanitization to prevent path traversal attacks. All functions validate that paths remain within a specified root directory.

## Features

- **TOCTOU-safe path resolution** using atomic file descriptor operations
- **Symlink chain validation** - detects escapes via symlinks
- **Path traversal protection** - blocks `../` escapes
- **Null byte rejection** - prevents injection attacks
- **Invalid UTF-8 rejection** - encoding validation
- **Path length limits** - prevents excessively long paths

## Functions

### SecureJoin

```go
func SecureJoin(root, unsafePath string) (string, error)
```

Safely joins a potentially untrusted path to a root directory. Returns an error with HTTP status 400 (Bad Request) if the path would escape the root.

**Security features:**
- Path traversal attempts (`../`, `..\`)
- Absolute paths outside root
- Symlink chain escapes
- Null byte injection (`\x00`)
- Invalid UTF-8
- Excessively long paths (>4096 bytes)
- TOCTOU race conditions via file descriptor operations

**Example:**

```go
// Valid path - returns "/tmp/sandbox/subdir/file.txt"
path, err := SecureJoin("/tmp/sandbox", "subdir/file.txt")

// Path traversal - returns error with status 400
path, err := SecureJoin("/tmp/sandbox", "../../../etc/passwd")
```

### CheckPathTraversal

```go
func CheckPathTraversal(root, unsafePath string) (string, error)
```

Validates that a path does not escape the root through `..` components or absolute path manipulation. This is a pure function that doesn't access the filesystem.

### ValidatePathSyntax

```go
func ValidatePathSyntax(path string) error
```

Checks for null bytes, invalid UTF-8, and path length. Returns an error with appropriate code if any check fails. This is a pure function that doesn't access the filesystem.

## Usage

This package is for internal use by sandbox drivers. External code should use the sandbox interfaces:

```go
// Use the sandbox interface, not pathutil directly
import "github.com/ieshan/go-sandbox/local"

fs, _ := local.New(local.Config{RootDir: "/tmp/sandbox"})
fs.ReadFile(ctx, "file.txt")  // pathutil used internally
```

## Security Model

The package provides defense against:

- **Path traversal attacks** - `../etc/passwd` escapes blocked
- **Symlink escapes** - chains pointing outside root detected
- **TOCTOU attacks** - file descriptor operations prevent races
- **Injection attacks** - null bytes rejected
- **Unicode attacks** - invalid UTF-8 rejected

All errors are compatible with `github.com/c3p0-box/utils/erm` and include appropriate HTTP status codes.
