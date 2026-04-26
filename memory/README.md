# In-Memory Filesystem Sandbox

Package `memory` provides an in-memory filesystem sandbox implementation for testing.

## Overview

The memory driver implements the `sandbox.Sandbox` interface using an in-memory map. This is useful for testing without filesystem side effects. **Command execution is not supported** in the memory sandbox.

## Features

- **Zero external dependencies** - pure Go implementation
- **Fast operations** - no disk I/O
- **Path traversal protection** - same validation as local driver
- **Thread-safe** - RWMutex protection
- **Virtual root directory** - configurable

## Usage

```go
package main

import (
    "context"
    "log"

    "github.com/ieshan/go-sandbox/memory"
)

func main() {
    // Create in-memory sandbox
    fs, err := memory.New(memory.Config{
        Root: "/",  // Virtual root (default: "/")
    })
    if err != nil {
        log.Fatal(err)
    }
    defer fs.Close()

    ctx := context.Background()

    // All operations in memory, no filesystem side effects
    fs.WriteFile(ctx, "test.txt", []byte("test data"), 0644)
    data, _ := fs.ReadFile(ctx, "test.txt")
    log.Println(string(data))

    // Command execution is not supported
    // result, err := fs.Execute(ctx, cmd) // returns error
}
```

## Testing

This driver is ideal for unit tests:

```go
func TestMyFeature(t *testing.T) {
    fs, _ := memory.New(memory.Config{})
    defer fs.Close()

    // Test your code that uses sandbox.FS
    // No cleanup needed - completely isolated
}
```

## Configuration

See `Config` struct documentation:

- `Root` - Virtual root directory (default: `/`)

## Limitations

- **No command execution** - `Execute()` returns an error
- **No persistence** - data is lost when sandbox is closed
- **No permission enforcement** - mode bits are stored but not enforced
