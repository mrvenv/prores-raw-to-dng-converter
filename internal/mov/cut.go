package mov

import (
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
)

// Cut says what a Cutter keeps of a movie.
type Cut struct {
	// First is the first frame kept, in the order they play, and Frames how
	// many are.
	First, Frames int
	// Width and Height are the new size of the picture; 0 keeps the old one.
	Width, Height int
	// Tag is the codec tag to give the video, "" to keep it.
	Tag string
}

// Atoms that only a Cutter looks into.
const (
	typeMovieHeader = "mvhd"
	typeTrackHeader = "tkhd"
	typeMediaHeader = "mdhd"
	typeTimes       = "stts"
	typeEdits       = "edts"
	typeEditList    = "elst"
	typeAperture    = "tapt"
)

// Fields of the headers, after version and flags. Version 1 has 64-bit times.
const (
	headerTimeScale   = 12
	headerTimeScale64 = 20
	trackDuration     = 20
	trackDuration64   = 28
	version64         = 1
	timesEntrySize    = 8
	// trackSizeFromEnd is where a track header holds its size, counted from
	// the end.
	trackSizeFromEnd = 8
)

// Fields of sample descriptions, counted from the start of the description
// (QuickTime File Format, "Video", "Sound" and "Timecode Sample Description").
const (
	videoSizeOffset    = 32
	soundVersionOffset = 16
	soundChannels      = 24
	soundBits          = 26
	soundPacketV1      = 36 // samples per packet
	soundFrameBytesV1  = 44
	soundPacketV2      = 64 // bytes per packet, then samples per packet
	timecodeFlags      = 20
	timecodeFrameTime  = 28
	timecodePerSecond  = 32
	timecodeMinSize    = 33
)

// Kinds of tracks a Cutter treats specially.
const (
	timecodeEntry = "tmcd"
	soundHandler  = "soun"
)

// Cutter writes a part of a movie as a new one: some of its frames, with the
// sound, timecode and other tracks that go with them, and the movie's
// metadata. The movie atom comes last.
type Cutter struct {
	m   *Movie
	out Output
	cut Cut

	video  *cutTrack
	others []*cutTrack
	// waiting are the pieces of the other tracks that are not written yet.
	waiting []piece
	frames  []Sample
	sizes   []int

	written int64
	// mediaStart is where the media data atom lies.
	mediaStart int64
}

// NewCutter starts the part cut of m in out.
func (m *Movie) NewCutter(out Output, cut Cut) (*Cutter, error) {
	frames := m.InOrder()
	if cut.First < 0 || cut.Frames <= 0 || cut.First+cut.Frames > len(frames) {
		return nil, fmt.Errorf("mov: frames %d to %d of %d", cut.First, cut.First+cut.Frames, len(frames))
	}
	c := &Cutter{m: m, out: out, cut: cut, frames: frames[cut.First : cut.First+cut.Frames]}
	if err := c.planTracks(); err != nil {
		return nil, err
	}
	return c, c.start()
}

// InOrder are the frames in the order they play.
func (m *Movie) InOrder() []Sample {
	frames := slices.Clone(m.Samples)
	slices.SortFunc(frames, func(a, b Sample) int { return cmp.Compare(a.index, b.index) })
	return frames
}

// planTracks works out what stays of every track.
func (c *Cutter) planTracks() error {
	var err error
	if c.video, err = readCutTrack(c.m.video); err != nil {
		return err
	}
	c.video.from, c.video.to = int64(c.cut.First), int64(c.cut.First+c.cut.Frames)
	start, end := c.video.timeOf(c.video.from), c.video.timeOf(c.video.to)
	c.video.keptFrom, c.video.keptTo = start, end
	for _, source := range c.m.tracks() {
		if source == c.m.video || !selfContained(source) {
			continue
		}
		t, err := readCutTrack(source)
		if err != nil {
			return err
		}
		t.keep(c.video.toScale(start, t.timeScale), c.video.toScale(end, t.timeScale))
		if t.from >= t.to {
			continue // the track has nothing in this part
		}
		c.others = append(c.others, t)
		c.waiting = append(c.waiting, t.pieces()...)
	}
	slices.SortStableFunc(c.waiting, func(a, b piece) int { return cmp.Compare(a.seconds, b.seconds) })
	return nil
}

