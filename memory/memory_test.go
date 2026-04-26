package memory

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/c3p0-box/utils/erm"
	"github.com/ieshan/go-sandbox"
)

func TestNew(t *testing.T) {
	// Default root
	fs, err := New(Config{})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer fs.Close()

	// Custom root
	fs2, err := New(Config{Root: "/myroot"})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer fs2.Close()
}

func TestMemoryFS_ReadWrite(t *testing.T) {
	fs, err := New(Config{})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer fs.Close()

	ctx := context.Background()

	// Write file
	data := []byte("hello world")
	err = fs.WriteFile(ctx, "/test.txt", data, 0644)
	if err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	// Read file
	got, err := fs.ReadFile(ctx, "/test.txt")
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}

	if string(got) != string(data) {
		t.Errorf("ReadFile() = %q, want %q", got, data)
	}

	// Verify content is a copy
	got[0] = 'X'
	got2, _ := fs.ReadFile(ctx, "/test.txt")
	if got2[0] != 'h' {
		t.Error("ReadFile should return a copy of the data")
	}
}

func TestMemoryFS_NotFound(t *testing.T) {
	fs, err := New(Config{})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer fs.Close()

	ctx := context.Background()

	_, err = fs.ReadFile(ctx, "/nonexistent.txt")
	if err == nil {
		t.Error("ReadFile should fail for nonexistent file")
	}

	status := erm.Status(err)
	if status != http.StatusNotFound {
		t.Errorf("error status = %d, want %d", status, http.StatusNotFound)
	}
}

func TestMemoryFS_IsDir(t *testing.T) {
	fs, err := New(Config{})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer fs.Close()

	ctx := context.Background()

	// Create directory
	err = fs.Mkdir(ctx, "/mydir", 0755)
	if err != nil {
		t.Fatalf("Mkdir() error = %v", err)
	}

	// Try to read directory as file
	_, err = fs.ReadFile(ctx, "/mydir")
	if err == nil {
		t.Error("ReadFile should fail for directory")
	}

	status := erm.Status(err)
	if status != http.StatusBadRequest {
		t.Errorf("error status = %d, want %d", status, http.StatusBadRequest)
	}
}

func TestMemoryFS_Mkdir(t *testing.T) {
	fs, err := New(Config{})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer fs.Close()

	ctx := context.Background()

	// Create directory
	err = fs.Mkdir(ctx, "/mydir", 0755)
	if err != nil {
		t.Fatalf("Mkdir() error = %v", err)
	}

	// Check it exists
	info, err := fs.Stat(ctx, "/mydir")
	if err != nil {
		t.Fatalf("Stat() error = %v", err)
	}

	if !info.IsDir {
		t.Error("Stat should report directory")
	}

	// Try to create again (should fail)
	err = fs.Mkdir(ctx, "/mydir", 0755)
	if err == nil {
		t.Error("Mkdir should fail for existing directory")
	}

	// Create nested without parent (should fail)
	err = fs.Mkdir(ctx, "/nonexistent/subdir", 0755)
	if err == nil {
		t.Error("Mkdir should fail when parent doesn't exist")
	}
}

func TestMemoryFS_MkdirAll(t *testing.T) {
	fs, err := New(Config{})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer fs.Close()

	ctx := context.Background()

	// Create nested directories
	err = fs.MkdirAll(ctx, "/a/b/c/d", 0755)
	if err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}

	// Verify all directories exist
	for _, path := range []string{"/a", "/a/b", "/a/b/c", "/a/b/c/d"} {
		info, err := fs.Stat(ctx, path)
		if err != nil {
			t.Errorf("Stat(%s) error = %v", path, err)
			continue
		}
		if !info.IsDir {
			t.Errorf("%s should be a directory", path)
		}
	}

	// Idempotent - should not fail if already exists
	err = fs.MkdirAll(ctx, "/a/b/c", 0755)
	if err != nil {
		t.Errorf("MkdirAll should be idempotent: %v", err)
	}
}

func TestMemoryFS_Remove(t *testing.T) {
	fs, err := New(Config{})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer fs.Close()

	ctx := context.Background()

	// Create file and directory
	fs.WriteFile(ctx, "/file.txt", []byte("content"), 0644)
	fs.Mkdir(ctx, "/emptydir", 0755)
	fs.Mkdir(ctx, "/fulldir", 0755)
	fs.WriteFile(ctx, "/fulldir/inner.txt", []byte("inner"), 0644)

	// Remove file
	err = fs.Remove(ctx, "/file.txt")
	if err != nil {
		t.Errorf("Remove(file) error = %v", err)
	}

	// Verify removed
	_, err = fs.Stat(ctx, "/file.txt")
	if err == nil {
		t.Error("File should be removed")
	}

	// Remove empty directory
	err = fs.Remove(ctx, "/emptydir")
	if err != nil {
		t.Errorf("Remove(empty dir) error = %v", err)
	}

	// Try to remove non-empty directory
	err = fs.Remove(ctx, "/fulldir")
	if err == nil {
		t.Error("Remove should fail for non-empty directory")
	}

	// Cannot remove root
	err = fs.Remove(ctx, "/")
	if err == nil {
		t.Error("Remove should fail for root")
	}
}

