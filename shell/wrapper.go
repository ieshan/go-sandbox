// Package shell provides a restricted shell wrapper for sandbox command execution.
package shell

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/ieshan/go-sandbox"
	"github.com/ieshan/go-sandbox/internal/pathutil"
)

// Wrapper provides a restricted shell for sandbox command execution.
type Wrapper struct {
	root       string
	shell      string
	strict     bool
	scriptPath string
}

// Config for shell wrapper.
type Config struct {
	// Root is the required sandbox root directory.
	Root string

	// Shell is the shell binary to use (default: bash, fallback: sh).
	Shell string

	// Strict blocks commands with potential path arguments that can't be validated.
	Strict bool
}

// New creates a shell wrapper with the given configuration.
func New(cfg Config) (*Wrapper, error) {
	rootAbs, err := filepath.Abs(cfg.Root)
	if err != nil {
		return nil, sandbox.NewError(sandbox.ErrInvalidPath, "shell", cfg.Root, "failed to resolve root", err)
	}

	rootAbs = filepath.Clean(rootAbs)

	// Resolve symlinks in root to ensure consistent path comparison
	// (e.g., on macOS /var is a symlink to /private/var)
	rootResolved, err := filepath.EvalSymlinks(rootAbs)
	if err == nil {
		rootAbs = rootResolved
	}

	// Verify root exists and is a directory
	info, err := os.Stat(rootAbs)
	if err != nil {
		return nil, sandbox.NewError(sandbox.ErrInvalidPath, "shell", cfg.Root, "root does not exist", err)
	}
	if !info.IsDir() {
		return nil, sandbox.NewError(sandbox.ErrInvalidPath, "shell", cfg.Root, "root is not a directory", nil)
	}

	// Determine shell to use
	shell := cfg.Shell
	if shell == "" {
		shell = detectShell()
	}

	w := &Wrapper{
		root:   rootAbs,
		shell:  shell,
		strict: cfg.Strict,
	}

	// Generate wrapper script
	if err := w.generateWrapperScript(); err != nil {
		return nil, fmt.Errorf("failed to generate wrapper script: %w", err)
	}

	return w, nil
}

// detectShell finds an appropriate shell binary.
func detectShell() string {
	candidates := []string{"bash", "sh", "zsh", "dash"}
	for _, sh := range candidates {
		if path, err := exec.LookPath(sh); err == nil {
			return path
		}
	}
	return "/bin/sh" // Fallback
}

// generateWrapperScript creates the restricted shell script.
func (w *Wrapper) generateWrapperScript() error {
	// Create temp file for script
	tmpFile, err := os.CreateTemp("", "sandbox-wrapper-*.sh")
	if err != nil {
		return err
	}
	defer tmpFile.Close()

	w.scriptPath = tmpFile.Name()

	script := w.buildWrapperScript()
	if _, err := tmpFile.WriteString(script); err != nil {
		os.Remove(w.scriptPath)
		return err
	}

	// Make script executable
	if err := os.Chmod(w.scriptPath, 0755); err != nil {
		os.Remove(w.scriptPath)
		return err
	}

	return nil
}

