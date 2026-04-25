package pathutil

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ieshan/go-sandbox"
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
		errCode    sandbox.ErrorCode
	}{
		// Simple traversal
		{"single dotdot", "..", true, sandbox.ErrPathEscape},
		{"double dotdot", "../..", true, sandbox.ErrPathEscape},
		{"triple dotdot", "../../..", true, sandbox.ErrPathEscape},

		// Traversal with prefix
		{"prefix then escape", "foo/../../../etc/passwd", true, sandbox.ErrPathEscape},
		{"deep then escape", "a/b/c/../../../../etc/passwd", true, sandbox.ErrPathEscape},

		// Absolute paths
		{"absolute escape", "/etc/passwd", true, sandbox.ErrPathEscape},
		{"absolute outside", "/tmp/file.txt", true, sandbox.ErrPathEscape},
		{"absolute within", root + "/file.txt", false, ""},

		// Complex patterns
		{"dot segments", "./foo/./bar/../../../../../etc/passwd", true, sandbox.ErrPathEscape},
		{"double slash", "foo//../../etc/passwd", true, sandbox.ErrPathEscape},

		// From subdirectory
		{"from subdir escape", "subdir/../../etc/passwd", true, sandbox.ErrPathEscape},
		{"from subdir valid", "subdir/../file.txt", false, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := SecureJoin(root, tt.unsafePath)
			if (err != nil) != tt.wantErr {
				t.Errorf("SecureJoin(%q) error = %v, wantErr %v", tt.unsafePath, err, tt.wantErr)
				return
			}
			if tt.wantErr {
				sandboxErr, ok := err.(*sandbox.Error)
				if !ok {
					t.Errorf("SecureJoin() error is not *sandbox.Error: %T", err)
					return
				}
				if sandboxErr.Code != tt.errCode {
					t.Errorf("SecureJoin() error code = %q, want %q", sandboxErr.Code, tt.errCode)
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
			sandboxErr, ok := err.(*sandbox.Error)
			if !ok {
				t.Errorf("error is not *sandbox.Error: %T", err)
				return
			}
			if sandboxErr.Code != sandbox.ErrInvalidPath {
				t.Errorf("error code = %q, want %q", sandboxErr.Code, sandbox.ErrInvalidPath)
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
		errCode    sandbox.ErrorCode
	}{
		{"symlink to outside", "link-to-outside/secret.txt", true, sandbox.ErrPathEscape},
		{"symlink chain escape", "link-to-link/secret.txt", true, sandbox.ErrPathEscape},
		// Note: "link-to-outside/../secret.txt" cleans to "secret.txt" which is within root,
		// so it won't be detected as an escape. This is acceptable behavior.
		{"valid symlink", "valid-link/file.txt", false, ""},
		{"symlink within root", "subdir/../valid-link/file.txt", false, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := SecureJoin(root, tt.unsafePath)
			if (err != nil) != tt.wantErr {
				t.Errorf("SecureJoin() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if tt.wantErr {
				sandboxErr, ok := err.(*sandbox.Error)
				if !ok {
					t.Errorf("error is not *sandbox.Error: %T", err)
					return
				}
				if sandboxErr.Code != tt.errCode {
					t.Errorf("error code = %q, want %q", sandboxErr.Code, tt.errCode)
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

	// Run concurrent SecureJoin operations
	done := make(chan bool, 100)
	for i := 0; i < 100; i++ {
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

	for i := 0; i < 100; i++ {
		<-done
	}
}

func TestRelPath(t *testing.T) {
	root := t.TempDir()
	testFile := filepath.Join(root, "subdir", "file.txt")
	os.MkdirAll(filepath.Dir(testFile), 0755)
	os.WriteFile(testFile, []byte("test"), 0644)

	// Valid relative path
	rel, err := RelPath(root, testFile)
	if err != nil {
		t.Errorf("RelPath() error = %v", err)
	}
	if rel != "subdir/file.txt" {
		t.Errorf("RelPath() = %q, want %q", rel, "subdir/file.txt")
	}

	// Root itself
	rel, err = RelPath(root, root)
	if err != nil {
		t.Errorf("RelPath() error = %v", err)
	}
	if rel != "." {
		t.Errorf("RelPath() = %q, want %q", rel, ".")
	}

	// Path outside root
	outside := filepath.Join(t.TempDir(), "outside.txt")
	_, err = RelPath(root, outside)
	if err == nil {
		t.Error("RelPath() should fail for path outside root")
	}
}

func TestSafeBaseName(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"normal.txt", "normal.txt"},
		{"path/to/file.txt", "path_to_file.txt"},
		{"..hidden", "hidden"},
		{".hidden", "hidden"},
		{"file\x00.txt", "file.txt"},
		{"a/b\\c.txt", "a_b_c.txt"},
		{"", ""},
	}

	for _, tt := range tests {
		got := SafeBaseName(tt.input)
		if got != tt.expected {
			t.Errorf("SafeBaseName(%q) = %q, want %q", tt.input, got, tt.expected)
		}
	}
}
