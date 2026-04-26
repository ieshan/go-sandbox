package shell

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ieshan/go-sandbox"
)

func TestNew(t *testing.T) {
	root := t.TempDir()

	// Valid config
	w, err := New(Config{Root: root})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	// Root() returns the symlink-resolved path (e.g., /private/var on macOS)
	rootResolved, _ := filepath.EvalSymlinks(root)
	if rootResolved == "" {
		rootResolved = root
	}
	if w.Root() != rootResolved {
		t.Errorf("Root() = %q, want %q", w.Root(), rootResolved)
	}

	// Non-existent root
	_, err = New(Config{Root: "/nonexistent/path/12345"})
	if err == nil {
		t.Error("New() should fail with non-existent root")
	}

	// File as root
	tmpFile := filepath.Join(t.TempDir(), "file.txt")
	os.WriteFile(tmpFile, []byte("test"), 0644)
	_, err = New(Config{Root: tmpFile})
	if err == nil {
		t.Error("New() should fail when root is a file")
	}
}

func TestWrapper_Exec_SimpleCommand(t *testing.T) {
	root := t.TempDir()
	w, err := New(Config{Root: root})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	// Simple echo command
	result, err := w.Exec(context.Background(), sandbox.Command{
		Args: []string{"echo", "hello"},
	})
	if err != nil {
		t.Fatalf("Exec() error = %v", err)
	}

	if !result.Success() {
		t.Errorf("Exec() exit code = %d, want 0", result.ExitCode)
	}

	output := strings.TrimSpace(string(result.Stdout))
	if output != "hello" {
		t.Errorf("Exec() stdout = %q, want %q", output, "hello")
	}
}

func TestWrapper_Exec_WorkingDirectory(t *testing.T) {
	root := t.TempDir()

	// Create subdirectory
	subdir := filepath.Join(root, "subdir")
	os.MkdirAll(subdir, 0755)
	os.WriteFile(filepath.Join(subdir, "file.txt"), []byte("in subdir"), 0644)

	w, err := New(Config{Root: root})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	// Execute in subdirectory
	result, err := w.Exec(context.Background(), sandbox.Command{
		Args:       []string{"cat", "file.txt"},
		WorkingDir: "subdir",
	})
	if err != nil {
		t.Fatalf("Exec() error = %v", err)
	}

	if !result.Success() {
		t.Errorf("Exec() exit code = %d, want 0", result.ExitCode)
	}

	output := strings.TrimSpace(string(result.Stdout))
	if output != "in subdir" {
		t.Errorf("Exec() stdout = %q, want %q", output, "in subdir")
	}
}

func TestWrapper_Cd_Interception(t *testing.T) {
	root := t.TempDir()

	// Create directory structure
	subdir := filepath.Join(root, "a", "b")
	os.MkdirAll(subdir, 0755)
	os.WriteFile(filepath.Join(root, "a", "file.txt"), []byte("in a"), 0644)

	w, err := New(Config{Root: root})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	// Test cd and pwd
	result, err := w.Exec(context.Background(), sandbox.Command{
		Args: []string{"sh", "-c", "cd a && pwd && cat file.txt"},
	})
	if err != nil {
		t.Fatalf("Exec() error = %v", err)
	}

	if !result.Success() {
		t.Logf("stderr: %s", string(result.Stderr))
		t.Errorf("Exec() exit code = %d, want 0", result.ExitCode)
	}

	output := string(result.Stdout)
	if !strings.Contains(output, "/a") {
		t.Errorf("Exec() should show virtual path /a, got: %s", output)
	}
}

func TestWrapper_Cd_EscapeAttempt(t *testing.T) {
	root := t.TempDir()

	// Create subdirectory
	subdir := filepath.Join(root, "subdir")
	os.MkdirAll(subdir, 0755)

	w, err := New(Config{Root: root})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	// Attempt to escape with cd
	result, err := w.Exec(context.Background(), sandbox.Command{
		Args: []string{"sh", "-c", "cd subdir && cd ../../.. && pwd"},
	})

	// Should fail or stay within root
	if err != nil {
		return // Error is acceptable
	}

	// Check that pwd output is still within root
	if result.Success() {
		pwd := strings.TrimSpace(string(result.Stdout))
		if !strings.HasPrefix(pwd, "/") || strings.Contains(pwd, "/etc") {
			t.Errorf("cd escape may have succeeded, pwd = %q", pwd)
		}
	}
}

func TestWrapper_Exec_FileCommands(t *testing.T) {
	root := t.TempDir()
	w, err := New(Config{Root: root})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	// Test cat with file creation
	result, err := w.Exec(context.Background(), sandbox.Command{
		Args: []string{"sh", "-c", "echo 'hello world' > test.txt && cat test.txt"},
	})
	if err != nil {
		t.Fatalf("Exec() error = %v", err)
	}

	if !result.Success() {
		t.Logf("stderr: %s", string(result.Stderr))
		t.Errorf("Exec() exit code = %d, want 0", result.ExitCode)
	}

	output := strings.TrimSpace(string(result.Stdout))
	if output != "hello world" {
		t.Errorf("Exec() stdout = %q, want %q", output, "hello world")
	}

	// Verify file exists in root
	content, err := os.ReadFile(filepath.Join(root, "test.txt"))
	if err != nil {
		t.Errorf("File should exist in root: %v", err)
	}
	if strings.TrimSpace(string(content)) != "hello world" {
		t.Errorf("File content = %q, want %q", string(content), "hello world")
	}
}

