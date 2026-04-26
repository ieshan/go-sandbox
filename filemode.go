package sandbox

import (
	"time"
)

// FileMode represents file permissions and mode bits, similar to os.FileMode.
// It provides methods for checking file types and permissions.
//
// FileMode uses a subset of the standard Unix mode bits and is compatible
// with permission constants from the os package.
//
// Example:
//
//	info, _ := fs.Stat(ctx, "script.sh")
//	if info.Mode.Perm()&0111 != 0 {
//	    fmt.Println("File is executable")
//	}
//
//	if info.Mode.IsDir() {
//	    fmt.Println("It's a directory")
//	}
type FileMode uint32

const (
	// ModeDir is the directory mode bit.
	ModeDir FileMode = 1 << (32 - 1 - iota)
	// ModeAppend is the append-only mode bit.
	ModeAppend
	// ModeExclusive is the exclusive mode bit.
	ModeExclusive
	// ModeTemporary is the temporary file mode bit.
	ModeTemporary
	// ModeSymlink is the symbolic link mode bit.
	ModeSymlink
	// ModeDevice is the device file mode bit.
	ModeDevice
	// ModeNamedPipe is the named pipe (FIFO) mode bit.
	ModeNamedPipe
	// ModeSocket is the Unix domain socket mode bit.
	ModeSocket
	// ModeSetuid is the setuid mode bit.
	ModeSetuid
	// ModeSetgid is the setgid mode bit.
	ModeSetgid
	// ModeCharDevice is the character device mode bit.
	ModeCharDevice
	// ModeSticky is the sticky bit.
	ModeSticky

	// ModeRead is the read permission bit for owner.
	ModeRead FileMode = 0400
	// ModeWrite is the write permission bit for owner.
	ModeWrite FileMode = 0200
	// ModeExec is the execute permission bit for owner.
	ModeExec FileMode = 0100

	// ModeGroupRead is the read permission bit for group.
	ModeGroupRead FileMode = 0040
	// ModeGroupWrite is the write permission bit for group.
	ModeGroupWrite FileMode = 0020
	// ModeGroupExec is the execute permission bit for group.
	ModeGroupExec FileMode = 0010

	// ModeOtherRead is the read permission bit for others.
	ModeOtherRead FileMode = 0004
	// ModeOtherWrite is the write permission bit for others.
	ModeOtherWrite FileMode = 0002
	// ModeOtherExec is the execute permission bit for others.
	ModeOtherExec FileMode = 0001

	// ModePerm is a mask for permission bits.
	ModePerm FileMode = 0777

	// ModeType is a mask for the type bits.
	ModeType FileMode = ModeDir | ModeSymlink | ModeNamedPipe | ModeSocket | ModeDevice | ModeCharDevice
)

// String returns the string representation of the file mode.
func (m FileMode) String() string {
	const str = "dalTLDpSugtrwxrwxrwx"
	var buf [32]byte
	w := 0
	for i, c := range str {
		if m&(1<<(uint(31-i))) != 0 {
			buf[w] = byte(c)
			w++
		}
	}
	if w == 0 {
		buf[w] = '-'
		w++
	}
	return string(buf[:w])
}

// IsDir reports whether m describes a directory.
func (m FileMode) IsDir() bool {
	return m&ModeDir != 0
}

// IsRegular reports whether m describes a regular file.
func (m FileMode) IsRegular() bool {
	return m&ModeType == 0
}

// Perm returns the Unix permission bits in m.
func (m FileMode) Perm() FileMode {
	return m & ModePerm
}

// FileInfo describes a file or directory and is returned by [FS.Stat] and [FS.ReadDir].
// It provides metadata about the file including name, size, permissions,
// modification time, and whether it is a directory.
//
// FileInfo is similar to os.FileInfo but uses sandbox.FileMode for permissions.
//
// Example:
//
//	info, err := fs.Stat(ctx, "document.pdf")
//	if err != nil {
//	    log.Fatal(err)
//	}
//	fmt.Printf("Name: %s\n", info.Name)
//	fmt.Printf("Size: %d bytes\n", info.Size)
//	fmt.Printf("Permissions: %o\n", info.Mode.Perm())
//	fmt.Printf("Modified: %v\n", info.ModTime)
type FileInfo struct {
	// Name is the base name of the file (not the full path).
	// For example, "document.pdf" not "/home/user/document.pdf".
	Name string

	// Size is the size of the file in bytes.
	// For directories, Size is implementation-dependent (typically 0 or
	// the size of directory metadata).
	Size int64

	// Mode is the file mode and permission bits.
	// Use Mode.IsDir() to check if it's a directory.
	// Use Mode.Perm() to get the Unix permission bits.
	Mode FileMode

	// ModTime is the modification time of the file.
	ModTime time.Time

	// IsDir reports whether the entry is a directory.
	// This is equivalent to Mode.IsDir() but provided for convenience.
	IsDir bool
}
