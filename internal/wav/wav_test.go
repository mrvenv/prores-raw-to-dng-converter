package wav

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

const header = "RIFF\x00\x00\x00\x00WAVE"

func open(t *testing.T, content string) (*File, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "a.wav")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return Open(path)
}

func TestOpen(t *testing.T) {
	// 24-bit stereo at 48 kHz, after an odd-sized chunk to skip.
	f, err := open(t, header+"LIST\x03\x00\x00\x00abc\x00"+
		"fmt \x10\x00\x00\x00\x01\x00\x02\x00\x80\xbb\x00\x00\x00\x65\x04\x00\x06\x00\x18\x00"+
		"data\x06\x00\x00\x00123456rest")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if f.Channels != 2 || f.SampleRate != 48000 || f.BitsPerSample != 24 || f.FrameSize() != 6 {
		t.Errorf("format %+v", f)
	}
	if samples, err := io.ReadAll(f); err != nil || string(samples) != "123456" {
		t.Errorf("samples %q, %v", samples, err)
	}
}

func TestOpenRefuses(t *testing.T) {
	for name, content := range map[string]string{
		"empty":      "",
		"not WAV":    "RIFF\x00\x00\x00\x00AVI ",
		"no samples": header,
		"no format":  header + "data\x02\x00\x00\x0012",
		"float":      header + "fmt \x10\x00\x00\x00\x03\x00\x02\x00\x80\xbb\x00\x00\x00\x65\x04\x00\x08\x00\x20\x00data\x00\x00\x00\x00",
		"cut short":  header + "fmt \x10\x00\x00\x00\x01\x00",
	} {
		if _, err := open(t, content); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