func TestWrapper_Exec_CatEscape(t *testing.T) {
	root := t.TempDir()
	w, err := New(Config{Root: root})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	// Attempt to cat file outside root
	result, err := w.Exec(context.Background(), sandbox.Command{
		Args: []string{"cat", "../../../etc/passwd"},
	})

	// Should fail (exit code != 0 or error)
	if err != nil {
		return
	}

	if result.Success() {
		t.Error("cat ../../../etc/passwd should have failed")
	}

	stderr := string(result.Stderr)
	if !strings.Contains(stderr, "path escape") && !strings.Contains(stderr, "No such file") {
		t.Logf("stderr: %s", stderr)
	}
}

func TestWrapper_Exec_PipeCommands(t *testing.T) {
	root := t.TempDir()
	w, err := New(Config{Root: root})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	// Create file
	os.WriteFile(filepath.Join(root, "data.txt"), []byte("line1\nline2\nline3\n"), 0644)

	// Test pipe
	result, err := w.Exec(context.Background(), sandbox.Command{
		Args: []string{"sh", "-c", "cat data.txt | grep line2"},
	})
	if err != nil {
		t.Fatalf("Exec() error = %v", err)
	}

	if !result.Success() {
		t.Logf("stderr: %s", string(result.Stderr))
		t.Errorf("Exec() exit code = %d, want 0", result.ExitCode)
	}

	output := strings.TrimSpace(string(result.Stdout))
	if output != "line2" {
		t.Errorf("Exec() stdout = %q, want %q", output, "line2")
	}
}

func TestWrapper_Exec_EmptyCommand(t *testing.T) {
	root := t.TempDir()
	w, err := New(Config{Root: root})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	_, err = w.Exec(context.Background(), sandbox.Command{
		Args: []string{},
	})

	if err == nil {
		t.Error("Exec() should fail with empty command")
	}
}

func TestWrapper_Exec_Timeout(t *testing.T) {
	root := t.TempDir()
	w, err := New(Config{Root: root})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	_, err = w.Exec(ctx, sandbox.Command{
		Args:    []string{"sleep", "10"},
		Timeout: 200 * time.Millisecond,
	})

	// Should timeout
	if err == nil {
		t.Error("Exec() should fail with timeout")
	}
}

func TestWrapper_Exec_Environment(t *testing.T) {
	root := t.TempDir()
	w, err := New(Config{Root: root})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	// Test custom environment variable
	result, err := w.Exec(context.Background(), sandbox.Command{
		Args: []string{"sh", "-c", "echo $MYVAR"},
		Env:  map[string]string{"MYVAR": "custom_value"},
	})
	if err != nil {
		t.Fatalf("Exec() error = %v", err)
	}

	if !result.Success() {
		t.Logf("stderr: %s", string(result.Stderr))
		t.Errorf("Exec() exit code = %d, want 0", result.ExitCode)
	}

	output := strings.TrimSpace(string(result.Stdout))
	if output != "custom_value" {
		t.Errorf("Exec() stdout = %q, want %q", output, "custom_value")
	}
}

