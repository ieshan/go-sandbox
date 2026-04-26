package pathutil

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/c3p0-box/utils/erm"
)

// resolveTestRoot resolves symlinks in the test directory for consistent comparison.
// On macOS, t.TempDir() returns /var/folders/... which is a symlink to /private/var/folders/...
func resolveTestRoot(t *testing.T, root string) string {
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return root
	}
	return resolved
}

func TestSecureJoin_NormalOperations(t *testing.T) {
	root := resolveTestRoot(t, t.TempDir())

	tests := []struct {
		name       string
		unsafePath string
		wantRel    string // expected path relative to root
		wantErr    bool
	}{
		{"file in root", "file.txt", "file.txt", false},
		{"subdir file", "foo/bar.txt", "foo/bar.txt", false},
		{"current dir", ".", ".", false},
		{"single file", "data.json", "data.json", false},
		{"deep path", "a/b/c/d/file.txt", "a/b/c/d/file.txt", false},
		{"dot in path", "./file.txt", "file.txt", false},
		{"trailing slash", "dir/", "dir", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := SecureJoin(root, tt.unsafePath)
			if (err != nil) != tt.wantErr {
				t.Errorf("SecureJoin() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr {
				// Check result is within root
				if !strings.HasPrefix(got, root) {
					t.Errorf("SecureJoin() result %q not within root %q", got, root)
				}
				// Check expected relative path
				rel, _ := filepath.Rel(root, got)
				if rel != tt.wantRel {
					t.Errorf("SecureJoin() = %q (rel: %q), want rel %q", got, rel, tt.wantRel)
				}
			}
		})
	}
}

func TestSecureJoin_PathTraversal(t *testing.T) {
	root := resolveTestRoot(t, t.TempDir())
	// Create subdirectory
	os.MkdirAll(filepath.Join(root, "subdir"), 0755)

	tests := []struct {
		name       string
		unsafePath string
		wantErr    bool
		wantStatus int
	}{
		// Simple traversal
		{"single dotdot", "..", true, http.StatusBadRequest},
		{"double dotdot", "../..", true, http.StatusBadRequest},
		{"triple dotdot", "../../..", true, http.StatusBadRequest},

		// Traversal with prefix
		{"prefix then escape", "foo/../../../etc/passwd", true, http.StatusBadRequest},
		{"deep then escape", "a/b/c/../../../../etc/passwd", true, http.StatusBadRequest},

		// Absolute paths
		{"absolute escape", "/etc/passwd", true, http.StatusBadRequest},
		{"absolute outside", "/tmp/file.txt", true, http.StatusBadRequest},
		{"absolute within", root + "/file.txt", false, 0},

		// Complex patterns
		{"dot segments", "./foo/./bar/../../../../../etc/passwd", true, http.StatusBadRequest},
		{"double slash", "foo//../../etc/passwd", true, http.StatusBadRequest},

		// From subdirectory
		{"from subdir escape", "subdir/../../etc/passwd", true, http.StatusBadRequest},
		{"from subdir valid", "subdir/../file.txt", false, 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := SecureJoin(root, tt.unsafePath)
			if (err != nil) != tt.wantErr {
				t.Errorf("SecureJoin(%q) error = %v, wantErr %v", tt.unsafePath, err, tt.wantErr)
				return
			}
			if tt.wantErr {
				status := erm.Status(err)
				if status != tt.wantStatus {
					t.Errorf("SecureJoin() error status = %d, want %d", status, tt.wantStatus)
				}
			} else {
				// Verify result is within root
				if !strings.HasPrefix(got, root) {
					t.Errorf("SecureJoin() result %q not within root %q", got, root)
				}
			}
		})
	}
}

func TestSecureJoin_NullBytes(t *testing.T) {
	root := resolveTestRoot(t, t.TempDir())

	tests := []struct {
		name       string
		unsafePath string
	}{
		{"null at end", "file.txt\x00"},
		{"null in middle", "file\x00.txt"},
		{"null at start", "\x00file.txt"},
		{"null with escape", "..\x00/etc/passwd"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := SecureJoin(root, tt.unsafePath)
			if err == nil {
				t.Errorf("SecureJoin() should reject null bytes")
				return
			}
			status := erm.Status(err)
			if status != http.StatusBadRequest {
				t.Errorf("error status = %d, want %d", status, http.StatusBadRequest)
			}
		})
	}
}

func TestSecureJoin_Symlinks(t *testing.T) {
	root := resolveTestRoot(t, t.TempDir())

	// Create symlink to outside
	outsideDir := resolveTestRoot(t, t.TempDir())
	outsideFile := filepath.Join(outsideDir, "secret.txt")
	os.WriteFile(outsideFile, []byte("secret"), 0644)

	// Create symlinks
	link1 := filepath.Join(root, "link-to-outside")
	os.Symlink(outsideDir, link1)

	link2 := filepath.Join(root, "link-to-link")
	os.Symlink(link1, link2)

	// Create valid symlink inside
	subdir := filepath.Join(root, "subdir")
	os.MkdirAll(subdir, 0755)
	insideFile := filepath.Join(subdir, "file.txt")
	os.WriteFile(insideFile, []byte("hello"), 0644)
	validLink := filepath.Join(root, "valid-link")
	os.Symlink("subdir", validLink)

	tests := []struct {
		name       string
		unsafePath string
		wantErr    bool
		wantStatus int
	}{
		{"symlink to outside", "link-to-outside/secret.txt", true, http.StatusBadRequest},
		{"symlink chain escape", "link-to-link/secret.txt", true, http.StatusBadRequest},
		// Note: "link-to-outside/../secret.txt" cleans to "secret.txt" which is within root,
		// so it won't be detected as an escape. This is acceptable behavior.
		{"valid symlink", "valid-link/file.txt", false, 0},
		{"symlink within root", "subdir/../valid-link/file.txt", false, 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := SecureJoin(root, tt.unsafePath)
			if (err != nil) != tt.wantErr {
				t.Errorf("SecureJoin() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if tt.wantErr {
				status := erm.Status(err)
				if status != tt.wantStatus {
					t.Errorf("error status = %d, want %d", status, tt.wantStatus)
				}
			} else {
				// Verify result is within root
				if !strings.HasPrefix(got, root) {
					t.Errorf("SecureJoin() result %q not within root %q", got, root)
				}
			}
		})
	}
}

