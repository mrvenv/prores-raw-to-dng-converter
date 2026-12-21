package mov

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// Clip describes the movie a Creator makes.
type Clip struct {
	Width, Height int
	// Tag is TagProResRAW or TagProResRAWHQ.
	Tag string
	// TimeScale is the units per second, FrameTime a frame's length in them.
	TimeScale, FrameTime int
	// FirstFrame is the timecode of the first frame, counted in frames
	// since midnight, and DropFrame how it is counted.
	FirstFrame int
	DropFrame  bool
}

// Creator writes a movie from nothing: a ProRes RAW track and a timecode
// track, with the movie atom at the end.
type Creator struct {
	clip    Clip
	out     Output
	written int64
	sizes   []int
}

// Fields of the atoms a Creator writes (QuickTime File Format). Times are
// in 1904 epoch seconds; 0 is "not known".
const (
	unityScale     = 1 << 16 // 16.16 fixed point
	unityW         = 1 << 30 // 2.30 fixed point
	trackEnabled   = 0xf     // enabled, in the movie, preview and poster
	languageNone   = 0x55c4  // "und"
	resolution72   = 72 << 16
	depth24        = 24
	noColourTable  = 0xffff
	spatialQuality = 0x3ff
	copyMode       = 0x40   // graphics mode: dither copy
	middleGrey     = 0x8000 // its colour
	volumeFull     = 0x100
	timecodeDrop   = 1
	timecode24Hour = 2
	videoTrack     = 1
	timecodeTrack  = 2
	proResRAWHQ    = "Apple ProRes RAW HQ"
	// mediaHeaderStart is where the media data atom's header lies: after
	// the file type atom.
	mediaHeaderStart = 20
)

// NewCreator starts the movie clip in out.
func NewCreator(out Output, clip Clip) (*Creator, error) {
	if clip.TimeScale <= 0 || clip.FrameTime <= 0 || clip.Width <= 0 || clip.Height <= 0 {
		return nil, errors.New("mov: the clip has no size or frame rate")
	}
	if clip.Tag != TagProResRAW && clip.Tag != TagProResRAWHQ {
		return nil, fmt.Errorf("mov: unknown codec tag %q", clip.Tag)
	}
	c := &Creator{clip: clip, out: out}
	head := leaf("ftyp", []byte("qt  "), u32(0), []byte("qt  ")).appendTo(nil)
	head = append(head, c.mediaHeader()...)
	// The first sample is the timecode's only one.
	head = binary.BigEndian.AppendUint32(head, uint32(clip.FirstFrame))
	return c, c.write(head)
}

// mediaHeader always has the long form, so that it needs no guess about the
// size of the clip.
func (c *Creator) mediaHeader() []byte {
	b := append(u32(sizeLong), typeMediaData...)
	return binary.BigEndian.AppendUint64(b, uint64(max(c.written-mediaHeaderStart, 0)))
}

func (c *Creator) write(b []byte) error {
	n, err := c.out.Write(b)
	c.written += int64(n)
	if err != nil {
		return fmt.Errorf("mov: %w", err)
	}
	return nil
}

// WriteFrame adds a frame.
func (c *Creator) WriteFrame(pkt []byte) error {
	c.sizes = append(c.sizes, len(pkt))
	return c.write(pkt)
}

// Close finishes the movie. It does not close the output.
func (c *Creator) Close() error {
	if len(c.sizes) == 0 {
		return errors.New("mov: a movie needs a frame")
	}
	if c.duration() > math.MaxUint32 {
		return errors.New("mov: the movie is too long")
	}
	if _, err := c.out.WriteAt(c.mediaHeader(), mediaHeaderStart); err != nil {
		return fmt.Errorf("mov: %w", err)
	}
	return c.write(c.movie().appendTo(nil))
}

func (c *Creator) duration() int { return len(c.sizes) * c.clip.FrameTime }

// matrix is the identity transformation of a track or movie.
var matrix = u32(unityScale, 0, 0, 0, unityScale, 0, 0, 0, unityW)

func (c *Creator) movie() *atom {
	header := leaf("mvhd", u32(0, 0, 0, c.clip.TimeScale, c.duration(), unityScale), u16(volumeFull), make([]byte, 10),
		matrix, make([]byte, 24), u32(timecodeTrack+1))
	return &atom{kind: typeMovie, children: []*atom{header, c.video(), c.timecode()}}
}

