// Package prr parses Apple ProRes RAW frame headers ("prrf" packets).
//
// Layout follows FFmpeg's libavcodec/prores_raw.c (offsets are relative to
// the start of the packet).
package prr

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
)

// Header holds the per-frame metadata stored in a ProRes RAW packet.
type Header struct {
	Version          int
	Vendor           string
	Width, Height    int
	CropLeft         int
	CropRight        int
	CropTop          int
	CropBottom       int
	BayerPattern     int // 0 = RGGB
	SenselValueRange int
	WBRed            float64    // white balance multiplier for red
	WBBlue           float64    // white balance multiplier for blue
	ColorMatrix      [9]float64 // camera RGB -> CIE XYZ (D65), row-major
	Gain             float64
	WBCCT            int // Kelvin
	Flags            int
}

// blackLevel is fixed by the format, in the 16-bit sample domain that
// FFmpeg's decoder produces.
const blackLevel = 0x100

// BlackLevel is the sample value of no light.
func (h Header) BlackLevel() int { return blackLevel }

// WhiteLevel is the sample value at which the sensor clips.
func (h Header) WhiteLevel() int { return h.SenselValueRange + blackLevel }

// Offsets of the header fields in a packet (decode_frame).
const (
	fourCCOffset      = 4
	headerStart       = 8 // the header's length, which counts from here
	versionOffset     = 11
	vendorOffset      = 12
	widthOffset       = 16
	heightOffset      = 18
	cropOffset        = 20 // left, right, top, bottom
	patternOffset     = 24
	rangeOffset       = 26
	wbRedOffset       = 28
	wbBlueOffset      = 32
	colorMatrixOffset = 36
	gainOffset        = 72
	cctOffset         = 76
	flagsOffset       = 78
	// minHeaderBytes reaches through the flags field; optional fields and
	// the tile table follow.
	minHeaderBytes = 80

	// minHeaderLen is the shortest header length that covers the flags.
	minHeaderLen     = 70
	bayerPatternMask = 3
	floatSize        = 4
)

const frameFourCC = "prrf"

// ParseHeader parses the frame header at the start of a ProRes RAW packet.
func ParseHeader(pkt []byte) (Header, error) {
	var h Header
	if len(pkt) < minHeaderBytes {
		return h, errors.New("prr: packet too short")
	}
	if fourCC := string(pkt[fourCCOffset:headerStart]); fourCC != frameFourCC {
		return h, fmt.Errorf("prr: bad fourcc %q", fourCC)
	}
	be := binary.BigEndian
	u16 := func(off int) int { return int(be.Uint16(pkt[off:])) }
	f32 := func(off int) float64 { return float64(math.Float32frombits(be.Uint32(pkt[off:]))) }
	if headerLen := u16(headerStart); headerLen < minHeaderLen || headerStart+headerLen > len(pkt) {
		return h, fmt.Errorf("prr: bad header length %d", headerLen)
	}
	crop := pkt[cropOffset:]
	h = Header{
		Version: int(pkt[versionOffset]), Vendor: string(pkt[vendorOffset:widthOffset]),
		Width: u16(widthOffset), Height: u16(heightOffset),
		CropLeft: int(crop[0]), CropRight: int(crop[1]), CropTop: int(crop[2]), CropBottom: int(crop[3]),
		BayerPattern: u16(patternOffset) & bayerPatternMask, SenselValueRange: u16(rangeOffset),
		WBRed: f32(wbRedOffset), WBBlue: f32(wbBlueOffset),
		Gain: f32(gainOffset), WBCCT: u16(cctOffset), Flags: u16(flagsOffset),
	}
	for i := range h.ColorMatrix {
		h.ColorMatrix[i] = f32(colorMatrixOffset + floatSize*i)
	}
	return h, nil
}

const (
	// packetSizeLen is the size field at the start of a packet.
	packetSizeLen = 4
	// maxPacketSize rejects a damaged size field before memory is allocated.
	maxPacketSize = 1 << 30
)

// PacketReader splits a concatenated stream of ProRes RAW packets
// (as produced by `ffmpeg -c copy -f data -`). Each packet begins with its
// own big-endian 32-bit size, which includes the size field itself.
type PacketReader struct {
	r   io.Reader
	buf []byte
}

// NewPacketReader reads packets from r.
func NewPacketReader(r io.Reader) *PacketReader { return &PacketReader{r: r} }

// Next returns the next packet. The returned slice is reused on the next call.
func (p *PacketReader) Next() ([]byte, error) {
	var sz [packetSizeLen]byte
	if _, err := io.ReadFull(p.r, sz[:]); err != nil {
		return nil, err
	}
	n := int(binary.BigEndian.Uint32(sz[:]))
	if n < minHeaderBytes || n > maxPacketSize {
		return nil, fmt.Errorf("prr: implausible packet size %d", n)
	}
	if cap(p.buf) < n {
		p.buf = make([]byte, n)
	}
	p.buf = p.buf[:n]
	copy(p.buf, sz[:])
	if _, err := io.ReadFull(p.r, p.buf[packetSizeLen:]); err != nil {
		return nil, err
	}
	return p.buf, nil
}
