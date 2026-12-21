package convert

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"rawconv/internal/media"
	"rawconv/internal/version"
)

// conversion says what a finished conversion was made from and how. It goes
// into metadata.json last, so its presence means every file was written.
type conversion struct {
	Version        string    `json:"rawconv_version"`
	SourceSize     int64     `json:"source_size"`
	SourceModified time.Time `json:"source_modified"`
	// Format and Target are empty for CinemaDNG, which has the four settings
	// after them instead.
	Format         string  `json:"format,omitempty"`
	Target         string  `json:"target,omitempty"`
	Compression    string  `json:"compression"`
	ExposureOffset float64 `json:"exposure_offset"`
	Audio          bool    `json:"audio"`
	// FirstFrame and MaxFrames are the part converted; 0 is all of it.
	FirstFrame int    `json:"first_frame,omitempty"`
	MaxFrames  int    `json:"max_frames"`
	Crop       string `json:"crop,omitempty"`
	// Texture and Noise are strengths in percent.
	Texture int `json:"texture,omitempty"`
	Noise   int `json:"noise,omitempty"`
	Frames  int `json:"frames"`
	// OutputSize is the size of the ProRes RAW file, 0 for CinemaDNG.
	OutputSize int64 `json:"output_size,omitempty"`
}

// newConversion describes converting input, probed as p, with opt; Frames
// and OutputSize are left for when they are known.
func newConversion(input string, p media.Probe, opt Options) (conversion, error) {
	size, modified, err := SourceState(input)
	if err != nil {
		return conversion{}, err
	}
	c := conversion{Version: version.Version, SourceSize: size, SourceModified: modified.UTC(),
		FirstFrame: opt.Range.First, MaxFrames: opt.Range.Count, Crop: opt.Crop.String(),
		Texture: opt.Texture, Noise: opt.noiseFor(input)}
	if opt.Format == FormatProResRAW {
		c.Format, c.Target = opt.Format.String(), opt.Target.String()
		return c, nil
	}
	c.Compression = opt.Compression.String()
	c.ExposureOffset = exposureOffset(cameraInfoFromProbe(p), opt.ExposureOffset)
	c.Audio = opt.Audio && p.HasAudio
	return c, nil
}

// sameAs reports whether c and other would write the same files.
func (c conversion) sameAs(other conversion) bool {
	sameTime := c.SourceModified.Equal(other.SourceModified)
	c.SourceModified, c.Frames, c.OutputSize = other.SourceModified, other.Frames, other.OutputSize
	return sameTime && c == other
}

// FinishedFrames is how many frames an earlier conversion of input, probed
// as p, has left in opt.OutDir, if it used the same source, settings and
// rawconv version and all its files are still there; otherwise 0.
func FinishedFrames(input string, p media.Probe, opt Options) int {
	r, ok := opt.Range.Of(p.Frames)
	if !ok {
		return 0
	}
	opt.Range = r
	base := opt.outputName(input)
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
	if !hasOutput(dir, input, base, *old.Conversion) {
		return 0
	}
	return old.Conversion.Frames
}

// hasOutput reports whether dir holds every file c wrote.
func hasOutput(dir, input, base string, c conversion) bool {
	if c.Format == FormatProResRAW.String() {
		st, err := os.Stat(filepath.Join(dir, base+movieExt(input)))
		return err == nil && st.Size() == c.OutputSize
	}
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

// output is what a finished conversion wrote.
type output struct {
	frames int
	size   int64 // of the ProRes RAW file, 0 for CinemaDNG
}

// recordFinished marks the conversion of input as finished.
func recordFinished(outDir, input string, p media.Probe, opt Options, wrote output) error {
	done, err := newConversion(input, p, opt)
	if errors.Is(err, fs.ErrNotExist) {
		return nil // the source is gone, so there is nothing to compare with next time
	}
	if err != nil {
		return err
	}
	done.Frames, done.OutputSize = wrote.frames, wrote.size
	return writeMetadata(outDir, input, p, &done)
}