func TestMemoryFS_RemoveAll(t *testing.T) {
	fs, err := New(Config{})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer fs.Close()

	ctx := context.Background()

	// Create nested structure
	fs.MkdirAll(ctx, "/a/b/c", 0755)
	fs.WriteFile(ctx, "/a/file1.txt", []byte("1"), 0644)
	fs.WriteFile(ctx, "/a/b/file2.txt", []byte("2"), 0644)
	fs.WriteFile(ctx, "/a/b/c/file3.txt", []byte("3"), 0644)

	// Remove all
	err = fs.RemoveAll(ctx, "/a")
	if err != nil {
		t.Fatalf("RemoveAll() error = %v", err)
	}

	// Verify all removed
	for _, path := range []string{"/a", "/a/b", "/a/file1.txt"} {
		_, err := fs.Stat(ctx, path)
		if err == nil {
			t.Errorf("%s should be removed", path)
		}
	}

	// Remove non-existent (should not error)
	err = fs.RemoveAll(ctx, "/nonexistent")
	if err != nil {
		t.Errorf("RemoveAll(nonexistent) error = %v", err)
	}
}

func TestMemoryFS_Rename(t *testing.T) {
	fs, err := New(Config{})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer fs.Close()

	ctx := context.Background()

	// Create file
	fs.WriteFile(ctx, "/old.txt", []byte("content"), 0644)

	// Rename
	err = fs.Rename(ctx, "/old.txt", "/new.txt")
	if err != nil {
		t.Fatalf("Rename() error = %v", err)
	}

	// Verify old gone, new exists
	_, err = fs.Stat(ctx, "/old.txt")
	if err == nil {
		t.Error("old.txt should not exist")
	}

	data, err := fs.ReadFile(ctx, "/new.txt")
	if err != nil {
		t.Fatalf("ReadFile(new.txt) error = %v", err)
	}
	if string(data) != "content" {
		t.Errorf("new.txt content = %q, want %q", data, "content")
	}

	// Cannot rename root
	err = fs.Rename(ctx, "/", "/root2")
	if err == nil {
		t.Error("Rename should fail for root")
	}
}

func TestMemoryFS_Stat(t *testing.T) {
	fs, err := New(Config{})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer fs.Close()

	ctx := context.Background()

	// Create file
	content := []byte("hello world")
	fs.WriteFile(ctx, "/file.txt", content, 0644)

	info, err := fs.Stat(ctx, "/file.txt")
	if err != nil {
		t.Fatalf("Stat() error = %v", err)
	}

	if info.Name != "file.txt" {
		t.Errorf("Name = %q, want %q", info.Name, "file.txt")
	}
	if info.Size != int64(len(content)) {
		t.Errorf("Size = %d, want %d", info.Size, len(content))
	}
	if info.IsDir {
		t.Error("IsDir should be false for file")
	}
}

func TestMemoryFS_ReadDir(t *testing.T) {
	fs, err := New(Config{})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer fs.Close()

	ctx := context.Background()

	// Create files and directories
	fs.WriteFile(ctx, "/a.txt", []byte("a"), 0644)
	fs.WriteFile(ctx, "/c.txt", []byte("c"), 0644)
	fs.WriteFile(ctx, "/b.txt", []byte("b"), 0644)
	fs.Mkdir(ctx, "/dir1", 0755)

	entries, err := fs.ReadDir(ctx, "/")
	if err != nil {
		t.Fatalf("ReadDir() error = %v", err)
	}

	// Should be sorted
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name
	}

	expected := []string{"a.txt", "b.txt", "c.txt", "dir1"}
	if !slices.Equal(names, expected) {
		t.Errorf("ReadDir names = %v, want %v", names, expected)
	}

	// Try to read file as directory
	_, err = fs.ReadDir(ctx, "/a.txt")
	if err == nil {
		t.Error("ReadDir should fail for file")
	}
}

func TestMemoryFS_Execute(t *testing.T) {
	fs, err := New(Config{})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer fs.Close()

	ctx := context.Background()

	_, err = fs.Execute(ctx, sandbox.Command{Args: []string{"echo", "hello"}})
	if err == nil {
		t.Error("Execute should fail for memory sandbox")
	}

	status := erm.Status(err)
	if status != http.StatusInternalServerError {
		t.Errorf("error status = %d, want %d", status, http.StatusInternalServerError)
	}
}

func TestMemoryFS_Closed(t *testing.T) {
	fs, err := New(Config{})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	ctx := context.Background()

	// Close the sandbox
	fs.Close()

	// All operations should fail
	_, err = fs.ReadFile(ctx, "/test.txt")
	if err == nil {
		t.Error("ReadFile should fail after Close")
	}

	err = fs.WriteFile(ctx, "/test.txt", []byte("test"), 0644)
	if err == nil {
		t.Error("WriteFile should fail after Close")
	}
}