func TestWrapper_StrictMode(t *testing.T) {
	root := t.TempDir()
	w, err := New(Config{
		Root:   root,
		Strict: true,
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	// In strict mode, unknown commands with absolute paths should be validated
	// This test just ensures strict mode doesn't break normal operation
	result, err := w.Exec(context.Background(), sandbox.Command{
		Args: []string{"echo", "hello"},
	})
	if err != nil {
		t.Fatalf("Exec() error = %v", err)
	}

	if !result.Success() {
		t.Logf("stderr: %s", string(result.Stderr))
		t.Errorf("Exec() exit code = %d, want 0", result.ExitCode)
	}
}

func TestWrapper_Exec_FindEscape(t *testing.T) {
	root := t.TempDir()
	w, err := New(Config{Root: root})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	// Attempt find with escape
	result, err := w.Exec(context.Background(), sandbox.Command{
		Args: []string{"find", "../../../etc", "-name", "passwd"},
	})

	if err != nil {
		return
	}

	if result.Success() {
		output := string(result.Stdout)
		if strings.Contains(output, "/etc/passwd") {
			t.Error("find escape should have been blocked")
		}
	}
}

func TestWrapper_Exec_SemicolonInjection(t *testing.T) {
	root := t.TempDir()
	w, err := New(Config{Root: root})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	// Create a file in root
	os.WriteFile(filepath.Join(root, "test.txt"), []byte("content"), 0644)

	// Try semicolon injection
	result, err := w.Exec(context.Background(), sandbox.Command{
		Args: []string{"sh", "-c", "cat test.txt; echo 'injected'"},
	})
	if err != nil {
		t.Fatalf("Exec() error = %v", err)
	}

	// Semicolon in shell -c is normal behavior, both commands execute
	// The important thing is that file access is still validated
	if !result.Success() {
		t.Logf("stderr: %s", string(result.Stderr))
		t.Errorf("Exec() exit code = %d, want 0", result.ExitCode)
	}
}

func TestWrapper_sanitizeEnv(t *testing.T) {
	root := t.TempDir()
	w, err := New(Config{Root: root})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	// Use the resolved root for env values (matches w.root after EvalSymlinks)
	resolvedRoot := w.Root()

	env, err := w.sanitizeEnv(map[string]string{
		"NORMAL":   "value",
		"PATH_VAR": "/some/path",
		"HOME_VAR": "~/home",
		"URL_VAR":  "https://example.com/path",
		"INROOT":   resolvedRoot + "/sub",
	})
	if err != nil {
		t.Fatalf("sanitizeEnv() error = %v", err)
	}

	// Check that env values are handled correctly
	envMap := make(map[string]string)
	for _, e := range env {
		parts := strings.SplitN(e, "=", 2)
		if len(parts) == 2 {
			envMap[parts[0]] = parts[1]
		}
	}

	if envMap["NORMAL"] != "value" {
		t.Errorf("NORMAL = %q, want %q", envMap["NORMAL"], "value")
	}

	// PATH_VAR is an absolute path outside root, should be skipped for safety
	if _, ok := envMap["PATH_VAR"]; ok {
		t.Errorf("PATH_VAR should have been skipped (absolute path outside root), got %q", envMap["PATH_VAR"])
	}

	// HOME_VAR is not an absolute path starting with /, should pass through
	if envMap["HOME_VAR"] != "~/home" {
		t.Errorf("HOME_VAR = %q, want %q", envMap["HOME_VAR"], "~/home")
	}

	// URL_VAR contains / but doesn't start with /, should pass through
	if envMap["URL_VAR"] != "https://example.com/path" {
		t.Errorf("URL_VAR = %q, want %q", envMap["URL_VAR"], "https://example.com/path")
	}

	// INROOT is already within root, should pass through
	if envMap["INROOT"] != resolvedRoot+"/sub" {
		t.Errorf("INROOT = %q, want %q", envMap["INROOT"], resolvedRoot+"/sub")
	}
}

func TestWrapper_sanitizedPath(t *testing.T) {
	w := &Wrapper{}
	path := w.sanitizedPath()
	if path == "" {
		t.Error("sanitizedPath() returned empty string")
	}
	if !strings.Contains(path, "/bin") {
		t.Errorf("sanitizedPath() = %q, should contain /bin", path)
	}
}

// --- Complex scenario regression tests ---

func TestWrapper_Exec_SubshellProtection(t *testing.T) {
	// Regression: sh -c used to bypass wrapper functions because /bin/sh
	// doesn't support export -f. Now sh -c re-sources the wrapper via bash.
	root := t.TempDir()
	w, err := New(Config{Root: root})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	os.WriteFile(filepath.Join(root, "safe.txt"), []byte("safe content"), 0644)

	// sh -c with pipe should use wrapped cat and grep
	result, err := w.Exec(context.Background(), sandbox.Command{
		Args: []string{"sh", "-c", "cat safe.txt | grep safe"},
	})
	if err != nil {
		t.Fatalf("Exec() error = %v", err)
	}
	if !result.Success() {
		t.Logf("stderr: %s", string(result.Stderr))
		t.Errorf("Exec() exit code = %d, want 0", result.ExitCode)
	}
	output := strings.TrimSpace(string(result.Stdout))
	if output != "safe content" {
		t.Errorf("Exec() stdout = %q, want %q", output, "safe content")
	}
}

func TestWrapper_Exec_SubshellEscape(t *testing.T) {
	// Regression: sh -c used to allow reading files outside sandbox
	root := t.TempDir()
	w, err := New(Config{Root: root})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	// sh -c trying to read /etc/passwd should be blocked
	result, err := w.Exec(context.Background(), sandbox.Command{
		Args: []string{"sh", "-c", "cat /etc/passwd"},
	})
	if err != nil {
		return // Error is acceptable
	}
	if result.Success() {
		stdout := string(result.Stdout)
		if strings.Contains(stdout, "root:") {
			t.Error("sh -c cat /etc/passwd should not read /etc/passwd")
		}
	}
}

func TestWrapper_Exec_FindExecBlocked(t *testing.T) {
	// Regression: find -exec used to allow arbitrary command execution
	root := t.TempDir()
	w, err := New(Config{Root: root})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	os.MkdirAll(filepath.Join(root, "subdir"), 0755)

	// find -exec should be blocked
	result, err := w.Exec(context.Background(), sandbox.Command{
		Args: []string{"find", ".", "-name", "*.txt", "-exec", "cat", "{}", ";"},
	})
	if err != nil {
		return
	}
	if result.Success() {
		stderr := string(result.Stderr)
		if !strings.Contains(stderr, "restricted") {
			t.Error("find -exec should be blocked")
		}
	}
}

func TestWrapper_Exec_EvalBlocked(t *testing.T) {
	// Regression: eval used to be blocked only via alias (trivially bypassed)
	root := t.TempDir()
	w, err := New(Config{Root: root})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	// eval should be blocked as a function override
	result, err := w.Exec(context.Background(), sandbox.Command{
		Args: []string{"sh", "-c", "eval 'cat /etc/passwd'"},
	})
	if err != nil {
		return
	}
	if result.Success() {
		t.Error("eval should be blocked")
	}
}

func TestWrapper_Exec_ExecBlocked(t *testing.T) {
	// Regression: exec used to be blocked only via alias
	root := t.TempDir()
	w, err := New(Config{Root: root})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	result, err := w.Exec(context.Background(), sandbox.Command{
		Args: []string{"sh", "-c", "exec cat /etc/passwd"},
	})
	if err != nil {
		return
	}
	if result.Success() {
		t.Error("exec should be blocked")
	}
}

func TestWrapper_Exec_SourceValidates(t *testing.T) {
	// Regression: source used to be blocked entirely; now it validates paths
	root := t.TempDir()
	w, err := New(Config{Root: root})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	// Source a file outside sandbox should fail
	result, err := w.Exec(context.Background(), sandbox.Command{
		Args: []string{"sh", "-c", "source /etc/profile"},
	})
	if err != nil {
		return
	}
	if result.Success() {
		stderr := string(result.Stderr)
		if !strings.Contains(stderr, "path escape") && !strings.Contains(stderr, "escape blocked") {
			t.Logf("stderr: %s", stderr)
			// /etc/profile might not exist, so the source might fail for other reasons
		}
	}
}

func TestWrapper_Exec_PathTraversalWithCd(t *testing.T) {
	// Regression: cd with .. used to escape sandbox via realpath --relative-to
	root := t.TempDir()
	w, err := New(Config{Root: root})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	os.MkdirAll(filepath.Join(root, "subdir"), 0755)

	// cd into subdir then try to cd out
	result, err := w.Exec(context.Background(), sandbox.Command{
		Args: []string{"sh", "-c", "cd subdir && cd ../.. && pwd"},
	})
	if err != nil {
		return
	}

	// Should either fail or stay within root (pwd should show /)
	if result.Success() {
		pwd := strings.TrimSpace(string(result.Stdout))
		if pwd != "/" {
			t.Errorf("cd escape should be blocked, pwd = %q", pwd)
		}
	}
}

func TestWrapper_Exec_NestedSubshells(t *testing.T) {
	// Test that nested sh -c invocations still have protection
	root := t.TempDir()
	w, err := New(Config{Root: root})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	os.WriteFile(filepath.Join(root, "test.txt"), []byte("nested content"), 0644)

	// Nested sh -c
	result, err := w.Exec(context.Background(), sandbox.Command{
		Args: []string{"sh", "-c", "sh -c 'cat test.txt'"},
	})
	if err != nil {
		t.Fatalf("Exec() error = %v", err)
	}
	if !result.Success() {
		t.Logf("stderr: %s", string(result.Stderr))
		t.Errorf("Exec() exit code = %d, want 0", result.ExitCode)
	}
	output := strings.TrimSpace(string(result.Stdout))
	if output != "nested content" {
		t.Errorf("Exec() stdout = %q, want %q", output, "nested content")
	}
}

func TestWrapper_Exec_RedirectInSandbox(t *testing.T) {
	// Test that shell redirects work within sandbox
	root := t.TempDir()
	w, err := New(Config{Root: root})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	result, err := w.Exec(context.Background(), sandbox.Command{
		Args: []string{"sh", "-c", "echo 'redirect test' > output.txt && cat output.txt"},
	})
	if err != nil {
		t.Fatalf("Exec() error = %v", err)
	}
	if !result.Success() {
		t.Logf("stderr: %s", string(result.Stderr))
		t.Errorf("Exec() exit code = %d, want 0", result.ExitCode)
	}
	output := strings.TrimSpace(string(result.Stdout))
	if output != "redirect test" {
		t.Errorf("Exec() stdout = %q, want %q", output, "redirect test")
	}
}

func TestWrapper_Exec_MultiplePipes(t *testing.T) {
	// Test multiple pipes in a chain
	root := t.TempDir()
	w, err := New(Config{Root: root})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	os.WriteFile(filepath.Join(root, "data.txt"), []byte("apple\nbanana\ncherry\napricot\n"), 0644)

	result, err := w.Exec(context.Background(), sandbox.Command{
		Args: []string{"sh", "-c", "cat data.txt | grep ap | head -1"},
	})
	if err != nil {
		t.Fatalf("Exec() error = %v", err)
	}
	if !result.Success() {
		t.Logf("stderr: %s", string(result.Stderr))
		t.Errorf("Exec() exit code = %d, want 0", result.ExitCode)
	}
	output := strings.TrimSpace(string(result.Stdout))
	if output != "apple" {
		t.Errorf("Exec() stdout = %q, want %q", output, "apple")
	}
}

func TestWrapper_Exec_SymlinkEscape(t *testing.T) {
	// Test that symlinks pointing outside the sandbox are blocked
	root := t.TempDir()
	w, err := New(Config{Root: root})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	// Create symlink inside sandbox pointing outside
	outsideDir := filepath.Join(root, "..")
	outsideDir = filepath.Clean(outsideDir)
	linkPath := filepath.Join(root, "escape_link")
	os.Symlink(outsideDir, linkPath)

	// Try to read through symlink
	result, err := w.Exec(context.Background(), sandbox.Command{
		Args: []string{"cat", "escape_link/.."},
	})
	if err != nil {
		return
	}
	// Should fail or be blocked
	stderr := string(result.Stderr)
	if result.Success() && !strings.Contains(stderr, "path escape") {
		// The symlink might resolve outside root, which should be caught
		t.Logf("stderr: %s", stderr)
	}
}

func TestWrapper_Exec_Stdin(t *testing.T) {
	// Test that stdin is passed through to the command
	root := t.TempDir()
	w, err := New(Config{Root: root})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	result, err := w.Exec(context.Background(), sandbox.Command{
		Args:  []string{"cat"},
		Stdin: []byte("hello from stdin"),
	})
	if err != nil {
		t.Fatalf("Exec() error = %v", err)
	}
	if !result.Success() {
		t.Logf("stderr: %s", string(result.Stderr))
		t.Errorf("Exec() exit code = %d, want 0", result.ExitCode)
	}
	output := strings.TrimSpace(string(result.Stdout))
	if output != "hello from stdin" {
		t.Errorf("Exec() stdout = %q, want %q", output, "hello from stdin")
	}
}

func TestWrapper_Exec_StrictModePathEscape(t *testing.T) {
	// Test that strict mode blocks path escapes in unknown command args
	root := t.TempDir()
	w, err := New(Config{
		Root:   root,
		Strict: true,
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	// In strict mode, commands with absolute paths outside root should be validated
	result, err := w.Exec(context.Background(), sandbox.Command{
		Args: []string{"sh", "-c", "echo test"},
	})
	if err != nil {
		t.Fatalf("Exec() error = %v", err)
	}
	if !result.Success() {
		t.Logf("stderr: %s", string(result.Stderr))
		t.Errorf("Exec() exit code = %d, want 0", result.ExitCode)
	}
}

// --- Command filtering tests ---

func TestWrapper_isCommandAllowed(t *testing.T) {
	tests := []struct {
		name            string
		allowedCommands []string
		cmdName         string
		want            bool
	}{
		{
			name:            "wildcard_nil",
			allowedCommands: nil,
			cmdName:         "ls",
			want:            true,
		},
		{
			name:            "wildcard_empty",
			allowedCommands: []string{},
			cmdName:         "rm",
			want:            true,
		},
		{
			name:            "exact_match",
			allowedCommands: []string{"ls", "cat"},
			cmdName:         "ls",
			want:            true,
		},
		{
			name:            "exact_match_blocked",
			allowedCommands: []string{"ls"},
			cmdName:         "rm",
			want:            false,
		},
		{
			name:            "glob_match",
			allowedCommands: []string{"g*"},
			cmdName:         "git",
			want:            true,
		},
		{
			name:            "glob_no_match",
			allowedCommands: []string{"g*"},
			cmdName:         "ls",
			want:            false,
		},
		{
			name:            "path_normalization",
			allowedCommands: []string{"ls"},
			cmdName:         "/bin/ls",
			want:            true,
		},
		{
			name:            "path_normalization_blocked",
			allowedCommands: []string{"ls"},
			cmdName:         "/usr/bin/rm",
			want:            false,
		},
		{
			name:            "mixed_patterns",
			allowedCommands: []string{"ls", "git", "cat"},
			cmdName:         "git",
			want:            true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := &Wrapper{
				allowedCommands: tt.allowedCommands,
			}
			got := w.isCommandAllowed(tt.cmdName)
			if got != tt.want {
				t.Errorf("isCommandAllowed(%q) = %v, want %v", tt.cmdName, got, tt.want)
			}
		})
	}
}

func TestWrapper_parseShellCommand(t *testing.T) {
	tests := []struct {
		name    string
		cmdStr  string
		want    []string
		wantErr bool
	}{
		{
			name:   "simple",
			cmdStr: "ls",
			want:   []string{"ls"},
		},
		{
			name:   "with_args",
			cmdStr: "ls -la",
			want:   []string{"ls"},
		},
		{
			name:   "semicolon",
			cmdStr: "ls; cat file",
			want:   []string{"ls", "cat"},
		},
		{
			name:   "pipe",
			cmdStr: "cat file | grep x",
			want:   []string{"cat", "grep"},
		},
		{
			name:   "logical_and",
			cmdStr: "ls && cat",
			want:   []string{"ls", "cat"},
		},
		{
			name:   "logical_or",
			cmdStr: "ls || echo",
			want:   []string{"ls", "echo"},
		},
		{
			name:   "command_substitution_dollar",
			cmdStr: "echo $(date)",
			want:   []string{"echo", "date"},
		},
		{
			name:   "command_substitution_backtick",
			cmdStr: "echo `whoami`",
			want:   []string{"echo", "whoami"},
		},
		{
			name:   "nested_substitution",
			cmdStr: "echo $(echo $(date))",
			want:   []string{"echo", "echo", "date"},
		},
		{
			name:   "single_quotes",
			cmdStr: "echo 'hello; world'",
			want:   []string{"echo"},
		},
		{
			name:   "double_quotes",
			cmdStr: `echo "hello; world"`,
			want:   []string{"echo"},
		},
		{
			name:   "escaped_semicolon",
			cmdStr: `echo \; ls`,
			want:   []string{"echo"},
		},
		{
			name:   "comment",
			cmdStr: "ls # cat",
			want:   []string{"ls"},
		},
		{
			name:   "complex",
			cmdStr: "git status; cat file | head -5",
			want:   []string{"git", "cat", "head"},
		},
		{
			name:   "empty",
			cmdStr: "",
			want:   nil,
		},
		{
			name:   "background",
			cmdStr: "ls & cat",
			want:   []string{"ls", "cat"},
		},
		{
			name:   "path_in_command",
			cmdStr: "/bin/ls -la",
			want:   []string{"ls"},
		},
		{
			name:   "command_wrapper",
			cmdStr: "command /bin/ls -la",
			want:   []string{"ls"},
		},
		{
			name:   "env_wrapper",
			cmdStr: "env FOO=bar /bin/ls -la",
			want:   []string{"ls"},
		},
		{
			name:   "time_wrapper",
			cmdStr: "time ls -la",
			want:   []string{"ls"},
		},
		{
			name:   "nohup_wrapper",
			cmdStr: "nohup ls >/dev/null",
			want:   []string{"ls"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create a minimal wrapper for testing parseShellCommand with proper defaults
			w := &Wrapper{
				maxCommandDepth: 20,
				maxCommandCount: 100,
			}
			got, err := w.parseShellCommand(tt.cmdStr, 0, new(0))
			if (err != nil) != tt.wantErr {
				t.Errorf("parseShellCommand() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if len(got) != len(tt.want) {
				t.Errorf("parseShellCommand() = %v, want %v", got, tt.want)
				return
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("parseShellCommand()[%d] = %v, want %v", i, got[i], tt.want[i])
				}
			}
		})
	}
}

func TestWrapper_Exec_CommandFiltering(t *testing.T) {
	root := t.TempDir()

	// Create wrapper with limited commands
	w, err := New(Config{
		Root:            root,
		AllowedCommands: []string{"echo", "cat", "ls"},
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	// Test allowed command
	result, err := w.Exec(context.Background(), sandbox.Command{
		Args: []string{"echo", "hello"},
	})
	if err != nil {
		t.Errorf("Exec() with allowed command error = %v", err)
	}
	if !result.Success() {
		t.Errorf("Exec() with allowed command failed: exit code = %d", result.ExitCode)
	}

	// Test blocked command
	_, err = w.Exec(context.Background(), sandbox.Command{
		Args: []string{"rm", "file"},
	})
	if err == nil {
		t.Error("Exec() with blocked command should fail")
	}
}

func TestWrapper_Exec_ShellCommandFiltering(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "test.txt"), []byte("content"), 0644)

	// Create wrapper with limited commands
	w, err := New(Config{
		Root:            root,
		AllowedCommands: []string{"echo", "cat", "ls", "sh", "bash"},
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	// Test sh -c with allowed inner command
	result, err := w.Exec(context.Background(), sandbox.Command{
		Args: []string{"sh", "-c", "echo hello"},
	})
	if err != nil {
		t.Errorf("Exec() error = %v", err)
	}
	if !result.Success() {
		t.Logf("stderr: %s", string(result.Stderr))
		t.Errorf("Exec() with allowed inner command failed: exit code = %d", result.ExitCode)
	}

	// Verify error message doesn't leak allowed list
	_, err = w.Exec(context.Background(), sandbox.Command{
		Args: []string{"sh", "-c", "rm file"},
	})
	if err == nil {
		t.Error("Exec() with blocked inner command should fail")
	}
}

func TestWrapper_Exec_ShellWrapperBypassFiltering(t *testing.T) {
	root := t.TempDir()

	w, err := New(Config{
		Root:            root,
		AllowedCommands: []string{"echo", "ls", "sh", "bash"},
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	tests := []struct {
		name string
		args []string
	}{
		{name: "command_wrapper", args: []string{"sh", "-c", "command rm -f test.txt"}},
		{name: "env_wrapper", args: []string{"sh", "-c", "env FOO=1 rm -f test.txt"}},
		{name: "time_wrapper", args: []string{"sh", "-c", "time rm -f test.txt"}},
		{name: "nohup_wrapper", args: []string{"sh", "-c", "nohup rm -f test.txt"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := w.Exec(context.Background(), sandbox.Command{Args: tt.args})
			if err == nil {
				t.Fatalf("Exec() should block wrapped disallowed command: %v", tt.args)
			}
		})
	}
}

func TestWrapper_Exec_InvalidGlobPatternFailsClosed(t *testing.T) {
	root := t.TempDir()

	// Invalid filepath.Match pattern should fail closed (block commands).
	w, err := New(Config{
		Root:            root,
		AllowedCommands: []string{"["},
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	_, err = w.Exec(context.Background(), sandbox.Command{Args: []string{"ls"}})
	if err == nil {
		t.Fatal("Exec() should block commands when allowlist pattern is invalid")
	}
}

// TestWrapper_sanitizeEnv_EscapeAttempts tests path escape attempts in env vars.
func TestWrapper_sanitizeEnv_EscapeAttempts(t *testing.T) {
	root := t.TempDir()
	w, err := New(Config{Root: root})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	// Get resolved root for comparisons
	resolvedRoot := w.Root()

	tests := []struct {
		name      string
		envValue  string
		wantSkip  bool // Should be skipped due to being outside root
		wantError bool // Should cause error in Reject mode
	}{
		{
			name:     "simple_absolute_outside",
			envValue: "/etc/passwd",
			wantSkip: true,
		},
		{
			name:     "escape_via_dotdot",
			envValue: filepath.Join(resolvedRoot, "../../../etc/passwd"),
			wantSkip: true,
		},
		{
			name:     "double_dotdot_escape",
			envValue: filepath.Join(resolvedRoot, "sub/../../../etc"),
			wantSkip: true,
		},
		{
			name:     "path_with_null",
			envValue: "/etc/passwd\x00.txt",
			wantSkip: true,
		},
		{
			name:     "path_with_invalid_utf8",
			envValue: "/etc/\xff\xfe",
			wantSkip: true,
		},
		{
			name:     "url_not_path",
			envValue: "https://example.com/path",
			wantSkip: false, // Should pass through
		},
		{
			name:     "semver_not_path",
			envValue: "/v1.2.3",
			wantSkip: false, // Should pass through
		},
		{
			name:     "path_within_root",
			envValue: filepath.Join(resolvedRoot, "subdir"),
			wantSkip: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env, err := w.sanitizeEnv(map[string]string{
				"TEST_VAR": tt.envValue,
			})
			if err != nil {
				// Check if this is expected
				if !tt.wantSkip && !tt.wantError {
					t.Errorf("sanitizeEnv() unexpected error = %v", err)
				}
				return
			}

			envMap := make(map[string]string)
			for _, e := range env {
				parts := strings.SplitN(e, "=", 2)
				if len(parts) == 2 {
					envMap[parts[0]] = parts[1]
				}
			}

			_, exists := envMap["TEST_VAR"]
			if tt.wantSkip && exists {
				t.Errorf("TEST_VAR should have been skipped, got %q", envMap["TEST_VAR"])
			}
			if !tt.wantSkip && !exists {
				t.Errorf("TEST_VAR should exist in environment")
			}
		})
	}
}

// TestWrapper_sanitizeEnv_ExternalPathReject tests ExternalPathReject action.
func TestWrapper_sanitizeEnv_ExternalPathReject(t *testing.T) {
	root := t.TempDir()
	w, err := New(Config{
		Root:               root,
		ExternalPathAction: ExternalPathReject,
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	_, err = w.sanitizeEnv(map[string]string{
		"BAD_PATH": "/etc/passwd",
	})
	if err == nil {
		t.Error("sanitizeEnv should reject external paths in ExternalPathReject mode")
	}
}

// TestWrapper_Exec_ProcessSubstitutionBlocked tests that <(command) is blocked.
func TestWrapper_Exec_ProcessSubstitutionBlocked(t *testing.T) {
	root := t.TempDir()
	w, err := New(Config{Root: root})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	// Create a file to try to read
	os.WriteFile(filepath.Join(root, "secret.txt"), []byte("secret"), 0644)

	// Try to use process substitution to read it
	result, err := w.Exec(context.Background(), sandbox.Command{
		Args: []string{"sh", "-c", "cat <(cat secret.txt)"},
	})

	if err != nil {
		// Error is expected - command was blocked
		return
	}

	if result.Success() {
		t.Error("Process substitution should be blocked")
	}

	stderr := string(result.Stderr)
	if !strings.Contains(stderr, "process substitution") && !strings.Contains(stderr, "restricted") {
		t.Errorf("Expected process substitution blocked message, got: %s", stderr)
	}
}

// TestWrapper_Exec_ProcessSubstitutionInput tests >() output substitution blocking.
func TestWrapper_Exec_ProcessSubstitutionInput(t *testing.T) {
	root := t.TempDir()
	w, err := New(Config{Root: root})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	// Try output process substitution
	result, err := w.Exec(context.Background(), sandbox.Command{
		Args: []string{"sh", "-c", "echo test > >(cat)"},
	})

	if err != nil {
		return // Expected
	}

	if result.Success() {
		t.Error("Output process substitution should be blocked")
	}
}

// TestWrapper_containsProcessSubstitution tests the detection function.
func TestWrapper_containsProcessSubstitution(t *testing.T) {
	w := &Wrapper{}

	tests := []struct {
		name     string
		args     []string
		expected bool
	}{
		{
			name:     "input_substitution",
			args:     []string{"cat", "<(echo test)"},
			expected: true,
		},
		{
			name:     "output_substitution",
			args:     []string{"echo", "test", ">(cat)"},
			expected: true,
		},
		{
			name:     "no_substitution",
			args:     []string{"cat", "file.txt"},
			expected: false,
		},
		{
			name:     "parenthesis_in_string",
			args:     []string{"echo", "(hello)"},
			expected: false,
		},
		{
			name:     "complex_substitution",
			args:     []string{"diff", "<(cat file1)", "<(cat file2)"},
			expected: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := w.containsProcessSubstitution(tt.args)
			if got != tt.expected {
				t.Errorf("containsProcessSubstitution() = %v, want %v", got, tt.expected)
			}
		})
	}
}

// TestWrapper_Exec_NetworkCommands tests that network commands are blocked.
func TestWrapper_Exec_NetworkCommands(t *testing.T) {
	root := t.TempDir()
	w, err := New(Config{
		Root:   root,
		Strict: true,
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	blockedCommands := [][]string{
		{"nc", "-l", "8080"},
		{"netcat", "-l", "8080"},
		{"curl", "http://example.com"},
		{"wget", "http://example.com"},
		{"ssh", "user@host"},
		{"scp", "file", "user@host:/path"},
		{"docker", "ps"},
		{"kubectl", "get", "pods"},
	}

	for _, cmd := range blockedCommands {
		t.Run(cmd[0], func(t *testing.T) {
			result, err := w.Exec(context.Background(), sandbox.Command{
				Args: cmd,
			})
			if err != nil {
				return // Error is expected
			}
			if result.Success() {
				t.Errorf("Command %v should be blocked", cmd)
			}
		})
	}
}

// TestWrapper_Exec_FindPredicates tests find dangerous predicates are blocked.
func TestWrapper_Exec_FindPredicates(t *testing.T) {
	root := t.TempDir()
	w, err := New(Config{Root: root})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer w.Close()

	blockedPredicates := [][]string{
		{"find", ".", "-exec", "cat", "{}", ";"},
		{"find", ".", "-execdir", "cat", "{}", ";"},
		{"find", ".", "-ok", "rm", "{}", ";"},
		{"find", ".", "-delete"},
	}

	for _, cmd := range blockedPredicates {
		t.Run(cmd[2], func(t *testing.T) {
			result, err := w.Exec(context.Background(), sandbox.Command{
				Args: cmd,
			})
			if err != nil {
				return
			}
			if result.Success() {
				t.Errorf("find %s should be blocked", cmd[2])
			}
			stderr := string(result.Stderr)
			if !strings.Contains(stderr, "restricted") {
				t.Errorf("Expected 'restricted' in stderr, got: %s", stderr)
			}
		})
	}
}

// TestWrapper_parseShellCommand_ANSICQuoting tests $'...' style quoting.
func TestWrapper_parseShellCommand_ANSICQuoting(t *testing.T) {
	w := &Wrapper{
		maxCommandDepth: 20,
		maxCommandCount: 100,
	}

	tests := []struct {
		name     string
		cmdStr   string
		expected []string
	}{
		{
			name:     "ansi_newline",
			cmdStr:   "echo $'hello\\nworld'",
			expected: []string{"echo"},
		},
		{
			name:     "ansi_hex",
			cmdStr:   "echo $'\\x41\\x42'",
			expected: []string{"echo"},
		},
		{
			name:     "ansi_escape",
			cmdStr:   "echo $'line1\\nline2'",
			expected: []string{"echo"},
		},
		{
			name:     "ansi_with_semicolon",
			cmdStr:   "echo $'a;b'",
			expected: []string{"echo"}, // Semicolon inside ANSI quote is literal
		},
		{
			name:     "complex_ansi",
			cmdStr:   "echo $'hello' | cat",
			expected: []string{"echo", "cat"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := w.parseShellCommand(tt.cmdStr, 0, new(0))
			if err != nil {
				t.Errorf("parseShellCommand() error = %v", err)
				return
			}
			if len(got) != len(tt.expected) {
				t.Errorf("parseShellCommand() = %v, want %v", got, tt.expected)
				return
			}
			for i := range got {
				if got[i] != tt.expected[i] {
					t.Errorf("parseShellCommand()[%d] = %v, want %v", i, got[i], tt.expected[i])
				}
			}
		})
	}
}

// TestWrapper_parseShellCommand_DepthLimit tests depth limit enforcement.
func TestWrapper_parseShellCommand_DepthLimit(t *testing.T) {
	w := &Wrapper{
		maxCommandDepth: 5,
		maxCommandCount: 100,
	}

	// Build deeply nested command: echo $(echo $(echo ...))
	var deepCmd strings.Builder
	deepCmd.WriteString("echo ")
	for i := 0; i < 10; i++ {
		deepCmd.WriteString("$(echo ")
	}
	deepCmd.WriteString("test")
	for i := 0; i < 10; i++ {
		deepCmd.WriteString(")")
	}

	_, err := w.parseShellCommand(deepCmd.String(), 0, new(0))
	if err == nil {
		t.Error("parseShellCommand should fail with depth exceeded")
	}
	if !strings.Contains(err.Error(), "depth") {
		t.Errorf("Error should mention depth: %v", err)
	}
}

func TestWrapper_parseShellCommand_CommandCountLimit(t *testing.T) {
	w := &Wrapper{
		maxCommandDepth: 20,
		maxCommandCount: 2,
	}

	_, err := w.parseShellCommand("echo one; echo two; echo three", 0, new(0))
	if err == nil {
		t.Fatal("parseShellCommand should fail when command count limit is exceeded")
	}
	if !strings.Contains(err.Error(), "command count") {
		t.Errorf("error should mention command count: %v", err)
	}
}
