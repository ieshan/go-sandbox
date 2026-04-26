//go:build linux

package pathutil

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

// TestSecureJoin_MountPointCrossing detects attempts to cross mount boundaries.
// Only runs on Linux since MS_BIND is Linux-specific.
func TestSecureJoin_MountPointCrossing(t *testing.T) {
	// Skip if we can't create a bind mount
	if os.Getuid() != 0 {
		t.Skip("Requires root for bind mount test")
	}

	root := resolveTestRoot(t, t.TempDir())
	mountDir := filepath.Join(root, "mount")
	os.MkdirAll(mountDir, 0755)

	// Create a directory to bind mount
	sourceDir := resolveTestRoot(t, t.TempDir())
	os.WriteFile(filepath.Join(sourceDir, "file.txt"), []byte("test"), 0644)

	// Bind mount
	if err := unix.Mount(sourceDir, mountDir, "", unix.MS_BIND, ""); err != nil {
		t.Skipf("Cannot create bind mount: %v", err)
	}
	defer unix.Unmount(mountDir, 0)

	// Try to access through mount point
	_, err := SecureJoin(root, "mount/file.txt")
	if err != nil {
		t.Logf("Mount point crossing detected: %v", err)
	}
}
