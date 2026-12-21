package mov

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
)

// compressorName is where a video sample description names its codec, as a
// Pascal string, counted from the start of the description.
const (
	compressorNameOffset = 50
	compressorNameSize   = 32
	proResRAWName        = "Apple ProRes RAW"
)

// Output is where a Writer writes; *os.File is one.
type Output interface {
	io.Writer
	io.WriterAt
}

// Writer writes a copy of a movie with other video samples. Atoms keep
// their order.
type Writer struct {
	m   *Movie
	out Output
	tag string

	longOffsets bool // stco tables become co64
	next        int  // atom of m.top that is being copied
	from        int64
	written     int64
	mediaHeader mediaHeader
	moviePos    int64
	movieSize   int64
	sizes       []int // of the new samples, by index
	sample      int
	moved       []move
}

// move says that the bytes from old on now lie from new on, up to the next
// move.
type move struct{ old, new int64 }

// mediaHeader is the header of the media data being written; its size is
// filled in at the end.
type mediaHeader struct {
	pos  int64
	long bool
}

// NewWriter starts the copy of m. tag is the codec tag to give the video,
// "" to keep it.
func (m *Movie) NewWriter(out Output, tag string) *Writer {
	return newWriter(m, out, tag, needsLongOffsets(m.size+m.sizeTableGrowth()))
}

func newWriter(m *Movie, out Output, tag string, longOffsets bool) *Writer {
	w := &Writer{m: m, out: out, tag: tag, longOffsets: longOffsets, sizes: make([]int, len(m.Samples))}
	w.movieSize = w.newMovie(func(old int64) int64 { return old }).size()
	return w
}

// sizeTableGrowth is how much the movie atom grows when all frames had one
// size and now need a table.
func (m *Movie) sizeTableGrowth() int64 {
	old := len(sampleTable(m.video).child(typeSizes).payload)
	return int64(max(sampleSizesOffset+len(m.Samples)*sizeEntrySize-old, 0))
}

// WriteSample writes the data that replaces the next of Movie.Samples. It
// must not be longer than the sample was.
func (w *Writer) WriteSample(data []byte) error {
	if w.sample == len(w.m.Samples) {
		return errors.New("mov: too many frames")
	}
	s := w.m.Samples[w.sample]
	if len(data) > s.Size {
		return fmt.Errorf("mov: frame %d grew from %d to %d bytes", s.index, s.Size, len(data))
	}
	if err := w.copyTo(s.Offset); err != nil {
		return err
	}
	w.moved = append(w.moved, move{s.Offset, w.written})
	if err := w.write(data); err != nil {
		return err
	}
	w.from = s.Offset + int64(s.Size)
	w.moved = append(w.moved, move{w.from, w.written})
	w.sizes[s.index] = len(data)
	w.sample++
	return nil
}

// Close copies what follows the last sample and fills in sizes and offsets.
// It returns the size of the new file and does not close the output.
func (w *Writer) Close() (int64, error) {
	if w.sample != len(w.m.Samples) {
		return 0, fmt.Errorf("mov: %d of %d frames written", w.sample, len(w.m.Samples))
	}
	if err := w.copyTo(w.m.size); err != nil {
		return 0, err
	}
	b := w.newMovie(w.newOffset).appendTo(nil)
	if int64(len(b)) != w.movieSize {
		return 0, fmt.Errorf("mov: movie atom takes %d bytes, not %d", len(b), w.movieSize)
	}
	if _, err := w.out.WriteAt(b, w.moviePos); err != nil {
		return 0, fmt.Errorf("mov: %w", err)
	}
	return w.written, nil
}

// copyTo copies the source up to pos, which lies in the media data or is
// the end of the file.
func (w *Writer) copyTo(pos int64) error {
	for ; w.next < len(w.m.top); w.next++ {
		t := w.m.top[w.next]
		if w.from <= t.start {
			if t.start >= pos {
				return nil
			}
			if err := w.startAtom(t); err != nil {
				return err
			}
		}
		if t.kind == typeMovie {
			continue
		}
		if err := w.copyRange(min(pos, t.end())); err != nil {
			return err
		}
		if pos < t.end() {
			return nil
		}
		if t.kind == typeMediaData {
			if err := w.finishMediaData(); err != nil {
				return err
			}
		}
	}
	return nil
}