func TestMemoryFS_PathEscape(t *testing.T) {
	fs, err := New(Config{Root: "/myroot"})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer fs.Close()

	ctx := context.Background()

	// Try to escape root
	tests := []string{
		"../etc/passwd",
		"../../etc/passwd",
		"/etc/passwd",
	}

	for _, path := range tests {
		err := fs.WriteFile(ctx, path, []byte("test"), 0644)
		if err == nil {
			t.Errorf("WriteFile(%q) should fail with path escape", path)
			continue
		}
		status := erm.Status(err)
		if status != http.StatusBadRequest {
			t.Errorf("WriteFile(%q) error status = %d, want %d", path, status, http.StatusBadRequest)
		}
	}
}

func TestMemoryFS_Concurrent(t *testing.T) {
	fs, err := New(Config{})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer fs.Close()

	ctx := context.Background()

	// Concurrent writes to different files
	type writeResult struct {
		num int
		err error
	}
	results := make(chan writeResult, 100)

	for i := range 100 {
		go func(n int) {
			path := fmt.Sprintf("/file%d.txt", n)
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
		path := fmt.Sprintf("/file%d.txt", i)
		_, err := fs.Stat(ctx, path)
		if err != nil {
			t.Errorf("File %s should exist", path)
		}
	}
}

func TestMemoryFS_RenameDirectory(t *testing.T) {
	fs, err := New(Config{})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer fs.Close()

	ctx := context.Background()

	// Create directory with nested content
	fs.MkdirAll(ctx, "/olddir/subdir", 0755)
	fs.WriteFile(ctx, "/olddir/file.txt", []byte("content"), 0644)
	fs.WriteFile(ctx, "/olddir/subdir/nested.txt", []byte("nested"), 0644)

	// Rename directory
	err = fs.Rename(ctx, "/olddir", "/newdir")
	if err != nil {
		t.Fatalf("Rename() error = %v", err)
	}

	// Verify old directory gone
	_, err = fs.Stat(ctx, "/olddir")
	if err == nil {
		t.Error("olddir should not exist")
	}

	// Verify files accessible in new location
	data, err := fs.ReadFile(ctx, "/newdir/file.txt")
	if err != nil {
		t.Fatalf("ReadFile(/newdir/file.txt) error = %v", err)
	}
	if string(data) != "content" {
		t.Errorf("file content = %q, want %q", data, "content")
	}

	// Verify nested file accessible
	data, err = fs.ReadFile(ctx, "/newdir/subdir/nested.txt")
	if err != nil {
		t.Fatalf("ReadFile(/newdir/subdir/nested.txt) error = %v", err)
	}
	if string(data) != "nested" {
		t.Errorf("nested content = %q, want %q", data, "nested")
	}
}

func TestMemoryFS_WriteToDirectory(t *testing.T) {
	fs, err := New(Config{})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer fs.Close()

	ctx := context.Background()

	// Create directory
	fs.Mkdir(ctx, "/mydir", 0755)

	// Try to write to directory path
	err = fs.WriteFile(ctx, "/mydir", []byte("test"), 0644)
	if err == nil {
		t.Error("WriteFile to directory should fail")
	}
}

func TestMemoryFS_RenameNonExistent(t *testing.T) {
	fs, err := New(Config{})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer fs.Close()

	ctx := context.Background()

	// Try to rename non-existent file
	err = fs.Rename(ctx, "/nonexistent", "/dest")
	if err == nil {
		t.Error("Rename of non-existent file should fail")
	}
}

func TestMemoryFS_RenameToNonExistentParent(t *testing.T) {
	fs, err := New(Config{})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer fs.Close()

	ctx := context.Background()

	fs.WriteFile(ctx, "/file.txt", []byte("content"), 0644)

	// Try to rename to path with non-existent parent
	err = fs.Rename(ctx, "/file.txt", "/nonexistent/file.txt")
	if err == nil {
		t.Error("Rename to non-existent parent should fail")
	}
}

func TestMemoryFS_EmptyPath(t *testing.T) {
	fs, err := New(Config{})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer fs.Close()

	ctx := context.Background()

	// Empty path should fail (different from local which resolves to root)
	_, err = fs.Stat(ctx, "")
	if err == nil {
		t.Error("Stat(\"\") should fail in memory sandbox")
	}
}

func TestMemoryFS_ReadDirNotDirectory(t *testing.T) {
	fs, err := New(Config{})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	defer fs.Close()

	ctx := context.Background()

	// Create file and try to read it as directory
	fs.WriteFile(ctx, "/file.txt", []byte("content"), 0644)

	_, err = fs.ReadDir(ctx, "/file.txt")
	if err == nil {
		t.Error("ReadDir on file should fail")
	}

	status := erm.Status(err)
	if status != http.StatusBadRequest {
		t.Errorf("error status = %d, want %d", status, http.StatusBadRequest)
	}
}
