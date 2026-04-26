# Local Filesystem Sandbox

Package `local` provides a local filesystem sandbox implementation with root directory control.

## Overview

The local driver implements the `sandbox.Sandbox` interface using the actual filesystem. All operations are restricted to a configured root directory using TOCTOU-safe path resolution.

## Features

- **Real filesystem operations** using standard OS calls
- **TOCTOU-safe path validation** via `internal/pathutil.SecureJoin`
- **Command execution** through restricted shell wrapper
- **Thread-safe operations** with RWMutex protection
- **Symlink security** with full resolution and validation

## Usage

```go
package main

import (
    "context"
    "log"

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
    log.Println(string(data))
}
```

## Configuration

See `Config` struct documentation for all options:

- `RootDir` (required) - Sandbox root directory
- `ShellPath` - Path to shell binary (default: auto-detected)
- `Strict` - Enable strict mode for command execution
- `Env` - Default environment variables
- `AllowedCommands` - Command allowlist patterns

## Security

All filesystem operations use `pathutil.SecureJoin` which provides:
- Path traversal protection (`../` escapes blocked)
- Symlink chain validation
- Null byte rejection
- Invalid UTF-8 rejection
- TOCTOU attack prevention via atomic operations
