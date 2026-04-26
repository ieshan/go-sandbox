// Package shell provides a restricted shell wrapper for sandbox command execution.
package shell

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/ieshan/go-sandbox"
	"github.com/ieshan/go-sandbox/internal/errutil"
	"github.com/ieshan/go-sandbox/internal/pathutil"
)

// ExternalPathAction determines how to handle environment variables containing
// absolute paths that point outside the sandbox root.
type ExternalPathAction int

const (
	// ExternalPathRewrite rewrites external paths to be inside the sandbox root.
	// For example, "/usr/bin" becomes "/sandbox/usr/bin".
	ExternalPathRewrite ExternalPathAction = iota

	// ExternalPathSkip skips environment variables containing external paths.
	// The variable will not be present in the subprocess environment.
	ExternalPathSkip

	// ExternalPathReject returns an error if an external path is found,
	// causing the command execution to fail.
	ExternalPathReject
)

//go:embed wrapper.sh
var wrapperScriptTemplate string

// Wrapper provides a restricted shell wrapper for sandbox command execution.
type Wrapper struct {
	root                     string
	shell                    string
	strict                   bool
	allowedCommands          []string
	blockArithmeticExpansion bool
	externalPathAction       ExternalPathAction
	maxCommandDepth          int
	maxCommandCount          int
}

