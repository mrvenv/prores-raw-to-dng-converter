// Package mov makes a copy of a QuickTime movie with the samples of its
// ProRes RAW track replaced. Everything else in the file, such as audio,
// timecode and the camera's metadata, is copied byte for byte; only sample
// sizes and offsets are updated.
package mov

import (
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"slices"
)

// Codec tags of ProRes RAW.
const (
	TagProResRAW   = "aprn"
	TagProResRAWHQ = "aprh"
)

// Sizes of table entries, and fields of a sample size table.
const (
	chunkMapEntrySize  = 12
	sizeEntrySize      = 4
	offsetEntrySize32  = 4
	offsetEntrySize64  = 8
	uniformSizeOffset  = versionSize
	sampleCountOffset  = uniformSizeOffset + 4
	sampleSizesOffset  = sampleCountOffset + 4
	selfContainedFlag  = 1
	dataRefFlagsOffset = atomHeaderSize
)

// ErrUnsupported: the file is laid out in a way this package cannot rewrite.
var ErrUnsupported = errors.New("mov: unsupported file layout")

// Sample is one frame of the video track.
type Sample struct {
	Offset int64
	Size   int
	// index is its place in the track.
	index int
}

// Movie is a parsed file.
type Movie struct {
	r     io.ReaderAt
	size  int64
	top   []topAtom
	movie *atom
	video *atom // the ProRes RAW track
	// Samples are the video samples in the order they lie in the file.
	Samples []Sample
	// Tag is the codec tag of the video track.
	Tag string
}

// Parse reads the structure of a file of size bytes.
func Parse(r io.ReaderAt, size int64) (*Movie, error) {
	top, err := readTopLevel(r, size)
	if err != nil {
		return nil, err
	}
	m := &Movie{r: r, size: size, top: top}
	for _, t := range top {
		switch t.kind {
		case typeFragment:
			return nil, fmt.Errorf("%w: fragmented movie", ErrUnsupported)
		case typeMovie:
			b := make([]byte, t.size)
			if err := readAt(r, b, t.start); err != nil {
				return nil, err
			}
			if m.movie, err = parseAtom(b); err != nil {
				return nil, err
			}
		}
	}
	if m.movie == nil {
		return nil, errors.New("mov: no movie atom; the recording may not have been finished")
	}
	if err := m.findVideo(); err != nil {
		return nil, err
	}
	return m, m.readSamples()
}

// VideoBytes is how much of the file the video samples take.
func (m *Movie) VideoBytes() int64 {
	var sum int64
	for _, s := range m.Samples {
		sum += int64(s.Size)
	}
	return sum
}

// Size is the size of the file.
func (m *Movie) Size() int64 { return m.size }

// ReadSample reads a video sample.
func (m *Movie) ReadSample(s Sample) ([]byte, error) {
	b := make([]byte, s.Size)
	return b, readAt(m.r, b, s.Offset)
}

// findVideo picks the first ProRes RAW track.
func (m *Movie) findVideo() error {
	for _, t := range m.tracks() {
		if tag := sampleTag(t); tag == TagProResRAW || tag == TagProResRAWHQ {
			m.video, m.Tag = t, tag
			return nil
		}
	}
	return errors.New("mov: no ProRes RAW track")
}

func (m *Movie) tracks() []*atom {
	var tracks []*atom
	for _, c := range m.movie.children {
		if c.kind == typeTrack {
			tracks = append(tracks, c)
		}
	}
	return tracks
}

func sampleTable(track *atom) *atom {
	return track.child(typeMedia).child(typeMediaInfo).child(typeSampleTable)
}

// sampleTag is the codec tag of a track's first sample description.
func sampleTag(track *atom) string {
	d := sampleTable(track).child(typeDescription)
	const end = tableStart + fourCCOffset + fourCCSize
	if d == nil || len(d.payload) < end {
		return ""
	}
	return string(d.payload[end-fourCCSize : end])
}