// buildWrapperScript generates the shell wrapper script content.
func (w *Wrapper) buildWrapperScript() string {
	strictMode := "0"
	if w.strict {
		strictMode = "1"
	}

	return fmt.Sprintf(`#!/bin/bash
# Sandbox restricted shell wrapper
# Generated for root: %s

export SANDBOX_ROOT=%q
export SANDBOX_STRICT=%s
export SANDBOX_SCRIPT=%q

# Track virtual working directory (relative to root)
_sandbox_vwd="."

# Normalize a path string by resolving .. and . components without filesystem access.
# This handles the case where the path doesn't exist yet.
# Compatible with bash 3.2 (uses indexed arrays, no negative subscripts).
_sandbox_normalize_path() {
    local input="$1"
    local _sp_parts=()
    local _sp_count=0
    local IFS='/'
    local -a _sp_segments
    local seg

    # Split on /
    read -ra _sp_segments <<< "$input"
    for seg in "${_sp_segments[@]}"; do
        # Skip empty and . components
        if [[ -z "$seg" || "$seg" == "." ]]; then
            continue
        elif [[ "$seg" == ".." ]]; then
            # Pop last component if exists
            if [[ $_sp_count -gt 0 ]]; then
                _sp_count=$((_sp_count - 1))
                unset _sp_parts[$_sp_count]
            fi
        else
            # Push component
            _sp_parts[$_sp_count]="$seg"
            _sp_count=$((_sp_count + 1))
        fi
    done

    # Build result
    local result="/"
    local i=0
    while [[ $i -lt $_sp_count ]]; do
        if [[ $i -eq 0 ]]; then
            result="${_sp_parts[$i]}"
        else
            result="$result/${_sp_parts[$i]}"
        fi
        i=$((i + 1))
    done
    echo "/$result"
}

# Validate and resolve path within sandbox
_sandbox_validate_path() {
    local raw_path="$1"
    local resolved

    # Handle empty path or "."
    if [[ -z "$raw_path" || "$raw_path" == "." ]]; then
        echo "$SANDBOX_ROOT"
        return 0
    fi

    # Handle absolute paths - must be within root
    if [[ "$raw_path" == /* ]]; then
        resolved="$raw_path"
    else
        # Relative to virtual working directory
        if [[ "$_sandbox_vwd" == "." ]]; then
            resolved="$SANDBOX_ROOT/$raw_path"
        else
            resolved="$SANDBOX_ROOT/$_sandbox_vwd/$raw_path"
        fi
    fi

    # Normalize .. and . components in the path string first
    resolved=$(_sandbox_normalize_path "$resolved")

    # Further resolve using filesystem for existing paths (handles symlinks)
    if [[ -d "$resolved" ]]; then
        resolved=$(builtin cd "$resolved" && pwd -P 2>/dev/null || echo "")
    elif [[ -e "$resolved" ]]; then
        local dir=$(dirname "$resolved")
        local base=$(basename "$resolved")
        if [[ -d "$dir" ]]; then
            dir=$(builtin cd "$dir" && pwd -P 2>/dev/null || echo "$dir")
        fi
        resolved="$dir/$base"
    fi

    if [[ -z "$resolved" ]]; then
        echo "sandbox: path resolution failed: $raw_path" >&2
        return 1
    fi

    # Check if path is within root (must be root itself or start with root/)
    if [[ "$resolved" != "$SANDBOX_ROOT" && "$resolved" != "$SANDBOX_ROOT/"* ]]; then
        echo "sandbox: path escape blocked: $raw_path" >&2
        return 1
    fi

    echo "$resolved"
    return 0
}

# Override cd to use virtual working directory
cd() {
    local target="${1:-.}"
    local resolved
    resolved=$(_sandbox_validate_path "$target") || return 1

    # Update virtual working directory (relative to root)
    # Use parameter substitution instead of realpath --relative-to (not available on macOS)
    if [[ "$resolved" == "$SANDBOX_ROOT" ]]; then
        _sandbox_vwd="."
    else
        # Remove the SANDBOX_ROOT/ prefix to get relative path
        _sandbox_vwd="${resolved#"$SANDBOX_ROOT"/}"
    fi
    builtin cd "$resolved" 2>/dev/null || {
        echo "sandbox: cd failed: $target" >&2
        return 1
    }
}

# Override pwd to show virtual path
pwd() {
    if [[ "${1:-}" == "-P" ]]; then
        builtin pwd -P
    else
        echo "/$_sandbox_vwd"
    fi
}

# Validate arguments that look like paths for any command
_sandbox_check_args() {
    local cmd="$1"
    shift

    if [[ "$SANDBOX_STRICT" != "1" ]]; then
        return 0
    fi

    # In strict mode, check for potential path escapes in arguments
    for arg in "$@"; do
        # Skip flags
        [[ "$arg" == -* ]] && continue

        # Check if it looks like a path (absolute or contains / or ..)
        if [[ "$arg" == /* || "$arg" == *"/"* || "$arg" == *".."* ]]; then
            if ! _sandbox_validate_path "$arg" >/dev/null 2>&1; then
                echo "sandbox: blocked potential path escape in $cmd: $arg" >&2
                return 1
            fi
        fi
    done
    return 0
}

# Resolve path arguments: flags pass through, non-flags get validated
_sandbox_resolve_args() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        else
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        fi
    done
    printf '%%s\n' "${args[@]}"
}

# Wrapped file operations
cat() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        else
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        fi
    done
    command cat "${args[@]}"
}

ls() {
    local opts=()
    local paths=()

    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            opts+=("$arg")
        else
            paths+=("$arg")
        fi
    done

    if [[ ${#paths[@]} -eq 0 ]]; then
        command ls "${opts[@]}" .
    else
        local resolved_paths=()
        for p in "${paths[@]}"; do
            local resolved
            resolved=$(_sandbox_validate_path "$p") || return 1
            resolved_paths+=("$resolved")
        done
        command ls "${opts[@]}" "${resolved_paths[@]}"
    fi
}

cp() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        else
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        fi
    done
    command cp "${args[@]}"
}

mv() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        else
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        fi
    done
    command mv "${args[@]}"
}

rm() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        else
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        fi
    done
    command rm "${args[@]}"
}

mkdir() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        else
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        fi
    done
    command mkdir "${args[@]}"
}

rmdir() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        else
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        fi
    done
    command rmdir "${args[@]}"
}

touch() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        else
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        fi
    done
    command touch "${args[@]}"
}

chmod() {
    local args=()
    local skip_next=0
    for arg in "$@"; do
        if [[ $skip_next -eq 1 ]]; then
            args+=("$arg")
            skip_next=0
            continue
        fi
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
            # --reference=RFILE takes a path arg for the next option
            if [[ "$arg" == --reference=* ]]; then
                local rfile="${arg#--reference=}"
                local resolved
                resolved=$(_sandbox_validate_path "$rfile") || return 1
                args[-1]="--reference=$resolved"
            elif [[ "$arg" == --reference ]]; then
                skip_next=1
                args+=("$arg")
            fi
        else
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        fi
    done
    command chmod "${args[@]}"
}

chown() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        else
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        fi
    done
    command chown "${args[@]}"
}

grep() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        elif [[ "$arg" == *"/"* || "$arg" == "."* || "$arg" == /* || "$arg" == *".."* ]]; then
            # Looks like a path
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        else
            args+=("$arg")
        fi
    done
    command grep "${args[@]}"
}

head() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        else
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        fi
    done
    command head "${args[@]}"
}

tail() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        else
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        fi
    done
    command tail "${args[@]}"
}

less() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        else
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        fi
    done
    command less "${args[@]}"
}

more() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        else
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        fi
    done
    command more "${args[@]}"
}

sed() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        elif [[ "$arg" == *"/"* || "$arg" == /* || "$arg" == "."* || "$arg" == *".."* ]]; then
            # Looks like a file path (not a sed expression)
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        else
            args+=("$arg")
        fi
    done
    command sed "${args[@]}"
}

awk() {
    local args=()
    local skip_next=0
    for arg in "$@"; do
        if [[ $skip_next -eq 1 ]]; then
            args+=("$arg")
            skip_next=0
            continue
        fi
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
            # -f and -v take next arg as file/var
            if [[ "$arg" == -f ]]; then
                skip_next=1
                local resolved
                resolved=$(_sandbox_validate_path "${!#}") || return 1
            fi
        elif [[ "$arg" == *"/"* || "$arg" == /* || "$arg" == *".."* ]]; then
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        else
            args+=("$arg")
        fi
    done
    command awk "${args[@]}"
}

find() {
    local resolved_start="."
    local find_args=()
    local need_path=0

    if [[ $# -eq 0 ]]; then
        command find .
        return $?
    fi

    # First non-flag argument that doesn't start with '-' or '(' is the start path
    local found_start=0
    for arg in "$@"; do
        if [[ $found_start -eq 0 && "$arg" != -* && "$arg" != "(" && "$arg" != "!" ]]; then
            resolved_start=$(_sandbox_validate_path "$arg") || return 1
            found_start=1
            continue
        fi
        # Validate path arguments to -exec, -ok, -fls, -fprint, -fprintf, -ls
        if [[ $need_path -eq 1 ]]; then
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            find_args+=("$resolved")
            need_path=0
            continue
        fi
        find_args+=("$arg")
        if [[ "$arg" == -exec || "$arg" == -ok ]]; then
            # Block -exec and -ok entirely for security
            echo "sandbox: find -exec/-ok is restricted" >&2
            return 1
        fi
        if [[ "$arg" == -fls || "$arg" == -fprint || "$arg" == -fprintf ]]; then
            need_path=1
        fi
    done

    command find "$resolved_start" "${find_args[@]}"
}

tee() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        else
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        fi
    done
    command tee "${args[@]}"
}

dd() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == of=* ]]; then
            local outfile="${arg#of=}"
            local resolved
            resolved=$(_sandbox_validate_path "$outfile") || return 1
            args+=("of=$resolved")
        elif [[ "$arg" == if=* ]]; then
            local infile="${arg#if=}"
            local resolved
            resolved=$(_sandbox_validate_path "$infile") || return 1
            args+=("if=$resolved")
        else
            args+=("$arg")
        fi
    done
    command dd "${args[@]}"
}

ln() {
    local args=()
    for arg in "$@"; do
        if [[ "$arg" == -* ]]; then
            args+=("$arg")
        else
            local resolved
            resolved=$(_sandbox_validate_path "$arg") || return 1
            args+=("$resolved")
        fi
    done
    command ln "${args[@]}"
}

# Wrap sh/bash invocations to inject sandbox protection into subshells
# This ensures that "sh -c 'cat file | grep pattern'" uses our wrapped functions
# Always uses bash for the subshell since the wrapper script requires bash syntax
_sandbox_wrap_shell() {
    local shell_cmd="$1"
    shift

    # For -c arguments, inject the wrapper script source before the user command
    if [[ "${1:-}" == "-c" && $# -ge 2 ]]; then
        local user_cmd="$2"
        shift 2
        # Always use bash for the subshell since the wrapper script uses bash-specific features
        # (export -f, [[ ]], local -a, etc.) that /bin/sh does not support
        command bash -c "source \"$SANDBOX_SCRIPT\"; $user_cmd" "$@"
        return $?
    fi

    # For -i or -l or other flags, just pass through (interactive use not sandboxed)
    command "$shell_cmd" "$@"
}

sh() {
    _sandbox_wrap_shell sh "$@"
}

bash() {
    _sandbox_wrap_shell bash "$@"
}

# Block dangerous shell builtins by overriding them as functions
eval() {
    echo "sandbox: eval is restricted" >&2
    return 1
}

exec() {
    echo "sandbox: exec is restricted" >&2
    return 1
}

source() {
    local target="${1:-}"
    # Allow sourcing the wrapper script itself
    if [[ "$target" == "$SANDBOX_ROOT"* || "$target" == /*sandbox-wrapper* ]]; then
        builtin source "$@"
        return $?
    fi
    local resolved
    resolved=$(_sandbox_validate_path "$target") || return 1
    builtin source "$resolved" "${@:2}"
}

# Export all functions so they work in subshells
export -f _sandbox_normalize_path
export -f _sandbox_validate_path
export -f _sandbox_check_args
export -f _sandbox_resolve_args
export -f cd
export -f pwd
export -f cat
export -f ls
export -f cp
export -f mv
export -f rm
export -f mkdir
export -f rmdir
export -f touch
export -f chmod
export -f chown
export -f grep
export -f head
export -f tail
export -f less
export -f more
export -f sed
export -f awk
export -f find
export -f tee
export -f dd
export -f ln
export -f _sandbox_wrap_shell
export -f sh
export -f bash
export -f eval
export -f exec
export -f source
export _sandbox_vwd
`, w.root, w.root, strictMode, w.scriptPath)
}

