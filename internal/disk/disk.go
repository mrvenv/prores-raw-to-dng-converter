// Package disk tells how much room a folder's disk has, and when it ran out.
package disk

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// IsFull reports whether err says that a disk has no room left.
func IsFull(err error) bool { return errors.Is(err, errFull) }

// Free is how many bytes the current user can still write under dir. The
// folder need not exist yet: its nearest existing parent is asked.
func Free(dir string) (int64, error) {
	path, err := filepath.Abs(dir)
	if err != nil {
		return 0, fmt.Errorf("free space of %s: %w", dir, err)
	}
	for {
		_, err := os.Stat(path)
		if err == nil {
			break
		}
		parent := filepath.Dir(path)
		if !errors.Is(err, fs.ErrNotExist) || parent == path {
			return 0, fmt.Errorf("free space of %s: %w", dir, err)
		}
		path = parent
	}
	free, err := freeAt(path)
	if err != nil {
		return 0, fmt.Errorf("free space of %s: %w", path, err)
	}
	return free, nil
}