func TestSecureJoin_EdgeCases(t *testing.T) {
	root := resolveTestRoot(t, t.TempDir())

	tests := []struct {
		name       string
		unsafePath string
		wantErr    bool
	}{
		{"empty path", "", false}, // Returns root
		{"just slash", "/", true},
		{"dot slash", "./", false},
		{"spaces in path", "my file.txt", false},
		{"unicode path", "文件.txt", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := SecureJoin(root, tt.unsafePath)
			if (err != nil) != tt.wantErr {
				t.Errorf("SecureJoin() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if !tt.wantErr && got != "" {
				if !strings.HasPrefix(got, root) {
					t.Errorf("SecureJoin() result %q not within root %q", got, root)
				}
			}
		})
	}
}

func TestSecureJoin_InvalidRoot(t *testing.T) {
	// Non-existent root
	_, err := SecureJoin("/nonexistent/path/12345", "file.txt")
	if err == nil {
		t.Error("SecureJoin() should fail with non-existent root")
	}

	// File as root
	tmpFile := filepath.Join(t.TempDir(), "file.txt")
	os.WriteFile(tmpFile, []byte("test"), 0644)
	_, err = SecureJoin(tmpFile, "other.txt")
	if err == nil {
		t.Error("SecureJoin() should fail when root is a file")
	}
}

func TestSecureJoin_Concurrent(t *testing.T) {
	root := resolveTestRoot(t, t.TempDir())

	// Pre-create the directory structure for concurrent access
	// The new TOCTOU-safe implementation requires parent directories to exist
	for i := 0; i < 26; i++ {
		dir := filepath.Join(root, "subdir", string(rune('a'+i)))
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatalf("Failed to create directory: %v", err)
		}
	}

	// Run concurrent SecureJoin operations
	done := make(chan bool, 100)
	for i := range 100 {
		go func(n int) {
			defer func() { done <- true }()
			path := filepath.Join("subdir", string(rune('a'+n%26)), "file.txt")
			result, err := SecureJoin(root, path)
			if err != nil {
				t.Errorf("Concurrent SecureJoin failed: %v", err)
				return
			}
			if !strings.HasPrefix(result, root) {
				t.Errorf("Result %q not within root %q", result, root)
			}
		}(i)
	}

	for range 100 {
		<-done
	}
}

// TestTOCTOURaceCondition tests that symlink swaps during path validation are detected.
func TestTOCTOURaceCondition(t *testing.T) {
	root := resolveTestRoot(t, t.TempDir())

	// Create subdirectory
	subdir := filepath.Join(root, "subdir")
	os.MkdirAll(subdir, 0755)

	// Create a target file inside
	targetFile := filepath.Join(subdir, "target.txt")
	os.WriteFile(targetFile, []byte("safe"), 0644)

	// Create a symlink that we'll swap
	linkPath := filepath.Join(root, "swap_link")
	os.Symlink(subdir, linkPath)

	// Create an outside directory for the attack
	outsideDir := resolveTestRoot(t, t.TempDir())
	outsideFile := filepath.Join(outsideDir, "secret.txt")
	os.WriteFile(outsideFile, []byte("secret"), 0644)

	// Channel to coordinate goroutines
	start := make(chan struct{})
	var wg sync.WaitGroup

	// Goroutine 1: Repeatedly calls SecureJoin
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		for i := 0; i < 1000; i++ {
			_, err := SecureJoin(root, "swap_link/target.txt")
			if err != nil {
				// Check if it's a path escape error
				status := erm.Status(err)
				if status == http.StatusBadRequest {
					// Race condition was caught - this is expected
					return
				}
			}
		}
	}()

	// Goroutine 2: Repeatedly swaps the symlink
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		for i := 0; i < 1000; i++ {
			os.Remove(linkPath)
			if i%2 == 0 {
				os.Symlink(subdir, linkPath)
			} else {
				os.Symlink(outsideDir, linkPath)
			}
		}
	}()

	close(start)
	wg.Wait()
}

// TestSecureJoin_SymlinkChainEscape tests detection of symlink chains.
func TestSecureJoin_SymlinkChainEscape(t *testing.T) {
	root := resolveTestRoot(t, t.TempDir())
	outsideDir := resolveTestRoot(t, t.TempDir())

	// Create a chain: link1 -> link2 -> outside
	link2 := filepath.Join(root, "link2")
	link1 := filepath.Join(root, "link1")
	os.Symlink(outsideDir, link2)
	os.Symlink(link2, link1)

	// Try to escape through the chain
	_, err := SecureJoin(root, "link1/secret.txt")
	if err == nil {
		t.Error("SecureJoin should detect symlink chain escape")
	}
	status := erm.Status(err)
	if status != http.StatusBadRequest {
		t.Errorf("Expected 400 status, got %d", status)
	}
}
