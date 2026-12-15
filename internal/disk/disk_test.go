package disk

import (
	"path/filepath"
	"testing"
)

func TestFree(t *testing.T) {
	dir := t.TempDir()
	for _, path := range []string{dir, filepath.Join(dir, "not", "made", "yet")} {
		free, err := Free(path)
		if err != nil || free <= 0 {
			t.Errorf("Free(%s) = %d, %v", path, free, err)
		}
	}
}
