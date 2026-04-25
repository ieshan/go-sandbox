package sandbox

import "time"

// FileMode represents file permissions and mode bits.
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

// ModeType is a mask for the type bits.
const ModeType = ModeDir | ModeSymlink | ModeNamedPipe | ModeSocket | ModeDevice | ModeCharDevice

// FileInfo describes a file and is returned by Stat.
type FileInfo struct {
	Name    string
	Size    int64
	Mode    FileMode
	ModTime time.Time
	IsDir   bool
}

// FileInfoSlice is a slice of FileInfo for sorting.
type FileInfoSlice []FileInfo

func (p FileInfoSlice) Len() int           { return len(p) }
func (p FileInfoSlice) Less(i, j int) bool { return p[i].Name < p[j].Name }
func (p FileInfoSlice) Swap(i, j int)      { p[i], p[j] = p[j], p[i] }
