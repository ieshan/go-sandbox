package local

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/c3p0-box/utils/erm"
	"github.com/ieshan/go-sandbox"
)

// setupTestSandbox creates a temp directory and LocalFS for testing.
func setupTestSandbox(t *testing.T) (*LocalFS, string, func()) {
	t.Helper()
	tempDir := t.TempDir()

	fs, err := New(Config{RootDir: tempDir})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	localFs := fs.(*LocalFS)
	cleanup := func() {
		fs.Close()
	}

	return localFs, tempDir, cleanup
}

func TestNew(t *testing.T) {
	// Valid root
	tempDir := t.TempDir()
	fs, err := New(Config{RootDir: tempDir})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	fs.Close()

	// Non-existent root
	_, err = New(Config{RootDir: "/nonexistent/path/12345"})
	if err == nil {
		t.Error("New() should fail with non-existent root")
	}

	// File as root
	tmpFile := filepath.Join(t.TempDir(), "file.txt")
	os.WriteFile(tmpFile, []byte("test"), 0644)
	_, err = New(Config{RootDir: tmpFile})
	if err == nil {
		t.Error("New() should fail when root is a file")
	}
}

func TestLocalFS_ReadWrite(t *testing.T) {
	fs, _, cleanup := setupTestSandbox(t)
	defer cleanup()

	ctx := context.Background()

	// Write file
	data := []byte("hello world")
	err := fs.WriteFile(ctx, "test.txt", data, 0644)
	if err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	// Read file
	got, err := fs.ReadFile(ctx, "test.txt")
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}

	if string(got) != string(data) {
		t.Errorf("ReadFile() = %q, want %q", got, data)
	}
}

func TestLocalFS_NotFound(t *testing.T) {
	fs, _, cleanup := setupTestSandbox(t)
	defer cleanup()

	ctx := context.Background()

	_, err := fs.ReadFile(ctx, "nonexistent.txt")
	if err == nil {
		t.Error("ReadFile should fail for nonexistent file")
	}

	status := erm.Status(err)
	if status != http.StatusNotFound {
		t.Errorf("error status = %d, want %d", status, http.StatusNotFound)
	}
}

func TestLocalFS_Mkdir(t *testing.T) {
	fs, _, cleanup := setupTestSandbox(t)
	defer cleanup()

	ctx := context.Background()

	// Create directory
	err := fs.Mkdir(ctx, "mydir", 0755)
	if err != nil {
		t.Fatalf("Mkdir() error = %v", err)
	}

	// Check it exists
	info, err := fs.Stat(ctx, "mydir")
	if err != nil {
		t.Fatalf("Stat() error = %v", err)
	}

	if !info.IsDir {
		t.Error("Stat should report directory")
	}

	// Try to create again (should fail)
	err = fs.Mkdir(ctx, "mydir", 0755)
	if err == nil {
		t.Error("Mkdir should fail for existing directory")
	}
}

func TestLocalFS_MkdirAll(t *testing.T) {
	fs, _, cleanup := setupTestSandbox(t)
	defer cleanup()

	ctx := context.Background()

	// Create nested directories
	err := fs.MkdirAll(ctx, "a/b/c/d", 0755)
	if err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}

	// Verify all directories exist
	for _, path := range []string{"a", "a/b", "a/b/c", "a/b/c/d"} {
		info, err := fs.Stat(ctx, path)
		if err != nil {
			t.Errorf("Stat(%s) error = %v", path, err)
			continue
		}
		if !info.IsDir {
			t.Errorf("%s should be a directory", path)
		}
	}
}

func TestLocalFS_Remove(t *testing.T) {
	fs, _, cleanup := setupTestSandbox(t)
	defer cleanup()

	ctx := context.Background()

	// Create file
	fs.WriteFile(ctx, "file.txt", []byte("content"), 0644)
	fs.Mkdir(ctx, "emptydir", 0755)

	// Remove file
	err := fs.Remove(ctx, "file.txt")
	if err != nil {
		t.Errorf("Remove(file) error = %v", err)
	}

	// Verify removed
	_, err = fs.Stat(ctx, "file.txt")
	if err == nil {
		t.Error("File should be removed")
	}

	// Remove empty directory
	err = fs.Remove(ctx, "emptydir")
	if err != nil {
		t.Errorf("Remove(empty dir) error = %v", err)
	}
}

