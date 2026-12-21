// Package cdng reads a CinemaDNG clip: a folder of numbered DNG frames, with
// a WAV file next to them if it has sound.
package cdng

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"rawconv/internal/color"
	"rawconv/internal/dng"
	"rawconv/internal/media"
	"rawconv/internal/prr"
)

const (
	frameExt = ".dng"
	audioExt = ".wav"
	// hiddenPrefix starts files that are not frames, such as the "._" ones
	// macOS keeps next to files on other systems' disks.
	hiddenPrefix = "."
)

// ProRes RAW frames made from DNG ones.
const (
	// packetScale quantises them as finely as the format can hold, for
	// transrate to coarsen: it goes by what the size allows.
	packetScale = 5
	// wideFrame is the width from which tiles are twice as wide, as in the
	// clips of the cameras: 5728 pixels of a Panasonic GH7 against 4112 of
	// a Sony on an Atomos recorder.
	wideFrame       = 5000
	tileAlign       = 3
	wideTileAlign   = 4
	frameHeaderName = "rawc" // the vendor in frame headers: this program
)

// Clip is a folder of frames.
type Clip struct {
	dir    string
	frames []string // file names, in order
	sizes  []int
	audio  string // file name, or ""
	// audioSize and modified are the size of the audio and the time of the
	// latest change to any of the files.
	audioSize int64
	modified  time.Time
	// first is the first frame of the folder, which describes the clip.
	first *dng.Frame
	// skipped and dropped are how many frames Part left out before and after
	// the ones in frames.
	skipped, dropped int
}

// IsClip reports whether path is a folder with frames directly in it.
func IsClip(path string) bool {
	files, err := os.ReadDir(path)
	return err == nil && slices.ContainsFunc(files, func(f os.DirEntry) bool { return hasExt(f, frameExt) })
}

func hasExt(f os.DirEntry, ext string) bool {
	return !f.IsDir() && strings.EqualFold(filepath.Ext(f.Name()), ext) && !strings.HasPrefix(f.Name(), hiddenPrefix)
}

// Open reads the first frame of the clip in dir and lists the others.
func Open(dir string) (*Clip, error) {
	c, err := List(dir)
	if err != nil {
		return nil, err
	}
	if c.first, err = c.Frame(0); err != nil {
		return nil, err
	}
	c.first.Data = nil // only its description is needed
	return c, nil
}

// List is Open without reading a frame, for the clip's size.
func List(dir string) (*Clip, error) {
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("open clip: %w", err)
	}
	c := &Clip{dir: dir}
	sizes := map[string]int{}
	for _, f := range files {
		isFrame, isAudio := hasExt(f, frameExt), hasExt(f, audioExt)
		if !isFrame && !(isAudio && c.audio == "") {
			continue
		}
		st, err := f.Info()
		if err != nil {
			return nil, fmt.Errorf("open clip: %w", err)
		}
		if st.ModTime().After(c.modified) {
			c.modified = st.ModTime()
		}
		if isAudio {
			c.audio, c.audioSize = f.Name(), st.Size()
			continue
		}
		c.frames = append(c.frames, f.Name())
		sizes[f.Name()] = int(st.Size())
	}
	if len(c.frames) == 0 {
		return nil, fmt.Errorf("%s: no DNG frames", dir)
	}
	slices.SortFunc(c.frames, func(a, b string) int {
		return cmp.Or(cmp.Compare(frameNumber(a), frameNumber(b)), cmp.Compare(a, b))
	})
	for _, name := range c.frames {
		c.sizes = append(c.sizes, sizes[name])
	}
	return c, nil
}

// Part is the clip with only the frames r, which lies inside it.
func (c *Clip) Part(r media.Range) *Clip {
	part, total := *c, len(c.frames)
	end := r.First + r.Frames(total)
	part.frames, part.sizes = c.frames[r.First:end], c.sizes[r.First:end]
	part.skipped, part.dropped = c.skipped+r.First, c.dropped+total-end
	part.audioSize = int64(float64(c.audioSize) * float64(len(part.frames)) / float64(max(total, 1)))
	return &part
}

// Header is the ProRes RAW header of the clip's frames.
func (c *Clip) Header() (prr.Header, error) {
	h, err := color.ToHeader(c.first)
	if err != nil {
		return h, err
	}
	frame, err := newFrame(h)
	if err != nil {
		return h, err
	}
	return frame.Header, nil
}

// lastNumber finds the last number in a file name without its extension.
var lastNumber = regexp.MustCompile(`(\d+)\D*$`)

// frameNumber is the number a frame's name ends with, so that frame 10
// follows frame 9 also without leading zeros; 0 if there is none.
func frameNumber(name string) int {
	m := lastNumber.FindStringSubmatch(strings.TrimSuffix(name, filepath.Ext(name)))
	if m == nil {
		return 0
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return 0 // too long for a frame number; the names decide
	}
	return n
}

// Sizes are the sizes of the frames' files.
func (c *Clip) Sizes() []int { return c.sizes }

// FramesSize is the size of all frames.
func (c *Clip) FramesSize() int64 {
	var sum int64
	for _, size := range c.sizes {
		sum += int64(size)
	}
	return sum
}

// Size is the size of the clip with its audio.
func (c *Clip) Size() int64 { return c.FramesSize() + c.audioSize }

// Modified is when a file of the clip last changed.
func (c *Clip) Modified() time.Time { return c.modified }

// Frame reads frame i.
func (c *Clip) Frame(i int) (*dng.Frame, error) {
	b, err := os.ReadFile(filepath.Join(c.dir, c.frames[i]))
	if err != nil {
		return nil, fmt.Errorf("read frame: %w", err)
	}
	f, err := dng.Read(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", c.frames[i], err)
	}
	return f, nil
}

// Packet is frame i as a finely quantised ProRes RAW frame. Several may be
// made at the same time.
func (c *Clip) Packet(ctx context.Context, i int) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, err := c.Frame(i)
	if err != nil {
		return nil, err
	}
	if c.first != nil && (f.Width != c.first.Width || f.Height != c.first.Height) {
		return nil, fmt.Errorf("%s: resolution changed mid-clip", c.frames[i])
	}
	pkt, err := encode(ctx, f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", c.frames[i], err)
	}
	return pkt, nil
}

// encode makes a ProRes RAW frame of f, its tiles in parallel.
func encode(ctx context.Context, f *dng.Frame) ([]byte, error) {
	h, err := color.ToHeader(f)
	if err != nil {
		return nil, err
	}
	frame, err := newFrame(h)
	if err != nil {
		return nil, err
	}
	tiles, errs := make([][]byte, len(frame.Tiles)), make([]error, runtime.NumCPU())
	var wg sync.WaitGroup
	for w := range errs {
		wg.Go(func() { // each worker owns every len(errs)-th tile
			for i := w; i < len(tiles) && errs[w] == nil; i += len(errs) {
				if errs[w] = ctx.Err(); errs[w] == nil {
					tiles[i], errs[w] = frame.EncodeTile(frame.Tiles[i], f.Data, packetScale)
				}
			}
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return frame.WithTiles(tiles)
}

// newFrame is an empty frame for h with tiles as cameras have them.
func newFrame(h prr.Header) (*prr.Frame, error) {
	h.Vendor = frameHeaderName
	align := tileAlign
	if h.Width >= wideFrame {
		align = wideTileAlign
	}
	return prr.NewFrame(h, align)
}
