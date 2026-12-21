//go:build !windows

package disk

import "golang.org/x/sys/unix"

// errFull is the system's error for a full disk.
const errFull = unix.ENOSPC

func freeAt(path string) (int64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, err
	}
	// The field types differ between systems, hence the conversions.
	return int64(st.Bavail) * int64(st.Bsize), nil
}
