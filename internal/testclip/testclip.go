// Package testclip makes small ProRes RAW packets and movies for tests, so
// that they need no footage. The picture is noise.
package testclip

import (
	"encoding/binary"
	"math"
	"math/rand/v2"

	"rawconv/internal/prr"
)

// Frame says what a packet looks like.
type Frame struct {
	Version       int
	Width, Height int
	// TileAlign is the log2 of a tile's width in 16 sensels.
	TileAlign int
	Scale     int
	// QuantMatrix adds a matrix that is coarser at high frequencies.
	QuantMatrix bool
	Seed        uint64
	// Tail follows the last tile.
	Tail []byte
}

// Frames as cameras write them: Atomos recorders (version 0, HQ) and
// Panasonic (version 1). Neither size is a whole number of tiles.
var (
	HQ       = Frame{Version: 0, Width: 600, Height: 296, TileAlign: 3, Scale: 15, QuantMatrix: true}
	Standard = Frame{Version: 1, Width: 632, Height: 280, TileAlign: 4, Scale: 45, Tail: []byte("\x00\x00\x00\x08eomd")}
)

// Layout of the parts Packet writes; see internal/prr.
const (
	headerLen      = 72 // from its length field to the flags
	matrixLen      = 64
	tileHeaderLen  = 8
	coeffsPerBlock = 64
	senselRange    = 61312
	unity          = 1
)

// Packet encodes f.
func Packet(f Frame) []byte {
	be := binary.BigEndian
	length, flags := headerLen, f.TileAlign<<1
	if f.QuantMatrix {
		length, flags = length+matrixLen, flags|1
	}
	head := make([]byte, 8+length)
	copy(head[4:], "prrf")
	be.PutUint16(head[8:], uint16(length))
	head[11] = byte(f.Version)
	copy(head[12:], "test")
	be.PutUint16(head[16:], uint16(f.Width))
	be.PutUint16(head[18:], uint16(f.Height))
	be.PutUint16(head[26:], senselRange)
	for _, offset := range []int{28, 32, 36, 52, 68, 72} { // white balance, the matrix diagonal, gain
		be.PutUint32(head[offset:], math.Float32bits(unity))
	}
	be.PutUint16(head[78:], uint16(flags))
	for i := 80; i < len(head); i++ {
		head[i] = byte(1 + (i-80)/16)
	}

	random := rand.New(rand.NewPCG(f.Seed, uint64(f.Version)))
	var table, tiles []byte
	columns := (f.Width + 15) / 16
	for range (f.Height + 15) / 16 {
		left := columns
		for width := 1 << f.TileAlign; left > 0; width >>= 1 {
			for ; width <= left; left -= width {
				t := tile(random, width, f.Scale)
				table = be.AppendUint16(table, uint16(len(t)))
				tiles = append(tiles, t...)
			}
		}
	}
	pkt := append(head, table...)
	pkt = append(append(pkt, tiles...), f.Tail...)
	be.PutUint32(pkt, uint32(len(pkt)))
	return pkt
}

// tile codes noise that fades towards high frequencies.
func tile(random *rand.Rand, blocks, scale int) []byte {
	c := prr.Coefficients{Scale: scale}
	c.Resize(blocks)
	for _, coeffs := range c.Components {
		for i := range coeffs {
			spread := 24 / float64(1+i/blocks)
			if i < blocks {
				spread = 300
			}
			coeffs[i] = int32(random.NormFloat64() * spread)
		}
	}
	empty := prr.Tile{Blocks: blocks, Data: append([]byte{tileHeaderLen << 3}, make([]byte, tileHeaderLen-1)...)}
	data, err := empty.Encode(&c)
	if err != nil {
		panic(err) // the noise above is always in range
	}
	return data
}

// Layout says how a movie file is put together.
type Layout struct {
	Tag string // codec tag of the video
	// MovieFirst puts the movie atom before the media data, as cameras do.
	MovieFirst bool
	// LongOffsets uses 64-bit chunk offsets.
	LongOffsets bool
	// UniformSize leaves out the table of sample sizes; every packet must
	// have the same length.
	UniformSize bool
}

// AudioChunk is the sound that follows frame i of a Movie.
func AudioChunk(i int) []byte {
	b := make([]byte, 96)
	for j := range b {
		b[j] = byte(i*7 + j)
	}
	return b
}

// Metadata is the payload of a Movie's udta atom.
const Metadata = "camera metadata"

func atom(kind string, parts ...[]byte) []byte {
	b := append(make([]byte, 4), kind...)
	for _, p := range parts {
		b = append(b, p...)
	}
	binary.BigEndian.PutUint32(b, uint32(len(b)))
	return b
}

func words(values ...int) []byte {
	var b []byte
	for _, v := range values {
		b = binary.BigEndian.AppendUint32(b, uint32(v))
	}
	return b
}

// Movie is a file with a video track of packets and an audio track, one
// chunk of each in turn.
func Movie(packets [][]byte, l Layout) []byte {
	start := func(movieLen int) int {
		if l.MovieFirst {
			return 16 + movieLen + 8
		}
		return 16 + 8
	}
	movie := func(base int) []byte {
		var video, audio, sizes []int
		pos := base
		for i, p := range packets {
			video, sizes = append(video, pos), append(sizes, len(p))
			pos += len(p)
			audio = append(audio, pos)
			pos += len(AudioChunk(i))
		}
		entry := append(append(make([]byte, 50), 20), "Apple ProRes RAW HQ "...)
		entry = append(entry, make([]byte, 86-len(entry))...)
		binary.BigEndian.PutUint32(entry, uint32(len(entry)))
		copy(entry[4:], l.Tag)
		sizeTable := words(append([]int{0, 0, len(sizes)}, sizes...)...)
		if l.UniformSize {
			sizeTable = words(0, sizes[0], len(sizes))
		}
		sound := words(16, 0, 0, 0)
		copy(sound[4:], "lpcm")
		return atom("moov", atom("mvhd", make([]byte, 100)), atom("udta", []byte(Metadata)),
			track(entry, sizeTable, 1, video, l.LongOffsets),
			track(sound, words(0, 1, len(packets)*len(AudioChunk(0))), len(AudioChunk(0)), audio, l.LongOffsets))
	}
	var media []byte
	for i, p := range packets {
		media = append(append(media, p...), AudioChunk(i)...)
	}
	file := atom("ftyp", []byte("qt  "), words(0))
	mdat := atom("mdat", media)
	if l.MovieFirst {
		m := movie(start(len(movie(0))))
		return append(append(file, m...), mdat...)
	}
	return append(append(file, mdat...), movie(start(0))...)
}

func track(entry, sizeTable []byte, samplesPerChunk int, offsets []int, long bool) []byte {
	table := atom("stco", words(append([]int{0, len(offsets)}, offsets...)...))
	if long {
		b := words(0, len(offsets))
		for _, o := range offsets {
			b = binary.BigEndian.AppendUint64(b, uint64(o))
		}
		table = atom("co64", b)
	}
	refs := atom("dinf", atom("dref", words(0, 1), atom("alis", words(1))))
	stbl := atom("stbl", atom("stsd", words(0, 1), entry), atom("stsc", words(0, 1, 1, samplesPerChunk, 1)),
		atom("stsz", sizeTable), table)
	return atom("trak", atom("tkhd", make([]byte, 84)), atom("mdia", atom("minf", refs, stbl)))
}
