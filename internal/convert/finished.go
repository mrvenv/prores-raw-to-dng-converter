package convert

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"rawconv/internal/ffmpeg"
	"rawconv/internal/version"
)

// conversion says what a finished conversion was made from and how. It goes
// into metadata.json last, so its presence means every file was written.
type conversion struct {
	Version        string    `json:"rawconv_version"`
	SourceSize     int64     `json:"source_size"`
	SourceModified time.Time `json:"source_modified"`
	Compression    string    `json:"compression"`
	ExposureOffset float64   `json:"exposure_offset"`
	Audio          bool      `json:"audio"`
	MaxFrames      int       `json:"max_frames"`
	Frames         int       `json:"frames"`
}

// newConversion describes converting input, probed as p, with opt; Frames
// is left for when it is known.
func newConversion(input string, p ffmpeg.Probe, opt Options) (conversion, error) {
	st, err := os.Stat(input)
	if err != nil {
		return conversion{}, fmt.Errorf("source: %w", err)
	}
	return conversion{
		Version: version.Version, SourceSize: st.Size(), SourceModified: st.ModTime().UTC(),
		Compression:    opt.Compression.String(),
		ExposureOffset: exposureOffset(cameraInfoFromProbe(p), opt.ExposureOffset),
		Audio:          opt.Audio && p.HasAudio, MaxFrames: opt.MaxFrames,
	}, nil
}

// sameAs reports whether c and other would write the same files.
func (c conversion) sameAs(other conversion) bool {
	sameTime := c.SourceModified.Equal(other.SourceModified)
	c.SourceModified, c.Frames = other.SourceModified, other.Frames
	return sameTime && c == other
}

// FinishedFrames is how many frames an earlier conversion of input, probed
// as p, has left in opt.OutDir, if it used the same source, settings and
// rawconv version and all its files are still there; otherwise 0.
func FinishedFrames(input string, p ffmpeg.Probe, opt Options) int {
	base := OutputName(input, opt.Compression)
	dir := filepath.Join(opt.OutDir, base)
	b, err := os.ReadFile(filepath.Join(dir, metadataFileName))
	if err != nil {
		return 0 // not converted yet, or unreadable: convert it
	}
	var old sidecar
	if err := json.Unmarshal(b, &old); err != nil || old.Conversion == nil {
		return 0 // damaged, unfinished or written by an older version
	}
	want, err := newConversion(input, p, opt)
	if err != nil || !old.Conversion.sameAs(want) {
		return 0
	}
	if !hasOutput(dir, base, *old.Conversion) {
		return 0
	}
	return old.Conversion.Frames
}

// hasOutput reports whether dir holds every file c wrote.
func hasOutput(dir, base string, c conversion) bool {
	files, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	present := make(map[string]bool, len(files))
	for _, f := range files {
		present[f.Name()] = true
	}
	for i := range c.Frames {
		if !present[fmt.Sprintf(frameNameFormat, base, i)] {
			return false
		}
	}
	return !c.Audio || present[base+wavExt]
}

// recordFinished marks the conversion of input as finished with frames.
func recordFinished(outDir, input string, p ffmpeg.Probe, opt Options, frames int) error {
	done, err := newConversion(input, p, opt)
	if errors.Is(err, fs.ErrNotExist) {
		return nil // the source is gone, so there is nothing to compare with next time
	}
	if err != nil {
		return err
	}
	done.Frames = frames
	return writeMetadata(outDir, input, p, &done)
}
