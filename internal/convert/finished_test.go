package convert

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"rawconv/internal/dng"
	"rawconv/internal/ffmpeg"
)

// convertOneFrame converts a one-frame clip at input into out.
func convertOneFrame(t *testing.T, input string, opt Options) Result {
	t.Helper()
	const side = 16
	src := newFakeSource(ffmpeg.ProResRAWCodec)
	src.probe.HasAudio = false
	data, _ := bayerFrame(0.1, 0.2, 0.16, nil)
	src.packets.Reader = bytes.NewReader(prrfPacket(side, side, testRange))
	src.frames.Reader = bytes.NewReader(data[:side*side*bytesPerSensel])
	res, err := Convert(context.Background(), src, input, opt)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestConvertSkipsFinishedClip(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "clip.mov")
	if err := os.WriteFile(input, []byte("clip"), 0o600); err != nil {
		t.Fatal(err)
	}
	opt := Options{OutDir: filepath.Join(dir, "out"), Compression: dng.Uncompressed}
	first := convertOneFrame(t, input, opt)
	if first.Skipped || first.Frames != 1 {
		t.Fatalf("first run: %+v", first)
	}
	if again := convertOneFrame(t, input, opt); !again.Skipped || again.Frames != 1 || again.OutDir != first.OutDir {
		t.Errorf("second run was not skipped: %+v", again)
	}

	forced, brighter := opt, opt
	forced.Force = true
	brighter.ExposureOffset = 1
	if convertOneFrame(t, input, forced).Skipped {
		t.Error("Force was ignored")
	}
	if convertOneFrame(t, input, brighter).Skipped {
		t.Error("skipped although the exposure changed")
	}
	if convertOneFrame(t, input, opt).Skipped {
		t.Error("skipped although the folder holds another exposure")
	}

	if err := os.Remove(filepath.Join(first.OutDir, "clip_none_000000.dng")); err != nil {
		t.Fatal(err)
	}
	if convertOneFrame(t, input, opt).Skipped {
		t.Error("skipped although a frame is missing")
	}
	if err := os.WriteFile(input, []byte("another clip"), 0o600); err != nil {
		t.Fatal(err)
	}
	if convertOneFrame(t, input, opt).Skipped {
		t.Error("skipped although the source changed")
	}
}