// Exec runs a command through the restricted shell wrapper.
func (w *Wrapper) Exec(ctx context.Context, cmd sandbox.Command) (sandbox.ExecResult, error) {
	if len(cmd.Args) == 0 {
		return sandbox.ExecResult{}, sandbox.NewError(
			sandbox.ErrInvalidCommand, "execute", "", "empty command", nil)
	}

	// Apply timeout to context if specified
	if cmd.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, cmd.Timeout)
		defer cancel()
	}

	// Resolve working directory
	workDir := w.root
	if cmd.WorkingDir != "" {
		resolved, err := pathutil.SecureJoin(w.root, cmd.WorkingDir)
		if err != nil {
			return sandbox.ExecResult{}, err
		}
		workDir = resolved
	}

	// Build the shell command
	// We source the wrapper script, set the virtual working directory, then run the user's command
	// Properly quote each argument to prevent word splitting and globbing
	userCmd := shellQuoteArgs(cmd.Args)

	// If a working directory is specified, cd into it after sourcing the wrapper
	if cmd.WorkingDir != "" {
		// Use the relative path for cd so _sandbox_vwd gets set correctly
		shellCmd := fmt.Sprintf("source %q; cd %q; %s", w.scriptPath, cmd.WorkingDir, userCmd)
		// But we also need the process working directory set for commands that bypass our wrappers
		execCmd := exec.CommandContext(ctx, w.shell, "-c", shellCmd)
		execCmd.Dir = workDir
		execCmd.Env = w.sanitizeEnv(cmd.Env)

		if cmd.Stdin != nil {
			execCmd.Stdin = bytes.NewReader(cmd.Stdin)
		}

		var stdout, stderr bytes.Buffer
		execCmd.Stdout = &stdout
		execCmd.Stderr = &stderr

		err := execCmd.Run()

		// Check for context cancellation/timeout first
		if ctx.Err() != nil {
			return sandbox.ExecResult{}, sandbox.NewError(
				sandbox.ErrExecTimeout, "execute", "", "command timed out", ctx.Err())
		}

		exitCode := 0
		if err != nil {
			if exitErr, ok := err.(*exec.ExitError); ok {
				exitCode = exitErr.ExitCode()
			} else {
				return sandbox.ExecResult{}, sandbox.NewError(
					sandbox.ErrExecFailed, "execute", "", err.Error(), err)
			}
		}

		return sandbox.ExecResult{
			ExitCode: exitCode,
			Stdout:   stdout.Bytes(),
			Stderr:   stderr.Bytes(),
		}, nil
	}

	shellCmd := fmt.Sprintf("source %q; %s", w.scriptPath, userCmd)

	execCmd := exec.CommandContext(ctx, w.shell, "-c", shellCmd)
	execCmd.Dir = workDir
	execCmd.Env = w.sanitizeEnv(cmd.Env)

	// Set stdin if provided
	if cmd.Stdin != nil {
		execCmd.Stdin = bytes.NewReader(cmd.Stdin)
	}

	// Execute
	var stdout, stderr bytes.Buffer
	execCmd.Stdout = &stdout
	execCmd.Stderr = &stderr

	err := execCmd.Run()

	// Check for context cancellation/timeout first
	if ctx.Err() != nil {
		return sandbox.ExecResult{}, sandbox.NewError(
			sandbox.ErrExecTimeout, "execute", "", "command timed out", ctx.Err())
	}

	exitCode := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		} else {
			return sandbox.ExecResult{}, sandbox.NewError(
				sandbox.ErrExecFailed, "execute", "", err.Error(), err)
		}
	}

	return sandbox.ExecResult{
		ExitCode: exitCode,
		Stdout:   stdout.Bytes(),
		Stderr:   stderr.Bytes(),
	}, nil
}