func (m *Movie) readSamples() error {
	if !selfContained(m.video) {
		return fmt.Errorf("%w: the video lies in another file", ErrUnsupported)
	}
	stbl := sampleTable(m.video)
	sizes, err := readSizes(stbl.child(typeSizes))
	if err != nil {
		return err
	}
	offsets, err := readOffsets(stbl)
	if err != nil {
		return err
	}
	perChunk, err := samplesPerChunk(stbl.child(typeChunkMap), len(offsets))
	if err != nil {
		return err
	}
	for chunk, offset := range offsets {
		for range perChunk[chunk] {
			i := len(m.Samples)
			if i == len(sizes) {
				break
			}
			m.Samples = append(m.Samples, Sample{offset, sizes[i], i})
			offset += int64(sizes[i])
		}
	}
	if len(m.Samples) != len(sizes) {
		return fmt.Errorf("mov: the chunks hold %d of %d frames", len(m.Samples), len(sizes))
	}
	slices.SortStableFunc(m.Samples, func(a, b Sample) int { return cmp.Compare(a.Offset, b.Offset) })
	return m.checkSamples()
}

// checkSamples makes sure that every sample can be replaced: it lies inside
// the media data and shares no bytes with another one.
func (m *Movie) checkSamples() error {
	var end int64
	for _, s := range m.Samples {
		if s.Offset < end {
			return fmt.Errorf("%w: frames overlap", ErrUnsupported)
		}
		end = s.Offset + int64(s.Size)
		if !slices.ContainsFunc(m.top, func(t topAtom) bool {
			return t.kind == typeMediaData && s.Offset >= t.start+t.header && end <= t.end()
		}) {
			return fmt.Errorf("mov: frame %d lies outside the media data", s.index)
		}
	}
	return nil
}

// selfContained reports whether a track's samples lie in this file.
func selfContained(track *atom) bool {
	refs := track.child(typeMedia).child(typeMediaInfo).child(typeDataInfo).child(typeDataRefs)
	if refs == nil || len(refs.payload) < tableStart+dataRefFlagsOffset+versionSize {
		return true // nothing says otherwise
	}
	flags := binary.BigEndian.Uint32(refs.payload[tableStart+dataRefFlagsOffset:])
	return flags&selfContainedFlag != 0
}

func readSizes(a *atom) ([]int, error) {
	if a == nil {
		return nil, fmt.Errorf("%w: no sample size table", ErrUnsupported)
	}
	if len(a.payload) < sampleSizesOffset {
		return nil, errTruncated
	}
	be := binary.BigEndian
	uniform, count := int(be.Uint32(a.payload[uniformSizeOffset:])), int64(be.Uint32(a.payload[sampleCountOffset:]))
	entries := a.payload[sampleSizesOffset:]
	const maxUniformSamples = 1 << 26 // rejects a damaged count before memory is allocated
	if uniform == 0 && count*sizeEntrySize > int64(len(entries)) || count > maxUniformSamples {
		return nil, errTruncated
	}
	sizes := make([]int, count)
	for i := range sizes {
		sizes[i] = uniform
		if uniform == 0 {
			sizes[i] = int(be.Uint32(entries[i*sizeEntrySize:]))
		}
	}
	return sizes, nil
}

// readOffsets are the chunk offsets of a sample table.
func readOffsets(stbl *atom) ([]int64, error) {
	be := binary.BigEndian
	if long := stbl.child(typeOffsets64); long != nil {
		b, err := table(long, offsetEntrySize64)
		if err != nil {
			return nil, err
		}
		offsets := make([]int64, len(b)/offsetEntrySize64)
		for i := range offsets {
			offsets[i] = int64(be.Uint64(b[i*offsetEntrySize64:]))
		}
		return offsets, nil
	}
	b, err := table(stbl.child(typeOffsets32), offsetEntrySize32)
	if err != nil {
		return nil, err
	}
	offsets := make([]int64, len(b)/offsetEntrySize32)
	for i := range offsets {
		offsets[i] = int64(be.Uint32(b[i*offsetEntrySize32:]))
	}
	return offsets, nil
}

// samplesPerChunk expands the chunk map: an entry holds from its first
// chunk, counted from 1, up to the next entry's.
func samplesPerChunk(a *atom, chunks int) ([]int, error) {
	b, err := table(a, chunkMapEntrySize)
	if err != nil {
		return nil, err
	}
	be := binary.BigEndian
	counts := make([]int, chunks)
	for ; len(b) > 0; b = b[chunkMapEntrySize:] {
		first, samples := int(be.Uint32(b)), int(be.Uint32(b[4:]))
		if first < 1 {
			return nil, errors.New("mov: bad chunk map")
		}
		for i := first - 1; i < chunks; i++ {
			counts[i] = samples
		}
	}
	return counts, nil
}