// Config for shell wrapper.
type Config struct {
	// Root is the required sandbox root directory.
	Root string

	// Shell is the shell binary to use (default: bash, fallback: sh).
	Shell string

	// Strict blocks commands with potential path arguments that can't be validated.
	Strict bool

	// AllowedCommands is a list of allowed command patterns using glob syntax.
	// Empty/nil means allow all commands (wildcard).
	// Patterns use filepath.Match and are matched against resolved command names.
	// For shell command strings this includes the effective command after wrappers
	// like "command", "env", "nohup", and "time" are stripped.
	// Supports:
	//   - Exact match: "ls" matches "ls"
	//   - Wildcard: "*" matches any command
	//   - Character classes: "[cm]at" matches "cat", "mat"
	AllowedCommands []string

	// BlockArithmeticExpansion prevents arithmetic expansion like $((expression))
	// from being evaluated. When false (default), arithmetic expansions are
	// allowed but not parsed as command substitutions.
	BlockArithmeticExpansion bool

	// ExternalPathAction determines how to handle environment variables
	// containing absolute paths outside the sandbox. Default is ExternalPathRewrite.
	ExternalPathAction ExternalPathAction

	// MaxCommandDepth is the maximum recursion depth for command substitution.
	// Default is 20. Increase for complex scripts, decrease for stricter limits.
	MaxCommandDepth int

	// MaxCommandCount is the maximum number of commands in a single parse.
	// Default is 100. Prevents breadth-based DoS attacks.
	MaxCommandCount int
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

	// Set defaults for limits
	maxDepth := cfg.MaxCommandDepth
	if maxDepth == 0 {
		maxDepth = 20
	}
	maxCount := cfg.MaxCommandCount
	if maxCount == 0 {
		maxCount = 100
	}

	w := &Wrapper{
		root:                     rootAbs,
		shell:                    shell,
		strict:                   cfg.Strict,
		allowedCommands:          cfg.AllowedCommands,
		blockArithmeticExpansion: cfg.BlockArithmeticExpansion,
		externalPathAction:       cfg.ExternalPathAction,
		maxCommandDepth:          maxDepth,
		maxCommandCount:          maxCount,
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

// extractEffectiveCommandName resolves the command that will actually execute
// from a shell command segment. It skips leading env assignments and wrappers
// such as "command", "builtin", "env", "nohup", and "time".
func extractEffectiveCommandName(fields []string) string {
	if len(fields) == 0 {
		return ""
	}

	i := 0
	for i < len(fields) {
		token := strings.Trim(fields[i], `"'`)
		if token == "" {
			i++
			continue
		}

		if strings.Contains(token, "=") && !strings.HasPrefix(token, "=") {
			i++
			continue
		}

		if token == "command" || token == "builtin" || token == "nohup" || token == "time" {
			i++
			continue
		}

		if token == "env" {
			i++
			for i < len(fields) {
				next := strings.Trim(fields[i], `"'`)
				if next == "" {
					i++
					continue
				}
				if strings.HasPrefix(next, "-") {
					i++
					continue
				}
				if strings.Contains(next, "=") && !strings.HasPrefix(next, "=") {
					i++
					continue
				}
				break
			}
			continue
		}

		return extractCommandName(token)
	}

	return ""
}

// isCommandAllowed checks if cmdName matches any pattern in allowedCommands.
// Returns true if allowedCommands is empty/nil (wildcard default).
// Patterns use filepath.Match glob syntax:
//   - Exact match: "ls" matches "ls"
//   - Wildcard: "*" matches any command
//   - Character class: "[cm]at" matches "cat", "mat"
func (w *Wrapper) isCommandAllowed(cmdName string) bool {
	// Wildcard default: empty/nil means allow all
	if len(w.allowedCommands) == 0 {
		return true
	}

	// Normalize command name (strip path prefix)
	cmdName = extractCommandName(cmdName)

	for _, pattern := range w.allowedCommands {
		// Use glob matching via filepath.Match
		matched, err := filepath.Match(pattern, cmdName)
		if err == nil && matched {
			return true
		}
	}
	return false
}

// parseShellCommand parses a shell command string and extracts all command names.
// It handles command separators (;), pipes (|), logical operators (&&, ||),
// command substitution ($() and "`"), arithmetic expansion ($(( ))), and
// ANSI-C quoted strings ($'...').
// Returns a list of command names found in the string.
// Maximum recursion depth and command count are configurable via Config.
func (w *Wrapper) parseShellCommand(cmdStr string, depth int, cmdCount *int) ([]string, error) {
	if depth > w.maxCommandDepth {
		return nil, fmt.Errorf("maximum recursion depth (%d) exceeded", w.maxCommandDepth)
	}

	var commands []string
	var current strings.Builder
	inSingleQuote := false
	inDoubleQuote := false
	inANSIQuote := false // $'...' style quoting
	escaped := false

	// Helper to add current command
	addCommand := func() error {
		s := strings.TrimSpace(current.String())
		if s == "" {
			return nil
		}

		fields := strings.Fields(s)
		cmd := extractEffectiveCommandName(fields)
		if cmd == "" {
			current.Reset()
			return nil
		}

		commands = append(commands, cmd)
		*cmdCount++
		if *cmdCount > w.maxCommandCount {
			return fmt.Errorf("maximum command count (%d) exceeded", w.maxCommandCount)
		}

		current.Reset()
		return nil
	}

	// Helper to process command substitution
	processSubstitution := func(subst string) error {
		subst = strings.TrimSpace(subst)
		if subst == "" {
			return nil
		}
		// Recursively parse the substituted command
		subCommands, err := w.parseShellCommand(subst, depth+1, cmdCount)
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

		// Handle escape character (but not in single quotes or ANSI quotes)
		if c == '\\' && !inSingleQuote && !inANSIQuote {
			escaped = true
			current.WriteByte(c)
			continue
		}

		// Handle ANSI-C quoting: $'...'
		if c == '$' && i+1 < len(cmdStr) && cmdStr[i+1] == '\'' && !inDoubleQuote && !inSingleQuote {
			inANSIQuote = true
			i++ // skip the quote
			current.WriteByte(c)
			current.WriteByte('\'')
			continue
		}

		if inANSIQuote {
			if c == '\'' {
				inANSIQuote = false
			}
			current.WriteByte(c)
			continue
		}

		// Handle single quotes
		if c == '\'' && !inDoubleQuote {
			inSingleQuote = !inSingleQuote
			continue
		}

		// Handle double quotes
		if c == '"' && !inSingleQuote {
			inDoubleQuote = !inDoubleQuote
			continue
		}

		// Inside quotes, just accumulate
		if inSingleQuote || inDoubleQuote {
			current.WriteByte(c)
			continue
		}

		// Handle command substitution $(...) and arithmetic expansion $((...))
		if c == '$' && i+1 < len(cmdStr) && cmdStr[i+1] == '(' {
			// Check if this is arithmetic expansion $((...)) vs command substitution $(...)
			if i+2 < len(cmdStr) && cmdStr[i+2] == '(' {
				// Arithmetic expansion $((expression))
				if w.blockArithmeticExpansion {
					return nil, fmt.Errorf("arithmetic expansion blocked")
				}
				// Skip the arithmetic expression without parsing as command
				arithDepth := 2 // We already saw $((
				j := i + 3
				for j < len(cmdStr) && arithDepth > 0 {
					if cmdStr[j] == '(' {
						arithDepth++
					} else if cmdStr[j] == ')' {
						arithDepth--
					}
					if arithDepth > 0 {
						j++
					} else {
						j++ // consume final )
					}
				}
				i = j - 1 // -1 because loop will increment
				continue
			}
			// Command substitution $(...)
			if err := addCommand(); err != nil {
				return nil, err
			}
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
			if err := addCommand(); err != nil {
				return nil, err
			}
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
			if err := addCommand(); err != nil {
				return nil, err
			}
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

		// Handle newline as separator
		if c == '\n' {
			if err := addCommand(); err != nil {
				return nil, err
			}
			continue
		}

		current.WriteByte(c)
	}

	if err := addCommand(); err != nil {
		return nil, err
	}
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
				innerCommands, err := w.parseShellCommand(cmdStr, 0, new(0))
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

// containsProcessSubstitution checks for process substitution syntax in command arguments.
// Process substitution like <(command) can bypass path validation wrappers.
func (w *Wrapper) containsProcessSubstitution(args []string) bool {
	for _, arg := range args {
		// Check for <( and >( patterns
		if strings.ContainsFunc(arg, func(r rune) bool {
			return r == '<' || r == '>'
		}) && strings.Contains(arg, "(") {
			// More precise check for process substitution patterns
			if strings.Contains(arg, "<(") || strings.Contains(arg, ">(") {
				return true
			}
		}
	}
	return false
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

	// Pre-flight check: detect process substitution attempts
	if w.containsProcessSubstitution(cmd.Args) {
		return sandbox.ExecResult{}, errutil.CommandBlocked("execute", "process substitution")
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
	sanitizedEnv, err := w.sanitizeEnv(cmd.Env)
	if err != nil {
		return sandbox.ExecResult{}, err
	}
	execCmd := exec.CommandContext(ctx, w.shell, "-c", shellCmd)
	execCmd.Dir = workDir
	execCmd.Env = sanitizedEnv

	// Set stdin if provided
	if cmd.Stdin != nil {
		execCmd.Stdin = bytes.NewReader(cmd.Stdin)
	}

	// Execute
	var stdout, stderr bytes.Buffer
	execCmd.Stdout = &stdout
	execCmd.Stderr = &stderr

	err = execCmd.Run()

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

// sanitizeEnv creates a safe environment based on the ExternalPathAction configuration.
// All paths are validated using TOCTOU-safe resolution to prevent escape attempts.
func (w *Wrapper) sanitizeEnv(userEnv map[string]string) ([]string, error) {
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

	// Clone userEnv to avoid mutating input
	safeEnv := maps.Clone(userEnv)

	for k, v := range safeEnv {
		// Check if value looks like an absolute path
		if !looksLikeAbsolutePath(v) {
			// Not a path, pass through
			env = append(env, fmt.Sprintf("%s=%s", k, v))
			continue
		}

		// Validate the path using SecureJoin for TOCTOU safety
		resolved, err := w.validateEnvPath(v)
		if err != nil {
			// Path validation failed
			switch w.externalPathAction {
			case ExternalPathSkip:
				// Silently skip this variable
				continue
			case ExternalPathReject:
				return nil, errutil.InvalidPath("env", k,
					fmt.Sprintf("environment variable %s contains invalid path: %v", k, err), nil)
			case ExternalPathRewrite:
				// Default: skip if we can't safely rewrite
				continue
			}
		}

		// Path is valid, check if it's within root
		if !strings.HasPrefix(resolved, w.root) {
			// Path is outside root
			switch w.externalPathAction {
			case ExternalPathSkip:
				continue
			case ExternalPathReject:
				return nil, errutil.InvalidPath("env", k,
					fmt.Sprintf("environment variable %s path outside sandbox: %s", k, resolved), nil)
			case ExternalPathRewrite:
				// Attempt to rewrite: map outside path to sandbox-relative
				rewritten := w.rewriteExternalPath(v)
				if rewritten != "" {
					env = append(env, fmt.Sprintf("%s=%s", k, rewritten))
				}
				continue
			}
		}

		// Path is within root, use as-is
		env = append(env, fmt.Sprintf("%s=%s", k, v))
	}

	return env, nil
}

// looksLikeAbsolutePath checks if a string looks like an absolute filesystem path.
// It excludes URLs, semantic versions, and other non-path patterns.
func looksLikeAbsolutePath(v string) bool {
	if !strings.HasPrefix(v, "/") {
		return false
	}

	// Exclude URLs
	if strings.Contains(v, "://") {
		return false
	}

	// Exclude semantic versions that look like paths (e.g., "/v1.2.3")
	if matchesSemverPattern(v) {
		return false
	}

	// Must have reasonable path structure
	if len(v) > 1 && v[1] == ':' {
		// Windows-style path - shouldn't happen on Unix but check anyway
		return false
	}

	return true
}

// matchesSemverPattern checks if a string matches a semantic version pattern.
func matchesSemverPattern(v string) bool {
	// Simple check: /vX.Y.Z pattern
	if len(v) < 4 {
		return false
	}
	if v[0] != '/' || v[1] != 'v' {
		return false
	}
	// Check for version-like pattern
	parts := strings.Split(v[2:], ".")
	if len(parts) >= 2 {
		// Looks like a version
		return true
	}
	return false
}

// validateEnvPath validates a path from an environment variable.
// It uses SecureJoin to ensure TOCTOU safety.
func (w *Wrapper) validateEnvPath(v string) (string, error) {
	// First check for obvious escape attempts
	if strings.Contains(v, "..") {
		// Contains parent directory references - needs resolution
		return pathutil.SecureJoin(w.root, v)
	}

	// For simple paths, still validate they don't escape
	if filepath.IsAbs(v) {
		// Check if it's within root using SecureJoin
		return pathutil.SecureJoin(w.root, v)
	}

	// Relative path - resolve against root
	return pathutil.SecureJoin(w.root, v)
}

// rewriteExternalPath attempts to rewrite an external path to be within sandbox.
// Returns empty string if rewriting is not possible.
func (w *Wrapper) rewriteExternalPath(v string) string {
	// Try to resolve the path
	absPath, err := filepath.Abs(v)
	if err != nil {
		return ""
	}

	// Get the last component
	base := filepath.Base(absPath)
	if base == "/" || base == "." {
		return ""
	}

	// Rewrite to sandbox root with the base component
	rewritten := filepath.Join(w.root, base)

	// Verify the rewritten path is valid
	if _, err := pathutil.SecureJoin(w.root, base); err != nil {
		return ""
	}

	return rewritten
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