func (c *Creator) video() *atom {
	first := int64(mediaHeaderStart + longAtomHeaderSize + sizeEntrySize)
	sizes, offsets := u32(0, 0, len(c.sizes)), u32(0, len(c.sizes))
	for _, size := range c.sizes {
		sizes = append(sizes, u32(size)...)
		offsets = binary.BigEndian.AppendUint64(offsets, uint64(first))
		first += int64(size)
	}
	table := c.sampleTable(c.videoDescription(), len(c.sizes), c.clip.FrameTime)
	table.children = append(table.children, leaf(typeSizes, sizes), leaf(typeOffsets64, offsets))
	mediaHeader := leaf("vmhd", u32(1), u16(copyMode, middleGrey, middleGrey, middleGrey))
	return c.track(videoTrack, "vide", mediaHeader, table)
}

func (c *Creator) videoDescription() []byte {
	name := proResRAWHQ
	if c.clip.Tag == TagProResRAW {
		name = proResRAWName
	}
	pascal := make([]byte, compressorNameSize)
	pascal[0] = byte(len(name))
	copy(pascal[1:], name)
	body := &atom{kind: c.clip.Tag, payload: join(
		make([]byte, 6), u16(1), // data reference
		u32(0), []byte("appl"), u32(0, spatialQuality), // version, compressor's maker, quality
		u16(c.clip.Width, c.clip.Height), u32(resolution72, resolution72, 0),
		u16(1), pascal, u16(depth24, noColourTable),
		leaf("fiel", []byte{1, 0}).appendTo(nil), // progressive
		leaf("pasp", u32(1, 1)).appendTo(nil),
		u32(0),
	)}
	return body.appendTo(nil)
}

func (c *Creator) timecode() *atom {
	flags := timecode24Hour
	if c.clip.DropFrame {
		flags |= timecodeDrop
	}
	perSecond := (c.clip.TimeScale + c.clip.FrameTime/2) / c.clip.FrameTime
	description := &atom{kind: "tmcd", payload: join(make([]byte, 6), u16(1), u32(0, flags, c.clip.TimeScale, c.clip.FrameTime),
		[]byte{byte(perSecond), 0})}
	table := c.sampleTable(description.appendTo(nil), 1, c.duration())
	table.children = append(table.children, leaf(typeSizes, u32(0, sizeEntrySize, 1)),
		leaf(typeOffsets64, u32(0, 1, 0, mediaHeaderStart+longAtomHeaderSize)))
	font := []byte("\x07Chicago")
	header := leaf("gmhd",
		leaf("gmin", u32(0), u16(copyMode, middleGrey, middleGrey, middleGrey, 0, 0)).appendTo(nil),
		leaf("tmcd", leaf("tcmi", u32(0), u16(0, 0, 12, 0), make([]byte, 12), font).appendTo(nil)).appendTo(nil))
	return c.track(timecodeTrack, "tmcd", header, table)
}

// sampleTable describes count samples of the given length, one to a chunk.
func (c *Creator) sampleTable(description []byte, count, length int) *atom {
	return &atom{kind: typeSampleTable, children: []*atom{
		leaf(typeDescription, u32(0, 1), description),
		leaf("stts", u32(0, 1, count, length)),
		leaf(typeChunkMap, u32(0, 1, 1, 1, 1)),
	}}
}

func (c *Creator) track(id int, handler string, mediaHeader, table *atom) *atom {
	width, height := c.clip.Width, c.clip.Height
	children := []*atom{leaf("tkhd", u32(trackEnabled, 0, 0, id, 0, c.duration()), make([]byte, 16), matrix, u32(width<<16, height<<16))}
	if id == videoTrack {
		children = append(children, leaf("tref", leaf("tmcd", u32(timecodeTrack)).appendTo(nil)))
	}
	refs := &atom{kind: typeDataInfo, children: []*atom{leaf(typeDataRefs, u32(0, 1), leaf("alis", u32(selfContainedFlag)).appendTo(nil))}}
	info := &atom{kind: typeMediaInfo, children: []*atom{mediaHeader, handlerAtom("dhlr", "alis"), refs, table}}
	media := &atom{kind: typeMedia, children: []*atom{
		leaf("mdhd", u32(0, 0, 0, c.clip.TimeScale, c.duration()), u16(languageNone, 0)),
		handlerAtom("mhlr", handler), info,
	}}
	return &atom{kind: typeTrack, children: append(children, media)}
}

func handlerAtom(kind, subtype string) *atom {
	return leaf("hdlr", u32(0), []byte(kind), []byte(subtype), make([]byte, 13))
}

func leaf(kind string, parts ...[]byte) *atom { return &atom{kind: kind, payload: join(parts...)} }

func join(parts ...[]byte) []byte {
	var b []byte
	for _, p := range parts {
		b = append(b, p...)
	}
	return b
}

func u16(values ...int) []byte {
	var b []byte
	for _, v := range values {
		b = binary.BigEndian.AppendUint16(b, uint16(v))
	}
	return b
}

func u32(values ...int) []byte {
	var b []byte
	for _, v := range values {
		b = binary.BigEndian.AppendUint32(b, uint32(v))
	}
	return b
}