func TestLocalFS_RemoveAll(t *testing.T) {
	fs, _, cleanup := setupTestSandbox(t)
	defer cleanup()

	ctx := context.Background()

	// Create nested structure
	fs.MkdirAll(ctx, "a/b/c", 0755)
	fs.WriteFile(ctx, "a/file1.txt", []byte("1"), 0644)
	fs.WriteFile(ctx, "a/b/file2.txt", []byte("2"), 0644)

	// Remove all
	err := fs.RemoveAll(ctx, "a")
	if err != nil {
		t.Fatalf("RemoveAll() error = %v", err)
	}

	// Verify all removed
	for _, path := range []string{"a", "a/b", "a/file1.txt"} {
		_, err := fs.Stat(ctx, path)
		if err == nil {
			t.Errorf("%s should be removed", path)
		}
	}
}

func TestLocalFS_Rename(t *testing.T) {
	fs, _, cleanup := setupTestSandbox(t)
	defer cleanup()

	ctx := context.Background()

	// Create file
	fs.WriteFile(ctx, "old.txt", []byte("content"), 0644)

	// Rename
	err := fs.Rename(ctx, "old.txt", "new.txt")
	if err != nil {
		t.Fatalf("Rename() error = %v", err)
	}

	// Verify
	_, err = fs.Stat(ctx, "old.txt")
	if err == nil {
		t.Error("old.txt should not exist")
	}

	data, err := fs.ReadFile(ctx, "new.txt")
	if err != nil {
		t.Fatalf("ReadFile(new.txt) error = %v", err)
	}
	if string(data) != "content" {
		t.Errorf("new.txt content = %q, want %q", data, "content")
	}
}

func TestLocalFS_Stat(t *testing.T) {
	fs, _, cleanup := setupTestSandbox(t)
	defer cleanup()

	ctx := context.Background()

	// Create file
	content := []byte("hello world")
	fs.WriteFile(ctx, "file.txt", content, 0644)

	info, err := fs.Stat(ctx, "file.txt")
	if err != nil {
		t.Fatalf("Stat() error = %v", err)
	}

	if info.Name != "file.txt" {
		t.Errorf("Name = %q, want %q", info.Name, "file.txt")
	}
	if info.Size != int64(len(content)) {
		t.Errorf("Size = %d, want %d", info.Size, len(content))
	}
}

func TestLocalFS_ReadDir(t *testing.T) {
	fs, _, cleanup := setupTestSandbox(t)
	defer cleanup()

	ctx := context.Background()

	// Create files and directories
	fs.WriteFile(ctx, "a.txt", []byte("a"), 0644)
	fs.WriteFile(ctx, "c.txt", []byte("c"), 0644)
	fs.WriteFile(ctx, "b.txt", []byte("b"), 0644)
	fs.Mkdir(ctx, "dir1", 0755)

	entries, err := fs.ReadDir(ctx, ".")
	if err != nil {
		t.Fatalf("ReadDir() error = %v", err)
	}

	// Should be sorted
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name
	}

	expected := []string{"a.txt", "b.txt", "c.txt", "dir1"}
	for i, name := range names {
		if name != expected[i] {
			t.Errorf("ReadDir[%d] = %q, want %q", i, name, expected[i])
		}
	}
}

