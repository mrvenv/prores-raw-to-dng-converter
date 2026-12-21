package disk

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestIsFull(t *testing.T) {
	if !IsFull(&os.PathError{Op: "write", Path: "a.dng", Err: errFull}) {
		t.Error("a full disk was not recognised")
	}
	if IsFull(fs.ErrPermission) || IsFull(errors.New("other")) || IsFull(nil) {
		t.Error("another error taken for a full disk")
	}
}

func TestFree(t *testing.T) {
	dir := t.TempDir()
	for _, path := range []string{dir, filepath.Join(dir, "not", "made", "yet")} {
		free, err := Free(path)
		if err != nil || free <= 0 {
			t.Errorf("Free(%s) = %d, %v", path, free, err)
		}
	}
}