// sanitizeEnv creates a safe environment.
func (w *Wrapper) sanitizeEnv(userEnv map[string]string) []string {
	strictVal := "0"
	if w.strict {
		strictVal = "1"
	}

	env := []string{
		fmt.Sprintf("PATH=%s", w.sanitizedPath()),
		fmt.Sprintf("HOME=%s", w.root),
		fmt.Sprintf("SANDBOX_ROOT=%s", w.root),
		fmt.Sprintf("SANDBOX_STRICT=%s", strictVal),
		"PWD=/",
	}

	for k, v := range userEnv {
		// Only sanitize values that are clearly absolute paths outside the sandbox
		// Don't rewrite values that merely contain "/" (e.g. URLs, version strings)
		if strings.HasPrefix(v, "/") && !strings.HasPrefix(v, w.root) {
			if resolved, err := pathutil.SecureJoin(w.root, v); err == nil {
				env = append(env, fmt.Sprintf("%s=%s", k, resolved))
			}
			// If SecureJoin fails (path escape), skip this env var for safety
			continue
		}
		env = append(env, fmt.Sprintf("%s=%s", k, v))
	}

	return env
}

// sanitizedPath returns a minimal safe PATH.
func (w *Wrapper) sanitizedPath() string {
	return "/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
}

// shellQuoteArgs joins arguments into a shell command string with proper quoting.
// It handles sh/bash -c specially: the command string after -c is passed through
// without single-quoting so that shell syntax (pipes, redirects, variable expansion)
// works correctly. All other arguments are single-quoted.
func shellQuoteArgs(args []string) string {
	var buf strings.Builder
	for i := 0; i < len(args); i++ {
		if i > 0 {
			buf.WriteByte(' ')
		}
		// Detect sh/bash -c pattern: if current arg is sh/bash and next is -c,
		// quote sh/bash and -c, but pass the command string through with double-quoting
		if (args[i] == "sh" || args[i] == "bash") && i+2 < len(args) && args[i+1] == "-c" {
			buf.WriteString(shellQuote(args[i]))
			buf.WriteByte(' ')
			buf.WriteString(shellQuote(args[i+1]))
			buf.WriteByte(' ')
			// The command string needs to preserve shell syntax, so double-quote it
			buf.WriteString(doubleQuote(args[i+2]))
			// Skip the -c and command args we already handled
			i += 2
			continue
		}
		buf.WriteString(shellQuote(args[i]))
	}
	return buf.String()
}

// doubleQuote wraps a string in double quotes, escaping embedded double quotes and backslashes.
// Double quotes allow variable expansion and shell syntax while protecting against word splitting.
func doubleQuote(s string) string {
	// Escape backslashes and double quotes
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}

// shellQuote wraps a string in single quotes, escaping any embedded single quotes.
func shellQuote(s string) string {
	// Replace ' with '\'' (end quote, escaped quote, start quote)
	escaped := strings.ReplaceAll(s, "'", "'\\''")
	return "'" + escaped + "'"
}

// Close cleans up resources.
func (w *Wrapper) Close() error {
	if w.scriptPath != "" {
		return os.Remove(w.scriptPath)
	}
	return nil
}

// Root returns the sandbox root directory.
func (w *Wrapper) Root() string {
	return w.root
}

// Shell returns the shell binary path.
func (w *Wrapper) Shell() string {
	return w.shell
}
