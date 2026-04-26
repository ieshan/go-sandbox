// Package shell provides a restricted shell wrapper for sandbox command execution.
package shell

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/ieshan/go-sandbox"
	"github.com/ieshan/go-sandbox/internal/errutil"
	"github.com/ieshan/go-sandbox/internal/pathutil"
)

//go:embed wrapper.sh
var wrapperScriptTemplate string

// Wrapper provides a restricted shell for sandbox command execution.
type Wrapper struct {
	root   string
	shell  string
	strict bool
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
		return nil, errutil.InvalidPath("shell", cfg.Root, "failed to resolve root", err)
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
		return nil, errutil.InvalidPath("shell", cfg.Root, "root does not exist", err)
	}
	if !info.IsDir() {
		return nil, errutil.InvalidPath("shell", cfg.Root, "root is not a directory", nil)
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

// buildWrapperScript generates the shell wrapper script content.
func (w *Wrapper) buildWrapperScript() string {
	strictMode := "0"
	if w.strict {
		strictMode = "1"
	}

	// Replace placeholders in the embedded template
	script := strings.ReplaceAll(wrapperScriptTemplate, "{{SANDBOX_ROOT}}", fmt.Sprintf("%q", w.root))
	script = strings.ReplaceAll(script, "{{SANDBOX_STRICT}}", strictMode)
	return script
}

// Exec runs a command through the restricted shell wrapper.
func (w *Wrapper) Exec(ctx context.Context, cmd sandbox.Command) (sandbox.ExecResult, error) {
	if len(cmd.Args) == 0 {
		return sandbox.ExecResult{}, errutil.InvalidCommand("execute", "empty command")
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

	// Build the shell command with embedded wrapper script
	// The wrapper script defines sandbox protection functions inline
	// Properly quote each argument to prevent word splitting and globbing
	userCmd := shellQuoteArgs(cmd.Args)
	wrapperScript := strings.TrimSpace(w.buildWrapperScript())

	// Build shell command: wrapper + optional cd + user command
	shellCmd := wrapperScript
	if cmd.WorkingDir != "" {
		// Use the relative path for cd so _sandbox_vwd gets set correctly
		shellCmd += "; cd " + shellQuote(cmd.WorkingDir)
	}
	shellCmd += "; " + userCmd

	// Create and configure the command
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
		return sandbox.ExecResult{}, errutil.ExecTimeout("execute", ctx.Err())
	}

	exitCode := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		} else {
			return sandbox.ExecResult{}, errutil.ExecFailed("execute", err.Error(), err)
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

// Close is a no-op for resource cleanup (previously cleaned up temp files).
func (w *Wrapper) Close() error {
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