// startAtom writes the header of a top-level atom, or leaves room for the
// movie atom.
func (w *Writer) startAtom(t topAtom) error {
	w.from = t.start + t.header
	switch t.kind {
	case typeMovie:
		w.moviePos, w.from = w.written, t.end()
		return w.write(make([]byte, w.movieSize))
	case typeMediaData:
		// It can only shrink, so the kind of size field stays, unless the
		// source left the size out.
		w.mediaHeader = mediaHeader{w.written, t.header == longAtomHeaderSize || t.size > math.MaxUint32}
		size := atomHeaderSize
		if w.mediaHeader.long {
			size = longAtomHeaderSize
		}
		if err := w.write(make([]byte, size)); err != nil {
			return err
		}
	default:
		w.from = t.start // copied with its header
	}
	w.moved = append(w.moved, move{w.from, w.written})
	return nil
}

func (w *Writer) finishMediaData() error {
	size := uint64(w.written - w.mediaHeader.pos)
	b := binary.BigEndian.AppendUint32(nil, sizeLong)
	if !w.mediaHeader.long {
		b = binary.BigEndian.AppendUint32(nil, uint32(size))
	}
	b = append(b, typeMediaData...)
	if w.mediaHeader.long {
		b = binary.BigEndian.AppendUint64(b, size)
	}
	if _, err := w.out.WriteAt(b, w.mediaHeader.pos); err != nil {
		return fmt.Errorf("mov: %w", err)
	}
	return nil
}

func (w *Writer) copyRange(to int64) error {
	n, err := io.Copy(w.out, io.NewSectionReader(w.m.r, w.from, to-w.from))
	w.written += n
	if err == nil && n != to-w.from {
		err = errTruncated
	}
	if err != nil {
		return fmt.Errorf("mov: copying: %w", err)
	}
	w.from = to
	return nil
}

func (w *Writer) write(b []byte) error {
	n, err := w.out.Write(b)
	w.written += int64(n)
	if err != nil {
		return fmt.Errorf("mov: %w", err)
	}
	return nil
}

// newOffset is where the source's byte at old lies now.
func (w *Writer) newOffset(old int64) int64 {
	i := sort.Search(len(w.moved), func(i int) bool { return w.moved[i].old > old })
	if i == 0 {
		return old // before all media data: no track refers to it
	}
	return w.moved[i-1].new + old - w.moved[i-1].old
}

// newMovie is the movie atom for the new samples, with every chunk offset
// passed through newOffset. Its size does not depend on the values.
func (w *Writer) newMovie(newOffset func(int64) int64) *atom {
	return w.rewrite(w.m.movie, nil, newOffset)
}

// rewrite copies a, which belongs to track, or to none if that is nil.
func (w *Writer) rewrite(a, track *atom, newOffset func(int64) int64) *atom {
	if a.kind == typeTrack {
		track = a
	}
	out := &atom{kind: a.kind, payload: a.payload, trailer: a.trailer}
	for _, c := range a.children {
		out.children = append(out.children, w.rewrite(c, track, newOffset))
	}
	switch {
	case track == nil:
	case a.kind == typeSizes && track == w.m.video:
		out.payload = w.sizeTable(a.payload)
	case a.kind == typeDescription && track == w.m.video && w.tag != "" && w.tag != w.m.Tag:
		out.payload = retag(a.payload, w.tag)
	case (a.kind == typeOffsets32 || a.kind == typeOffsets64) && selfContained(track):
		w.rewriteOffsets(out, sampleTable(track), newOffset)
	}
	return out
}

func (w *Writer) sizeTable(old []byte) []byte {
	be := binary.BigEndian
	b := append([]byte{}, old[:versionSize]...)
	b = be.AppendUint32(b, 0) // sizes differ
	b = be.AppendUint32(b, uint32(len(w.sizes)))
	for _, size := range w.sizes {
		b = be.AppendUint32(b, uint32(size))
	}
	return b
}

// rewriteOffsets fills out, a chunk offset table, with the new offsets.
func (w *Writer) rewriteOffsets(out, stbl *atom, newOffset func(int64) int64) {
	offsets, err := readOffsets(stbl)
	if err != nil {
		return // a damaged table of another track stays as damaged as it was
	}
	be := binary.BigEndian
	if w.longOffsets {
		out.kind = typeOffsets64
	}
	b := append([]byte{}, out.payload[:tableStart]...)
	for _, offset := range offsets {
		if out.kind == typeOffsets64 {
			b = be.AppendUint64(b, uint64(newOffset(offset)))
		} else {
			b = be.AppendUint32(b, uint32(newOffset(offset)))
		}
	}
	out.payload = b
}

// retag changes the codec tag and name in a video sample description.
func retag(old []byte, tag string) []byte {
	b := append([]byte{}, old...)
	copy(b[tableStart+fourCCOffset:], tag)
	if name := tableStart + compressorNameOffset; tag == TagProResRAW && len(b) >= name+compressorNameSize {
		clear(b[name : name+compressorNameSize])
		b[name] = byte(len(proResRAWName))
		copy(b[name+1:], proResRAWName)
	}
	return b
}