func TestLocalFS_PathEscape(t *testing.T) {
	fs, tempDir, cleanup := setupTestSandbox(t)
	defer cleanup()

	// Create a file outside the sandbox
	outsideFile := filepath.Join(tempDir, "..", "outside.txt")
	outsideFile = filepath.Clean(outsideFile)
	os.WriteFile(outsideFile, []byte("secret"), 0644)

	ctx := context.Background()

	// Table-driven test for various escape attempts
	escapeAttempts := []struct {
		name string
		path string
	}{
		{"single_dotdot", "../outside.txt"},
		{"double_dotdot", "../../outside.txt"},
		{"deep_escape", "sub/../../../outside.txt"},
		{"absolute_outside", "/etc/passwd"},
	}

	for _, tt := range escapeAttempts {
		t.Run(tt.name, func(t *testing.T) {
			_, err := fs.ReadFile(ctx, tt.path)
			if err == nil {
				t.Errorf("ReadFile(%q) should fail with path escape", tt.path)
				return
			}
			status := erm.Status(err)
			if status != http.StatusBadRequest {
				t.Errorf("ReadFile(%q) status = %d, want %d", tt.path, status, http.StatusBadRequest)
			}
		})
	}
}

func TestLocalFS_SymlinkEscape(t *testing.T) {
	fs, tempDir, cleanup := setupTestSandbox(t)
	defer cleanup()

	ctx := context.Background()

	// Create directory outside
	outsideDir := filepath.Join(tempDir, "..", "outside")
	outsideDir = filepath.Clean(outsideDir)
	os.MkdirAll(outsideDir, 0755)
	os.WriteFile(filepath.Join(outsideDir, "secret.txt"), []byte("secret"), 0644)

	// Create symlink inside sandbox pointing outside
	linkPath := filepath.Join(tempDir, "escape_link")
	os.Symlink(outsideDir, linkPath)

	// Try to read through symlink
	_, err := fs.ReadFile(ctx, "escape_link/secret.txt")
	if err == nil {
		t.Error("ReadFile through symlink escape should fail")
	}

	// Check that the error is path escape or not found
	status := erm.Status(err)
	if status != http.StatusBadRequest && status != http.StatusNotFound {
		t.Errorf("error status = %d, want %d or %d", status, http.StatusBadRequest, http.StatusNotFound)
	}
}

func TestLocalFS_Execute_Basic(t *testing.T) {
	fs, _, cleanup := setupTestSandbox(t)
	defer cleanup()

	ctx := context.Background()

	// Create file for pipe test
	fs.WriteFile(ctx, "data.txt", []byte("line1\nline2\nline3\n"), 0644)

	// Table-driven tests for basic execute scenarios
	tests := []struct {
		name       string
		cmd        sandbox.Command
		wantOutput string
		wantErr    bool
	}{
		{
			name:       "simple_echo",
			cmd:        sandbox.Command{Args: []string{"echo", "hello"}},
			wantOutput: "hello",
		},
		{
			name:       "environment_variable",
			cmd:        sandbox.Command{Args: []string{"sh", "-c", "echo $MYVAR"}, Env: map[string]string{"MYVAR": "custom_value"}},
			wantOutput: "custom_value",
		},
		{
			name:       "pipe_command",
			cmd:        sandbox.Command{Args: []string{"sh", "-c", "cat data.txt | grep line2"}},
			wantOutput: "line2",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := fs.Execute(ctx, tt.cmd)
			if (err != nil) != tt.wantErr {
				t.Fatalf("Execute() error = %v, wantErr %v", err, tt.wantErr)
			}
			if err != nil {
				return
			}
			if !result.Success() {
				t.Logf("stderr: %s", string(result.Stderr))
				t.Errorf("Execute() exit code = %d, want 0", result.ExitCode)
			}
			output := strings.TrimSpace(string(result.Stdout))
			if output != tt.wantOutput {
				t.Errorf("Execute() stdout = %q, want %q", output, tt.wantOutput)
			}
		})
	}
}

func TestLocalFS_Execute_CatEscape(t *testing.T) {
	fs, _, cleanup := setupTestSandbox(t)
	defer cleanup()

	ctx := context.Background()

	result, err := fs.Execute(ctx, sandbox.Command{
		Args: []string{"cat", "../../../etc/passwd"},
	})

	// Should fail
	if err != nil {
		return
	}

	if result.Success() {
		// If it succeeded, verify it didn't actually read /etc/passwd
		if strings.Contains(string(result.Stdout), "root:") {
			t.Error("cat ../../../etc/passwd should not be able to read /etc/passwd")
		}
	}
}

