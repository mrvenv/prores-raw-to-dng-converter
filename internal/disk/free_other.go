//go:build !windows

package disk

import "golang.org/x/sys/unix"

func freeAt(path string) (int64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, err
	}
	// The field types differ between systems, hence the conversions.
	return int64(st.Bavail) * int64(st.Bsize), nil
}
