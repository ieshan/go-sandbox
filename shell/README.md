# Restricted Shell Wrapper

Package `shell` provides a restricted shell wrapper for sandbox command execution.

## Overview

The shell wrapper intercepts commands and validates path arguments to ensure all filesystem access remains within the sandbox root. It provides defense-in-depth for command execution through function overrides and path validation.

## Features

- **Path validation** for all file commands
- **Virtual working directory** - `cd`, `pwd` are sandbox-relative
- **Blocked operations** - `eval`, `exec`, `source` are restricted
- **Command filtering** - allowlist-based with glob patterns
- **Environment sanitization** - controlled PATH, HOME variables
- **Process substitution blocking** - prevents `<(command)` escapes
- **Network tool restrictions** - curl, wget, ssh, etc. restricted

## Usage

```go
package main

import (
    "context"
    "log"

    "github.com/ieshan/go-sandbox/shell"
)

func main() {
    w, err := shell.New(shell.Config{
        Root:            "/sandbox",
        AllowedCommands: []string{"echo", "cat", "ls"},
    })
    if err != nil {
        log.Fatal(err)
    }
    defer w.Close()

    result, err := w.Exec(context.Background(), sandbox.Command{
        Args: []string{"cat", "file.txt"},
    })
    if err != nil {
        log.Fatal(err)
    }
    log.Println(string(result.Stdout))
}
```

## Wrapped Commands

The wrapper overrides these commands to validate paths:

- File operations: `cat`, `ls`, `cp`, `mv`, `rm`, `mkdir`, `rmdir`, `touch`, `chmod`, `chown`, `ln`
- Text processing: `grep`, `head`, `tail`, `sed`, `awk`
- Navigation: `cd`, `pwd` (virtual paths)
- Archives: `tar`, `unzip` (with path validation)
- Utility: `find`, `tee`, `dd`, `less`, `more`

## Blocked Commands

These commands are blocked or restricted:

- **Network**: `nc`, `curl` (strict mode), `wget` (strict mode), `ssh`, `scp`, `sftp`
- **Containers**: `docker`, `kubectl`, `podman`, `nerdctl`
- **Dangerous**: `eval`, `exec`

## Command Filtering

Patterns use `filepath.Match` glob syntax matched against base command names:

```go
AllowedCommands: []string{
    "echo",      // exact match
    "*",         // wildcard
    "[cm]at",    // character class
}
```

## Configuration

See `Config` struct for all options including:

- `Root` (required) - Sandbox root directory
- `Shell` - Shell binary path
- `Strict` - Enable strict mode
- `AllowedCommands` - Command allowlist
- `BlockArithmeticExpansion` - Block `$((expr))`
- `ExternalPathAction` - Handle external path env vars
- `MaxCommandDepth` - Max recursion depth (default: 20)
- `MaxCommandCount` - Max commands per parse (default: 100)

## Security Notes

Without root privileges or containers, command execution provides **best-effort protection only**. Compiled binaries can potentially bypass shell-level restrictions via direct syscalls.