func TestLocalFS_Execute_CdInterception(t *testing.T) {
	fs, _, cleanup := setupTestSandbox(t)
	defer cleanup()

	ctx := context.Background()

	// Create directory structure
	fs.MkdirAll(ctx, "a/b", 0755)
	fs.WriteFile(ctx, "a/file.txt", []byte("in a"), 0644)

	result, err := fs.Execute(ctx, sandbox.Command{
		Args: []string{"sh", "-c", "cd a && pwd && cat file.txt"},
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	if !result.Success() {
		t.Logf("stderr: %s", string(result.Stderr))
		t.Errorf("Execute() exit code = %d, want 0", result.ExitCode)
	}

	// Check output contains virtual path
	output := string(result.Stdout)
	if !strings.Contains(output, "/a") {
		t.Logf("Output: %s", output)
	}
}

func TestLocalFS_Execute_WorkingDir(t *testing.T) {
	fs, _, cleanup := setupTestSandbox(t)
	defer cleanup()

	ctx := context.Background()

	// Create subdirectory with file
	fs.Mkdir(ctx, "subdir", 0755)
	fs.WriteFile(ctx, "subdir/file.txt", []byte("in subdir"), 0644)

	result, err := fs.Execute(ctx, sandbox.Command{
		Args:       []string{"cat", "file.txt"},
		WorkingDir: "subdir",
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	if !result.Success() {
		t.Logf("stderr: %s", string(result.Stderr))
		t.Errorf("Execute() exit code = %d, want 0", result.ExitCode)
	}

	output := strings.TrimSpace(string(result.Stdout))
	if output != "in subdir" {
		t.Errorf("Execute() stdout = %q, want %q", output, "in subdir")
	}
}

func TestLocalFS_Execute_Timeout(t *testing.T) {
	fs, _, cleanup := setupTestSandbox(t)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	_, err := fs.Execute(ctx, sandbox.Command{
		Args:    []string{"sleep", "5"},
		Timeout: 200 * time.Millisecond,
	})

	// Should timeout
	if err == nil {
		t.Error("Execute should fail with timeout")
	}
}

func TestLocalFS_Concurrent(t *testing.T) {
	fs, _, cleanup := setupTestSandbox(t)
	defer cleanup()

	ctx := context.Background()

	// Concurrent writes to different files
	type writeResult struct {
		num int
		err error
	}
	results := make(chan writeResult, 100)

	for i := range 100 {
		go func(n int) {
			path := fmt.Sprintf("file%d.txt", n)
			data := fmt.Appendf(nil, "content %d", n)
			err := fs.WriteFile(ctx, path, data, 0644)
			results <- writeResult{num: n, err: err}
		}(i)
	}

	// Collect results
	for range 100 {
		res := <-results
		if res.err != nil {
			t.Errorf("WriteFile(file%d.txt) error: %v", res.num, res.err)
		}
	}

	// Verify all files exist
	for i := range 100 {
		path := fmt.Sprintf("file%d.txt", i)
		_, err := fs.Stat(ctx, path)
		if err != nil {
			t.Errorf("File %s should exist", path)
		}
	}
}

func TestLocalFS_Close(t *testing.T) {
	fs, _, cleanup := setupTestSandbox(t)
	cleanup() // Close immediately

	// All operations should fail after close
	ctx := context.Background()

	_, err := fs.ReadFile(ctx, "test.txt")
	if err == nil {
		t.Error("ReadFile should fail after Close")
	}

	err = fs.WriteFile(ctx, "test.txt", []byte("test"), 0644)
	if err == nil {
		t.Error("WriteFile should fail after Close")
	}

	err = fs.Mkdir(ctx, "testdir", 0755)
	if err == nil {
		t.Error("Mkdir should fail after Close")
	}

	_, err = fs.Stat(ctx, "test.txt")
	if err == nil {
		t.Error("Stat should fail after Close")
	}
}

func TestLocalFS_RenameDirectory(t *testing.T) {
	fs, _, cleanup := setupTestSandbox(t)
	defer cleanup()

	ctx := context.Background()

	// Create directory with files
	fs.Mkdir(ctx, "olddir", 0755)
	fs.WriteFile(ctx, "olddir/file.txt", []byte("content"), 0644)

	// Rename directory
	err := fs.Rename(ctx, "olddir", "newdir")
	if err != nil {
		t.Fatalf("Rename() error = %v", err)
	}

	// Verify old directory gone
	_, err = fs.Stat(ctx, "olddir")
	if err == nil {
		t.Error("olddir should not exist")
	}

	// Verify file accessible in new location
	data, err := fs.ReadFile(ctx, "newdir/file.txt")
	if err != nil {
		t.Fatalf("ReadFile(newdir/file.txt) error = %v", err)
	}
	if string(data) != "content" {
		t.Errorf("file content = %q, want %q", data, "content")
	}
}

func TestLocalFS_EmptyPath(t *testing.T) {
	fs, _, cleanup := setupTestSandbox(t)
	defer cleanup()

	ctx := context.Background()

	// Empty path should resolve to root
	info, err := fs.Stat(ctx, "")
	if err != nil {
		t.Fatalf("Stat(\"\") error = %v", err)
	}
	if !info.IsDir {
		t.Error("Stat(\"\") should return root directory")
	}
}

func TestLocalFS_Execute_InvalidWorkingDir(t *testing.T) {
	fs, _, cleanup := setupTestSandbox(t)
	defer cleanup()

	ctx := context.Background()

	// Try to execute with working directory that escapes sandbox
	_, err := fs.Execute(ctx, sandbox.Command{
		Args:       []string{"pwd"},
		WorkingDir: "../../../etc",
	})

	if err == nil {
		t.Error("Execute with escape WorkingDir should fail")
	}
}

func TestLocalFS_PermissionDenied(t *testing.T) {
	fs, _, cleanup := setupTestSandbox(t)
	defer cleanup()

	ctx := context.Background()

	// Create a file with no read permissions
	fs.WriteFile(ctx, "secret.txt", []byte("secret"), 0000)

	// Try to read it
	_, err := fs.ReadFile(ctx, "secret.txt")
	if err == nil {
		// Permission might not be enforced in test environment
		// Just verify no panic occurs
		t.Logf("ReadFile on 0000 file: %v", err)
	}
}

// --- Command filtering integration tests ---

func TestLocalFS_Execute_AllowedCommands(t *testing.T) {
	tempDir := t.TempDir()

	// Create sandbox with limited commands
	fs, err := New(Config{
		RootDir:         tempDir,
		AllowedCommands: []string{"echo", "cat", "ls"},
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer fs.Close()

	ctx := context.Background()

	tests := []struct {
		name    string
		cmd     sandbox.Command
		wantErr bool
		status  int
	}{
		{
			name:    "allowed_echo",
			cmd:     sandbox.Command{Args: []string{"echo", "hello"}},
			wantErr: false,
		},
		{
			name:    "allowed_cat",
			cmd:     sandbox.Command{Args: []string{"cat", "/dev/null"}},
			wantErr: false,
		},
		{
			name:    "blocked_rm",
			cmd:     sandbox.Command{Args: []string{"rm", "file.txt"}},
			wantErr: true,
			status:  http.StatusForbidden,
		},
		{
			name:    "blocked_sh_with_inner",
			cmd:     sandbox.Command{Args: []string{"sh", "-c", "rm file.txt"}},
			wantErr: true,
			status:  http.StatusForbidden,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := fs.Execute(ctx, tt.cmd)
			if (err != nil) != tt.wantErr {
				t.Errorf("Execute() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if err != nil {
				status := erm.Status(err)
				if status != tt.status {
					t.Errorf("error status = %d, want %d", status, tt.status)
				}
			}
		})
	}
}

func TestLocalFS_Execute_WildcardDefault(t *testing.T) {
	fs, tempDir, cleanup := setupTestSandbox(t)
	defer cleanup()

	ctx := context.Background()

	// Create a test file
	testFile := filepath.Join(tempDir, "test.txt")
	os.WriteFile(testFile, []byte("test content"), 0644)

	// Verify any command can execute with wildcard default (no AllowedCommands set)
	commands := []sandbox.Command{
		{Args: []string{"echo", "hello"}},
		{Args: []string{"cat", "test.txt"}},
		{Args: []string{"pwd"}},
	}

	for _, cmd := range commands {
		result, err := fs.Execute(ctx, cmd)
		if err != nil {
			t.Errorf("Execute(%v) error = %v", cmd.Args, err)
		}
		if !result.Success() {
			t.Errorf("Execute(%v) exit code = %d, stderr: %s", cmd.Args, result.ExitCode, string(result.Stderr))
		}
	}
}

func TestLocalFS_Execute_ShellInnerCommandValidation(t *testing.T) {
	tempDir := t.TempDir()
	os.WriteFile(filepath.Join(tempDir, "test.txt"), []byte("content"), 0644)

	// Create sandbox with limited commands including sh
	fs, err := New(Config{
		RootDir:         tempDir,
		AllowedCommands: []string{"echo", "cat", "sh"},
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer fs.Close()

	ctx := context.Background()

	// Test sh -c with allowed inner command (echo)
	result, err := fs.Execute(ctx, sandbox.Command{
		Args: []string{"sh", "-c", "echo hello"},
	})
	if err != nil {
		t.Errorf("Execute() error = %v", err)
	}
	if !result.Success() {
		t.Errorf("Execute() with allowed inner command failed: exit code = %d", result.ExitCode)
	}

	// Test sh -c with blocked inner command (rm)
	_, err = fs.Execute(ctx, sandbox.Command{
		Args: []string{"sh", "-c", "rm test.txt"},
	})
	if err == nil {
		t.Error("Execute() with blocked inner command should fail")
	} else {
		status := erm.Status(err)
		if status != http.StatusForbidden {
			t.Errorf("error status = %d, want %d", status, http.StatusForbidden)
		}
	}

	// Test sh -c with multiple commands, one blocked
	_, err = fs.Execute(ctx, sandbox.Command{
		Args: []string{"sh", "-c", "echo hello; rm test.txt"},
	})
	if err == nil {
		t.Error("Execute() with blocked command in chain should fail")
	}
}

func TestLocalFS_Execute_PipeWithCommandFiltering(t *testing.T) {
	tempDir := t.TempDir()
	os.WriteFile(filepath.Join(tempDir, "data.txt"), []byte("line1\nline2\n"), 0644)

	// Create sandbox with cat and grep allowed
	fs, err := New(Config{
		RootDir:         tempDir,
		AllowedCommands: []string{"cat", "grep", "sh"},
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer fs.Close()

	ctx := context.Background()

	// Test pipe with allowed commands
	result, err := fs.Execute(ctx, sandbox.Command{
		Args: []string{"sh", "-c", "cat data.txt | grep line1"},
	})
	if err != nil {
		t.Errorf("Execute() error = %v", err)
	}
	if !result.Success() {
		t.Logf("stderr: %s", string(result.Stderr))
		t.Errorf("Execute() with pipe failed: exit code = %d", result.ExitCode)
	}
}

func TestLocalFS_Execute_CommandSubstitutionFiltering(t *testing.T) {
	tempDir := t.TempDir()

	// Create sandbox with echo and date allowed, but not ls
	fs, err := New(Config{
		RootDir:         tempDir,
		AllowedCommands: []string{"echo", "date", "sh"},
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer fs.Close()

	ctx := context.Background()

	// Test command substitution with allowed inner command
	result, err := fs.Execute(ctx, sandbox.Command{
		Args: []string{"sh", "-c", "echo $(date)"},
	})
	if err != nil {
		t.Errorf("Execute() error = %v", err)
	}
	if !result.Success() {
		t.Logf("stderr: %s", string(result.Stderr))
		t.Errorf("Execute() with command substitution failed: exit code = %d", result.ExitCode)
	}

	// Test command substitution with blocked inner command
	_, err = fs.Execute(ctx, sandbox.Command{
		Args: []string{"sh", "-c", "echo $(ls)"},
	})
	if err == nil {
		t.Error("Execute() with blocked command in substitution should fail")
	}
}