// start copies the file type and whatever else is not media, and opens the
// media data.
func (c *Cutter) start() error {
	for _, t := range c.m.top {
		switch t.kind {
		case typeMovie, typeMediaData, "free", "skip", "wide":
			continue
		}
		if err := c.copyRange(t.start, t.size); err != nil {
			return err
		}
	}
	c.mediaStart = c.written
	return c.write(longMediaHeader(0))
}

func longMediaHeader(size int64) []byte {
	return binary.BigEndian.AppendUint64(append(u32(sizeLong), typeMediaData...), uint64(size))
}

// WriteSample writes the next frame, after what other tracks have up to it.
func (c *Cutter) WriteSample(data []byte) error {
	n := len(c.sizes)
	if n == len(c.frames) {
		return errors.New("mov: too many frames")
	}
	v := c.video
	if err := c.writeWaiting(v.seconds(v.timeOf(v.from+int64(n)) - v.timeOf(v.from))); err != nil {
		return err
	}
	v.offsets, v.counts = append(v.offsets, c.written), append(v.counts, 1)
	c.sizes = append(c.sizes, len(data))
	return c.write(data)
}

// writeWaiting copies the pieces of other tracks that start by the given time.
func (c *Cutter) writeWaiting(until float64) error {
	for len(c.waiting) > 0 && c.waiting[0].seconds <= until {
		p := c.waiting[0]
		c.waiting = c.waiting[1:]
		p.track.offsets, p.track.counts = append(p.track.offsets, c.written), append(p.track.counts, int(p.samples))
		if err := c.writePiece(p); err != nil {
			return err
		}
	}
	return nil
}

func (c *Cutter) writePiece(p piece) error {
	if p.first && p.track.isTimecode() && p.size >= sizeEntrySize {
		b := make([]byte, p.size)
		if err := readAt(c.m.r, b, p.offset); err != nil {
			return err
		}
		binary.BigEndian.PutUint32(b, p.track.laterTimecode(binary.BigEndian.Uint32(b)))
		return c.write(b)
	}
	return c.copyRange(p.offset, p.size)
}

// Close writes the rest and the movie atom, and returns the size of the file.
// It does not close the output.
func (c *Cutter) Close() (int64, error) {
	if len(c.sizes) != len(c.frames) {
		return 0, fmt.Errorf("mov: %d of %d frames written", len(c.sizes), len(c.frames))
	}
	if err := c.writeWaiting(math.Inf(1)); err != nil {
		return 0, err
	}
	if _, err := c.out.WriteAt(longMediaHeader(c.written-c.mediaStart), c.mediaStart); err != nil {
		return 0, fmt.Errorf("mov: %w", err)
	}
	err := c.write(c.movie().appendTo(nil))
	return c.written, err
}

func (c *Cutter) copyRange(offset, size int64) error {
	w := Writer{m: c.m, out: c.out, from: offset}
	err := w.copyRange(offset + size)
	c.written += w.written
	return err
}

func (c *Cutter) write(b []byte) error {
	n, err := c.out.Write(b)
	c.written += int64(n)
	if err != nil {
		return fmt.Errorf("mov: %w", err)
	}
	return nil
}

// movie is the movie atom of the part.
func (c *Cutter) movie() *atom {
	header := c.m.movie.child(typeMovieHeader)
	movieScale := c.video.timeScale
	if header != nil {
		movieScale = timeScaleOf(header.payload)
	}
	out := &atom{kind: typeMovie}
	for _, child := range c.m.movie.children {
		switch {
		case child.kind == typeMovieHeader:
			child = withDuration(child, headerDurationAt(child.payload), c.video.lasts(movieScale))
		case child == c.m.video:
			child = c.track(c.video, movieScale)
		case child.kind == typeTrack:
			i := slices.IndexFunc(c.others, func(t *cutTrack) bool { return t.source == child })
			if i < 0 {
				continue
			}
			child = c.track(c.others[i], movieScale)
		}
		out.children = append(out.children, child)
	}
	return out
}

