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
	root            string
	shell           string
	strict          bool
	allowedCommands []string
}

// Config for shell wrapper.
type Config struct {
	// Root is the required sandbox root directory.
	Root string

	// Shell is the shell binary to use (default: bash, fallback: sh).
	Shell string

	// Strict blocks commands with potential path arguments that can't be validated.
	Strict bool

	// AllowedCommands is a list of allowed command patterns.
	// Empty/nil means allow all commands (wildcard).
	// Supports exact match (e.g., "ls") or prefix match (e.g., "git:" matches "git status", "git log").
	AllowedCommands []string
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
		root:            rootAbs,
		shell:           shell,
		strict:          cfg.Strict,
		allowedCommands: cfg.AllowedCommands,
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

// extractCommandName extracts the base command name from a path.
// "/bin/ls" -> "ls", "git" -> "git"
func extractCommandName(cmd string) string {
	// Get the base name (strip path)
	base := filepath.Base(cmd)
	return base
}

// isCommandAllowed checks if cmdName matches any pattern in allowedCommands.
// Returns true if allowedCommands is empty/nil (wildcard default).
// Patterns:
//   - Exact match: "ls" matches "ls"
//   - Prefix match: "git:" matches "git:status", "git:log"
func (w *Wrapper) isCommandAllowed(cmdName string) bool {
	// Wildcard default: empty/nil means allow all
	if len(w.allowedCommands) == 0 {
		return true
	}

	// Normalize command name (strip path prefix)
	cmdName = extractCommandName(cmdName)

	for _, pattern := range w.allowedCommands {
		// Prefix pattern ending with ":"
		if strings.HasSuffix(pattern, ":") {
			if strings.HasPrefix(cmdName, pattern) {
				return true
			}
		} else {
			// Exact match
			if pattern == cmdName {
				return true
			}
		}
	}
	return false
}

// parseShellCommand parses a shell command string and extracts all command names.
// It handles command separators (;), pipes (|), logical operators (&&, ||),
// and command substitution ($() and “).
// Returns a list of command names found in the string.
// Maximum recursion depth of 10 for nested command substitution.
func parseShellCommand(cmdStr string, depth int) ([]string, error) {
	if depth > 10 {
		return nil, fmt.Errorf("maximum recursion depth exceeded")
	}

	var commands []string
	var current strings.Builder
	inSingleQuote := false
	inDoubleQuote := false
	escaped := false

	// Helper to add current command
	addCommand := func() {
		s := strings.TrimSpace(current.String())
		if s != "" {
			// Extract just the command name (first word)
			fields := strings.Fields(s)
			if len(fields) > 0 {
				commands = append(commands, extractCommandName(fields[0]))
			}
			current.Reset()
		}
	}

	// Helper to process command substitution
	processSubstitution := func(subst string) error {
		subst = strings.TrimSpace(subst)
		if subst == "" {
			return nil
		}
		// Recursively parse the substituted command
		subCommands, err := parseShellCommand(subst, depth+1)
		if err != nil {
			return err
		}
		commands = append(commands, subCommands...)
		return nil
	}

	for i := 0; i < len(cmdStr); i++ {
		c := cmdStr[i]

		if escaped {
			current.WriteByte(c)
			escaped = false
			continue
		}

		// Handle escape character
		if c == '\\' && !inSingleQuote {
			escaped = true
			current.WriteByte(c)
			continue
		}

		// Handle single quotes
		if c == '\'' && !inDoubleQuote {
			inSingleQuote = !inSingleQuote
			current.WriteByte(c)
			continue
		}

		// Handle double quotes
		if c == '"' && !inSingleQuote {
			inDoubleQuote = !inDoubleQuote
			current.WriteByte(c)
			continue
		}

		// Inside quotes, just accumulate
		if inSingleQuote || inDoubleQuote {
			current.WriteByte(c)
			continue
		}

		// Handle command substitution $(...)
		if c == '$' && i+1 < len(cmdStr) && cmdStr[i+1] == '(' {
			addCommand()
			// Find matching closing paren
			parenDepth := 1
			j := i + 2
			substStart := j
			for j < len(cmdStr) && parenDepth > 0 {
				if cmdStr[j] == '(' {
					parenDepth++
				} else if cmdStr[j] == ')' {
					parenDepth--
				}
				if parenDepth > 0 {
					j++
				}
			}
			if parenDepth == 0 {
				subst := cmdStr[substStart:j]
				if err := processSubstitution(subst); err != nil {
					return nil, err
				}
				i = j
			} else {
				current.WriteByte(c)
			}
			continue
		}

		// Handle backtick command substitution
		if c == '`' {
			addCommand()
			// Find matching backtick
			j := i + 1
			substStart := j
			for j < len(cmdStr) && cmdStr[j] != '`' {
				j++
			}
			if j < len(cmdStr) {
				subst := cmdStr[substStart:j]
				if err := processSubstitution(subst); err != nil {
					return nil, err
				}
				i = j
			} else {
				current.WriteByte(c)
			}
			continue
		}

		// Handle command separators and operators
		if c == ';' || c == '|' || c == '&' || c == '#' {
			addCommand()
			// Skip consecutive operator characters (&&, ||)
			for i+1 < len(cmdStr) && (cmdStr[i+1] == c || (c == '&' && cmdStr[i+1] == '&') || (c == '|' && cmdStr[i+1] == '|')) {
				i++
			}
			// Skip comment to end of line
			if c == '#' {
				break
			}
			continue
		}

		// Handle background operator &
		if c == '&' {
			addCommand()
			continue
		}

		// Handle newline as separator
		if c == '\n' {
			addCommand()
			continue
		}

		current.WriteByte(c)
	}

	addCommand()
	return commands, nil
}

// validateCommand checks if a command is allowed based on the allowlist.
// For sh/bash -c commands, it also validates inner commands.
func (w *Wrapper) validateCommand(args []string) error {
	if len(args) == 0 {
		return nil
	}

	cmdName := extractCommandName(args[0])

	// Handle shell commands with -c flag
	if cmdName == "sh" || cmdName == "bash" {
		// Find -c flag
		for i := 1; i < len(args)-1; i++ {
			if args[i] == "-c" {
				// Parse the command string
				cmdStr := args[i+1]
				innerCommands, err := parseShellCommand(cmdStr, 0)
				if err != nil {
					// Fail-closed: if parsing fails, block the command
					return errutil.CommandForbidden("execute", cmdName)
				}
				// Validate each inner command
				for _, innerCmd := range innerCommands {
					if !w.isCommandAllowed(innerCmd) {
						return errutil.CommandForbidden("execute", innerCmd)
					}
				}
				return nil
			}
		}
		// sh/bash without -c: allow the shell itself
		if !w.isCommandAllowed(cmdName) {
			return errutil.CommandForbidden("execute", cmdName)
		}
		return nil
	}

	// Regular command: check directly
	if !w.isCommandAllowed(cmdName) {
		return errutil.CommandForbidden("execute", cmdName)
	}

	return nil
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

	// Validate command against allowlist
	if err := w.validateCommand(cmd.Args); err != nil {
		return sandbox.ExecResult{}, err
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
