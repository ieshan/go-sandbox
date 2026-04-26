# AGENTS.md

## Project Snapshot
- Module: `github.com/ieshan/go-sandbox` (`go.mod`)
- Go version: `1.26.1`
- Purpose: filesystem sandboxing with pluggable drivers (`local`, `memory`) plus restricted shell execution (`shell`).
- Error model: project uses `github.com/c3p0-box/utils/erm` helpers (`internal/errutil`) and tests assert HTTP-like status codes.

## Repository Layout
- Root package (`sandbox.go`, `command.go`, `filemode.go`): public interfaces/types (`FS`, `Sandbox`, `Command`, `ExecResult`, `FileMode`, `FileInfo`).
- `local/`: real filesystem implementation of `sandbox.Sandbox`.
- `memory/`: in-memory implementation of `sandbox.Sandbox` (no command execution support).
- `shell/`: restricted shell wrapper (`wrapper.go`) and embedded script (`wrapper.sh`).
- `internal/pathutil/`: path validation and secure resolution utilities used by drivers.
- `internal/errutil/`: centralized error constructors.
- Package READMEs exist under `local/`, `memory/`, `shell/`, `internal/pathutil/`, `internal/errutil/`.

## Commands Observed
No Makefile/Taskfile/CI workflow was found. Commands documented in `README.md`:

```bash
go test -race ./...

go test -coverprofile=coverage.out ./...
go tool cover -html=coverage.out
```

Installation command in README:

```bash
go get github.com/ieshan/go-sandbox
```

## Testing Patterns
- Tests are table-driven in many places and heavily security-focused (path traversal, symlink escape, shell escape vectors).
- Tests validate `erm.Status(err)` instead of string-matching errors.
- Concurrency coverage exists (`for i := range 100` worker style in tests).
- OS-specific testing exists:
  - `internal/pathutil/pathutil_linux_test.go` uses `//go:build linux` and requires root (`os.Getuid() == 0`) for bind-mount test.
  - `internal/pathutil/pathutil_unix.go` uses `//go:build !windows`.

## Code Conventions and Patterns
- Public API docs are extensive and colocated in code comments.
- Drivers use `context.Context` in all interface methods.
- `local.LocalFS` and `memory.MemoryFS` are mutex-protected (`sync.RWMutex`) and enforce closed-state checks.
- Sorted directory output uses Go 1.21+ `slices.SortFunc` + `cmp.Compare`.
- Env merging in `local.Execute` uses `maps.Copy` (config env then command env override).
- Error construction routes through `internal/errutil` helpers instead of ad hoc `fmt.Errorf` in most operation paths.

## Security-Critical Behavior to Preserve
- `internal/pathutil.SecureJoin` is the core boundary check and is used before filesystem access in `local` and shell working-dir/env path handling.
- `SecureJoin` validates syntax (`null bytes`, UTF-8, length), checks traversal, resolves symlinks, and ensures resolved path remains within root.
- Shell wrapper security includes:
  - command allowlisting via `AllowedCommands` matched with `filepath.Match` against base command name,
  - parse/validation of `sh -c` inner commands,
  - process substitution blocking (`<(...)`, `>(...)`),
  - restrictions on risky commands/predicates in `wrapper.sh` (e.g., `find -exec`, `eval`, `exec`, network/container tools),
  - configurable parser limits (`MaxCommandDepth`, `MaxCommandCount`),
  - environment sanitization with configurable handling for external absolute paths (`ExternalPathAction`).

## Known Gotchas
- `memory` and `local` differ on empty path behavior:
  - local: `Stat("")` resolves to root (tested).
  - memory: `Stat("")` returns error (tested).
- `memory.Execute` always returns an execution failure (by design).
- `shell` uses an embedded `wrapper.sh` template (`//go:embed wrapper.sh`) with placeholders replaced at runtime; changes to script affect command execution semantics broadly.
- `shell.New` resolves root symlinks (`filepath.EvalSymlinks`), so expected root paths in tests compare against resolved paths.
- Linux mount-point security test is skipped unless run as root.

## Dependencies to Be Aware Of
- Direct deps in `go.mod`:
  - `github.com/c3p0-box/utils` (erm error/status model)
  - `golang.org/x/sys` (platform-level functionality)
- Indirect: `golang.org/x/text`

## Practical Guidance for Future Agents
- For path or sandbox boundary changes, update both implementation and security tests in:
  - `internal/pathutil/*_test.go`
  - `local/local_test.go`
  - `shell/wrapper_test.go`
- For command-filtering changes, check both:
  - `shell/wrapper.go` parser/allowlist logic
  - `shell/wrapper.sh` function wrappers/blocklists
- When changing error behavior, keep `erm.Status(err)` compatibility and update tests accordingly.
- Prefer preserving existing explicit, defensive style over refactoring for brevity in security-sensitive paths.
