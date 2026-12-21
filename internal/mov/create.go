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
	// Audio is nil for a movie without sound.
	Audio *Audio
	// Metadata describes the shot, in the order given; it may be empty.
	Metadata []Metadata
}

// Audio describes uncompressed sound: big-endian PCM, interleaved.
type Audio struct{ Channels, SampleRate, BitsPerSample int }

// frameSize is the size of one sample of every channel.
func (a Audio) frameSize() int { return a.Channels * a.BitsPerSample / bitsPerByte }

// audioTags are the sample formats a movie may have, by bits per sample.
var audioTags = map[int]string{16: "twos", 24: "in24"}

// Creator writes a movie from nothing: a ProRes RAW track, a timecode
// track and, if there is sound, an audio track, with the movie atom at the end.
type Creator struct {
	clip    Clip
	out     Output
	written int64
	sizes   []int
	offsets []int64 // of the frames
	// audioChunks are the offsets of the pieces of sound, audioFrames how
	// many samples of every channel each has.
	audioChunks []int64
	audioFrames []int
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
	audioTrack     = 3
	bitsPerByte    = 8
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
	if a := clip.Audio; a != nil && (audioTags[a.BitsPerSample] == "" || a.Channels <= 0 || a.SampleRate <= 0 || a.SampleRate > math.MaxUint16) {
		return nil, fmt.Errorf("mov: audio of %d bits, %d channels and %d Hz is not supported", a.BitsPerSample, a.Channels, a.SampleRate)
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
	c.sizes, c.offsets = append(c.sizes, len(pkt)), append(c.offsets, c.written)
	return c.write(pkt)
}

// WriteAudio adds samples of the clip's Audio, whole ones of every channel.
// Sound that follows the frames it belongs to closely plays best.
func (c *Creator) WriteAudio(samples []byte) error {
	if c.clip.Audio == nil || len(samples)%c.clip.Audio.frameSize() != 0 {
		return errors.New("mov: not samples of the clip's audio")
	}
	c.audioChunks = append(c.audioChunks, c.written)
	c.audioFrames = append(c.audioFrames, len(samples)/c.clip.Audio.frameSize())
	return c.write(samples)
}

// Close finishes the movie and returns its size. It does not close the
// output.
func (c *Creator) Close() (int64, error) {
	if len(c.sizes) == 0 {
		return 0, errors.New("mov: a movie needs a frame")
	}
	if c.duration() > math.MaxUint32 || c.audioLength() > math.MaxUint32 {
		return 0, errors.New("mov: the movie is too long")
	}
	if _, err := c.out.WriteAt(c.mediaHeader(), mediaHeaderStart); err != nil {
		return 0, fmt.Errorf("mov: %w", err)
	}
	err := c.write(c.movie().appendTo(nil))
	return c.written, err
}

func (c *Creator) duration() int { return len(c.sizes) * c.clip.FrameTime }

// matrix is the identity transformation of a track or movie.
var matrix = u32(unityScale, 0, 0, 0, unityScale, 0, 0, 0, unityW)

func (c *Creator) movie() *atom {
	tracks := []*atom{c.video(), c.timecode()}
	if len(c.audioChunks) > 0 {
		tracks = append(tracks, c.audio())
	}
	header := leaf("mvhd", u32(0, 0, 0, c.clip.TimeScale, c.duration(), unityScale), u16(volumeFull), make([]byte, 10),
		matrix, make([]byte, 24), u32(audioTrack+1))
	children := append([]*atom{header}, tracks...)
	if len(c.clip.Metadata) > 0 {
		children = append(children, metadataAtom(c.clip.Metadata))
	}
	return &atom{kind: typeMovie, children: children}
}

func (c *Creator) video() *atom {
	sizes := append(u32(0, 0, len(c.sizes)), u32(c.sizes...)...)
	table := c.sampleTable(c.videoDescription(), len(c.sizes), c.clip.FrameTime)
	table.children = append(table.children, leaf(typeSizes, sizes), offsetTable(c.offsets))
	mediaHeader := leaf("vmhd", u32(1), u16(copyMode, middleGrey, middleGrey, middleGrey))
	return c.track(videoTrack, "vide", mediaHeader, table)
}

func offsetTable(offsets []int64) *atom {
	table := u32(0, len(offsets))
	for _, o := range offsets {
		table = binary.BigEndian.AppendUint64(table, uint64(o))
	}
	return leaf(typeOffsets64, table)
}

// audioLength is the number of samples of every channel.
func (c *Creator) audioLength() int {
	sum := 0
	for _, n := range c.audioFrames {
		sum += n
	}
	return sum
}

func (c *Creator) audio() *atom {
	const pcmVersion, bytesPer16Bits = 1, 2
	a := *c.clip.Audio
	description := &atom{kind: audioTags[a.BitsPerSample], payload: join(
		make([]byte, 6), u16(1), // data reference
		u16(pcmVersion, 0), u32(0), u16(a.Channels, 16, 0, 0), u32(a.SampleRate<<16),
		u32(1, a.BitsPerSample/bitsPerByte, a.frameSize(), bytesPer16Bits),
	)}
	table := &atom{kind: typeSampleTable, children: []*atom{
		leaf(typeDescription, u32(0, 1), description.appendTo(nil)),
		leaf("stts", u32(0, 1, c.audioLength(), 1)),
		chunkMap(c.audioFrames),
		leaf(typeSizes, u32(0, a.frameSize(), c.audioLength())),
		offsetTable(c.audioChunks),
	}}
	return c.track(audioTrack, "soun", leaf("smhd", u32(0, 0)), table)
}

// chunkMap says how many samples each chunk has; an entry holds until the
// next one.
func chunkMap(counts []int) *atom {
	var entries []byte
	n := 0
	for i, count := range counts {
		if i == 0 || count != counts[i-1] {
			entries = append(entries, u32(i+1, count, 1)...)
			n++
		}
	}
	return leaf(typeChunkMap, u32(0, n), entries)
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
	width, height, volume := c.clip.Width, c.clip.Height, 0
	timeScale, duration := c.clip.TimeScale, c.duration()
	trackDuration := duration
	if id == audioTrack {
		width, height, volume = 0, 0, volumeFull
		timeScale, duration = c.clip.Audio.SampleRate, c.audioLength()
		trackDuration = int(int64(duration) * int64(c.clip.TimeScale) / int64(timeScale))
	}
	children := []*atom{leaf("tkhd", u32(trackEnabled, 0, 0, id, 0, trackDuration), make([]byte, 12), u16(volume, 0), matrix, u32(width<<16, height<<16))}
	if id == videoTrack {
		children = append(children, leaf("tref", leaf("tmcd", u32(timecodeTrack)).appendTo(nil)))
	}
	refs := &atom{kind: typeDataInfo, children: []*atom{leaf(typeDataRefs, u32(0, 1), leaf("alis", u32(selfContainedFlag)).appendTo(nil))}}
	info := &atom{kind: typeMediaInfo, children: []*atom{mediaHeader, handlerAtom("dhlr", "alis"), refs, table}}
	media := &atom{kind: typeMedia, children: []*atom{
		leaf("mdhd", u32(0, 0, 0, timeScale, duration), u16(languageNone, 0)),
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
