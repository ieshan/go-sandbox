/*
Package sandbox provides a filesystem sandbox abstraction with pluggable driver implementations.

# Overview

The sandbox package provides a unified interface for filesystem operations and
command execution with strict root directory control. It prevents path traversal
attacks, symlink escapes, and ensures all operations remain within the configured
sandbox root.

# Drivers

The package includes two built-in drivers:

  - local: Local filesystem sandbox with shell-wrapped command execution.
    All filesystem operations use path validation to prevent escape.
    Commands execute through a restricted shell wrapper that intercepts
    file operations and validates path arguments.

  - memory: In-memory filesystem for testing.
    Zero external dependencies. Fast operations. No command execution.

# Security Model

Filesystem Operations:
All filesystem operations (ReadFile, WriteFile, Mkdir, etc.) are guaranteed to
remain within the configured root directory. Protection includes:

  - Path traversal attacks (../, ..\, absolute paths)
  - Symlink resolution and chain attacks
  - Race condition attacks (TOCTOU)
  - Null byte injection
  - Unicode normalization attacks

Command Execution:
Commands execute through a restricted shell wrapper that:

  - Intercepts cd, pwd, pushd, popd to maintain virtual working directory
  - Validates path arguments to file commands (cat, ls, cp, mv, etc.)
  - Resolves relative paths against the sandbox root
  - Blocks dangerous operations (exec, eval, source)

Limitations:
Without root privileges or containerization, command execution provides
best-effort protection only:

  - Compiled binaries can potentially access any path via direct syscalls
  - Network access is unrestricted
  - Resource limits (CPU, memory) are not enforced

For true process isolation, use a container-based driver.

Quick Start

	import (
	    "github.com/ieshan/go-sandbox/drivers/local"
	    "github.com/ieshan/go-sandbox/drivers/memory"
	)

	// Local filesystem sandbox
	fs, err := local.New(local.Config{
	    RootDir: "/tmp/sandbox",
	})
	if err != nil {
	    log.Fatal(err)
	}
	defer fs.Close()

	// Write and read file
	ctx := context.Background()
	fs.WriteFile(ctx, "hello.txt", []byte("Hello, World!"), 0644)
	data, err := fs.ReadFile(ctx, "hello.txt")

	// Execute command
	result, err := fs.Execute(ctx, sandbox.Command{
	    Args: []string{"cat", "hello.txt"},
	})

	// In-memory sandbox (for testing)
	mem, err := memory.New(memory.Config{})
	if err != nil {
	    log.Fatal(err)
	}
	defer mem.Close()

# Interfaces

The package defines two main interfaces:

	FS: Filesystem operations with root enforcement
	Sandbox: FS + command execution

# Error Handling

All errors are of type *sandbox.Error and include:

	Code: Machine-readable error code (ErrNotFound, ErrPathEscape, etc.)
	Op: Operation that failed ("read", "write", "execute")
	Path: Affected path (if applicable)
	Message: Human-readable description
	Err: Wrapped underlying error

Example error handling:

	data, err := fs.ReadFile(ctx, "../etc/passwd")
	if err != nil {
	    if sandboxErr, ok := err.(*sandbox.Error); ok {
	        if sandboxErr.Code == sandbox.ErrPathEscape {
	            log.Println("Path escape attempt detected!")
	        }
	    }
	}

For more information, see the README and driver-specific documentation.
*/
package sandbox
