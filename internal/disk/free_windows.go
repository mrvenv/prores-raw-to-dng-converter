package disk

import "golang.org/x/sys/windows"

// errFull is the system's error for a full disk.
const errFull = windows.ERROR_DISK_FULL

func freeAt(path string) (int64, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var free uint64
	if err := windows.GetDiskFreeSpaceEx(p, &free, nil, nil); err != nil {
		return 0, err
	}
	return int64(free), nil
}
