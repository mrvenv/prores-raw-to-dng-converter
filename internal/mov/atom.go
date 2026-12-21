package mov

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
)

// Atom header sizes (QuickTime File Format, "Atoms").
const (
	atomHeaderSize     = 8
	longAtomHeaderSize = 16
	fourCCOffset       = 4
	fourCCSize         = 4
	// Special values of the 32-bit size field.
	sizeToEnd = 0
	sizeLong  = 1
)

// Atom types this package looks into.
const (
	typeMovie       = "moov"
	typeMediaData   = "mdat"
	typeFragment    = "moof"
	typeTrack       = "trak"
	typeMedia       = "mdia"
	typeMediaInfo   = "minf"
	typeSampleTable = "stbl"
	typeDescription = "stsd"
	typeChunkMap    = "stsc"
	typeSizes       = "stsz"
	typeOffsets32   = "stco"
	typeOffsets64   = "co64"
	typeDataInfo    = "dinf"
	typeDataRefs    = "dref"
)

// containers are the atoms on the way to a sample table; all others are
// kept as they are.
var containers = map[string]bool{
	typeMovie: true, typeTrack: true, typeMedia: true, typeMediaInfo: true, typeSampleTable: true, typeDataInfo: true,
}

var errTruncated = errors.New("mov: file is cut short")

// atom is an atom held in memory: a container has children, any other a
// payload.
type atom struct {
	kind     string
	payload  []byte
	children []*atom
	// trailer is what follows the children: QuickTime may end a container
	// with a 32-bit zero.
	trailer []byte
}

// parseAtom parses the atom that b holds, header included.
func parseAtom(b []byte) (*atom, error) {
	kind, header, size, err := atomHeader(b, int64(len(b)))
	if err != nil {
		return nil, err
	}
	a := &atom{kind: kind}
	body := b[header:size]
	if !containers[kind] {
		a.payload = body
		return a, nil
	}
	for len(body) >= atomHeaderSize {
		_, _, size, err := atomHeader(body, int64(len(body)))
		if err != nil {
			return nil, err
		}
		child, err := parseAtom(body[:size])
		if err != nil {
			return nil, err
		}
		a.children = append(a.children, child)
		body = body[size:]
	}
	a.trailer = body
	return a, nil
}

// atomHeader reads the header at the start of b; left is how many bytes
// there are from there to the end of what holds the atom.
func atomHeader(b []byte, left int64) (kind string, header, size int64, err error) {
	if len(b) < atomHeaderSize {
		return "", 0, 0, errTruncated
	}
	kind = string(b[fourCCOffset:atomHeaderSize])
	header, size = atomHeaderSize, int64(binary.BigEndian.Uint32(b))
	switch size {
	case sizeToEnd:
		size = left
	case sizeLong:
		if len(b) < longAtomHeaderSize {
			return "", 0, 0, errTruncated
		}
		header, size = longAtomHeaderSize, int64(binary.BigEndian.Uint64(b[atomHeaderSize:]))
	}
	if size < header || size > left {
		return "", 0, 0, fmt.Errorf("mov: atom %q has a bad size %d", kind, size)
	}
	return kind, header, size, nil
}

// child is the first child of the given kind, or nil. It works on nil.
func (a *atom) child(kind string) *atom {
	if a == nil {
		return nil
	}
	for _, c := range a.children {
		if c.kind == kind {
			return c
		}
	}
	return nil
}

func (a *atom) size() int64 {
	size := int64(atomHeaderSize + len(a.payload) + len(a.trailer))
	for _, c := range a.children {
		size += c.size()
	}
	return size
}

func (a *atom) appendTo(b []byte) []byte {
	b = binary.BigEndian.AppendUint32(b, uint32(a.size()))
	b = append(b, a.kind...)
	b = append(b, a.payload...)
	for _, c := range a.children {
		b = c.appendTo(b)
	}
	return append(b, a.trailer...)
}

// topAtom is where an atom of the file's top level lies.
type topAtom struct {
	kind         string
	start        int64
	header, size int64
}

func (t topAtom) end() int64 { return t.start + t.size }

// readTopLevel lists the atoms of a file of size bytes.
func readTopLevel(r io.ReaderAt, size int64) ([]topAtom, error) {
	var atoms []topAtom
	for pos := int64(0); pos < size; {
		b := make([]byte, min(longAtomHeaderSize, size-pos))
		if err := readAt(r, b, pos); err != nil {
			return nil, err
		}
		kind, header, length, err := atomHeader(b, size-pos)
		if err != nil {
			return nil, err
		}
		atoms = append(atoms, topAtom{kind, pos, header, length})
		pos += length
	}
	return atoms, nil
}

// readAt fills b. ReaderAt may report io.EOF along with the last bytes.
func readAt(r io.ReaderAt, b []byte, pos int64) error {
	if n, err := r.ReadAt(b, pos); n < len(b) {
		return fmt.Errorf("mov: reading at %d: %w", pos, err)
	}
	return nil
}

// Full atoms start with a version and flags; tables follow with a count.
const (
	versionSize = 4
	countSize   = 4
	tableStart  = versionSize + countSize
)

// table is the entries of a payload that holds version, count and count
// entries of entrySize bytes.
func table(a *atom, entrySize int) ([]byte, error) {
	if a == nil || len(a.payload) < tableStart {
		return nil, errTruncated
	}
	count := int64(binary.BigEndian.Uint32(a.payload[versionSize:]))
	entries := a.payload[tableStart:]
	if count*int64(entrySize) > int64(len(entries)) {
		return nil, errTruncated
	}
	return entries[:count*int64(entrySize)], nil
}

// needsLongOffsets reports whether an offset up to end does not fit stco.
func needsLongOffsets(end int64) bool { return end > math.MaxUint32 }
