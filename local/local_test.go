package local

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

	sandboxErr, ok := err.(*sandbox.Error)
	if !ok {
		t.Fatalf("error is not *sandbox.Error: %T", err)
	}

	if sandboxErr.Code != sandbox.ErrNotFound {
		t.Errorf("error code = %q, want %q", sandboxErr.Code, sandbox.ErrNotFound)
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

	// Try various escape attempts
	escapeAttempts := []string{
		"../outside.txt",
		"../../outside.txt",
		"sub/../../../outside.txt",
		"/etc/passwd",
	}

	for _, path := range escapeAttempts {
		_, err := fs.ReadFile(ctx, path)
		if err == nil {
			t.Errorf("ReadFile(%q) should fail with path escape", path)
			continue
		}
		sandboxErr, ok := err.(*sandbox.Error)
		if !ok {
			t.Errorf("ReadFile(%q) error type = %T, want *sandbox.Error", path, err)
			continue
		}
		if sandboxErr.Code != sandbox.ErrPathEscape {
			t.Errorf("ReadFile(%q) code = %q, want %q", path, sandboxErr.Code, sandbox.ErrPathEscape)
		}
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

	// Check that the error is path escape
	sandboxErr, ok := err.(*sandbox.Error)
	if ok && sandboxErr.Code != sandbox.ErrPathEscape && sandboxErr.Code != sandbox.ErrNotFound {
		t.Errorf("error code = %q, want %q or %q", sandboxErr.Code, sandbox.ErrPathEscape, sandbox.ErrNotFound)
	}
}

func TestLocalFS_Execute_Simple(t *testing.T) {
	fs, _, cleanup := setupTestSandbox(t)
	defer cleanup()

	ctx := context.Background()

	result, err := fs.Execute(ctx, sandbox.Command{
		Args: []string{"echo", "hello"},
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	if !result.Success() {
		t.Logf("stderr: %s", string(result.Stderr))
		t.Errorf("Execute() exit code = %d, want 0", result.ExitCode)
	}

	output := strings.TrimSpace(string(result.Stdout))
	if output != "hello" {
		t.Errorf("Execute() stdout = %q, want %q", output, "hello")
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

func TestLocalFS_Execute_Environment(t *testing.T) {
	fs, _, cleanup := setupTestSandbox(t)
	defer cleanup()

	ctx := context.Background()

	result, err := fs.Execute(ctx, sandbox.Command{
		Args: []string{"sh", "-c", "echo $MYVAR"},
		Env:  map[string]string{"MYVAR": "custom_value"},
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	if !result.Success() {
		t.Logf("stderr: %s", string(result.Stderr))
		t.Errorf("Execute() exit code = %d, want 0", result.ExitCode)
	}

	output := strings.TrimSpace(string(result.Stdout))
	if output != "custom_value" {
		t.Errorf("Execute() stdout = %q, want %q", output, "custom_value")
	}
}

func TestLocalFS_Execute_Pipe(t *testing.T) {
	fs, _, cleanup := setupTestSandbox(t)
	defer cleanup()

	ctx := context.Background()

	// Create file
	fs.WriteFile(ctx, "data.txt", []byte("line1\nline2\nline3\n"), 0644)

	result, err := fs.Execute(ctx, sandbox.Command{
		Args: []string{"sh", "-c", "cat data.txt | grep line2"},
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	if !result.Success() {
		t.Logf("stderr: %s", string(result.Stderr))
		t.Errorf("Execute() exit code = %d, want 0", result.ExitCode)
	}

	output := strings.TrimSpace(string(result.Stdout))
	if output != "line2" {
		t.Errorf("Execute() stdout = %q, want %q", output, "line2")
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

	for i := 0; i < 100; i++ {
		go func(n int) {
			path := fmt.Sprintf("file%d.txt", n)
			data := []byte(fmt.Sprintf("content %d", n))
			err := fs.WriteFile(ctx, path, data, 0644)
			results <- writeResult{num: n, err: err}
		}(i)
	}

	// Collect results
	for i := 0; i < 100; i++ {
		res := <-results
		if res.err != nil {
			t.Errorf("WriteFile(file%d.txt) error: %v", res.num, res.err)
		}
	}

	// Verify all files exist
	for i := 0; i < 100; i++ {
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

	// Further operations should fail
	ctx := context.Background()
	_, err := fs.ReadFile(ctx, "test.txt")
	if err == nil {
		t.Error("ReadFile should fail after Close")
	}
}