// track is the atom of t with new tables. It needs no edit list: the
// part starts with its first sample.
func (c *Cutter) track(t *cutTrack, movieScale int64) *atom {
	isVideo := t == c.video
	out := &atom{kind: typeTrack}
	for _, child := range t.source.children {
		switch child.kind {
		case typeEdits:
			continue
		case typeAperture:
			if isVideo && c.isCropped() {
				continue // it describes the old size
			}
		case typeTrackHeader:
			at := trackDuration
			if isVersion64(child.payload) {
				at = trackDuration64
			}
			child = withDuration(child, at, t.lasts(movieScale))
			if isVideo && c.isCropped() {
				c.resizeTrack(child)
			}
		case typeMedia:
			child = c.media(t, child)
		}
		out.children = append(out.children, child)
	}
	return out
}

func (c *Cutter) media(t *cutTrack, source *atom) *atom {
	out := &atom{kind: source.kind}
	for _, child := range source.children {
		switch child.kind {
		case typeMediaHeader:
			child = withDuration(child, headerDurationAt(child.payload), t.lasts(t.timeScale))
		case typeMediaInfo:
			info := &atom{kind: child.kind}
			for _, part := range child.children {
				if part.kind == typeSampleTable {
					part = c.sampleTable(t, part)
				}
				info.children = append(info.children, part)
			}
			child = info
		}
		out.children = append(out.children, child)
	}
	return out
}

func (c *Cutter) sampleTable(t *cutTrack, source *atom) *atom {
	description := source.child(typeDescription)
	sizes := t.sizeTable()
	if t == c.video {
		sizes = append(u32(0, 0, len(c.sizes)), u32(c.sizes...)...)
		description = c.videoDescription(description)
	}
	return &atom{kind: typeSampleTable, children: []*atom{
		description, t.timeTable(), chunkMap(t.counts), leaf(typeSizes, sizes), offsetTable(t.offsets),
	}}
}

func (c *Cutter) isCropped() bool { return c.cut.Width > 0 }

func (c *Cutter) videoDescription(source *atom) *atom {
	b := slices.Clone(source.payload)
	if c.cut.Tag != "" && c.cut.Tag != c.m.Tag {
		b = retag(b, c.cut.Tag)
	}
	if at := tableStart + videoSizeOffset; c.isCropped() && len(b) >= at+4 {
		copy(b[at:], u16(c.cut.Width, c.cut.Height))
	}
	return &atom{kind: source.kind, payload: b}
}

// resizeTrack changes the size the track is shown at as much as that of the
// picture, which it may differ from.
func (c *Cutter) resizeTrack(header *atom) {
	description := sampleTable(c.m.video).child(typeDescription).payload
	size, at := len(header.payload)-trackSizeFromEnd, tableStart+videoSizeOffset
	if size < 0 || len(description) < at+4 {
		return
	}
	be := binary.BigEndian
	for i, now := range []int{c.cut.Width, c.cut.Height} {
		old := float64(max(be.Uint16(description[at+2*i:]), 1))
		shown := header.payload[size+4*i:]
		be.PutUint32(shown, uint32(math.Round(float64(be.Uint32(shown))*float64(now)/old)))
	}
}

func isVersion64(header []byte) bool { return len(header) > 0 && header[0] == version64 }

func timeScaleOf(header []byte) int64 {
	at := headerTimeScale
	if isVersion64(header) {
		at = headerTimeScale64
	}
	if len(header) < at+4 {
		return 0
	}
	return int64(binary.BigEndian.Uint32(header[at:]))
}

// headerDurationAt is where a movie or media header holds its duration: after
// the time scale.
func headerDurationAt(header []byte) int {
	if isVersion64(header) {
		return headerTimeScale64 + 4
	}
	return headerTimeScale + 4
}

// withDuration is a copy of a header with the duration at the given place.
func withDuration(header *atom, at int, duration int64) *atom {
	b := slices.Clone(header.payload)
	switch {
	case isVersion64(b) && len(b) >= at+8:
		binary.BigEndian.PutUint64(b[at:], uint64(duration))
	case !isVersion64(b) && len(b) >= at+4:
		binary.BigEndian.PutUint32(b[at:], uint32(duration))
	}
	return &atom{kind: header.kind, payload: b}
}
