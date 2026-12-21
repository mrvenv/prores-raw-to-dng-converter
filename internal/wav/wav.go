// Package wav reads PCM WAV files, such as the audio next to CinemaDNG frames.
package wav

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
)

// Fields of a WAV file (Microsoft "Multimedia Programming Interface",
// RIFF WAVE, and WAVEFORMATEXTENSIBLE).
const (
	riffHeaderSize   = 12
	chunkHeaderSize  = 8
	formatSize       = 16
	extensibleSize   = 40
	subFormatOffset  = 24
	formatPCM        = 1
	formatExtensible = 0xfffe
	bitsPerByte      = 8
)

// File is an open WAV file; reading it gives its samples, little-endian and
// interleaved.
type File struct {
	io.Reader
	Channels, SampleRate, BitsPerSample int
	file                                *os.File
}

// Open opens the PCM file at path.
func Open(path string) (*File, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open audio: %w", err)
	}
	w := &File{file: f}
	if err := w.readHeader(); err != nil {
		_ = f.Close() // only read; the header's error is the one to report
		return nil, fmt.Errorf("audio %s: %w", path, err)
	}
	return w, nil
}

// Close closes the file.
func (w *File) Close() error { return w.file.Close() }

// FrameSize is the size of one sample of every channel.
func (w *File) FrameSize() int { return w.Channels * w.BitsPerSample / bitsPerByte }

// Skip leaves out the next n samples of every channel, or all that are left.
func (w *File) Skip(n int64) error {
	_, err := io.CopyN(io.Discard, w, n*int64(w.FrameSize()))
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

func (w *File) readHeader() error {
	head := make([]byte, riffHeaderSize)
	if _, err := io.ReadFull(w.file, head); err != nil {
		return err
	}
	if string(head[:4]) != "RIFF" || string(head[8:]) != "WAVE" {
		return errors.New("not a WAV file")
	}
	for {
		chunk := make([]byte, chunkHeaderSize)
		if _, err := io.ReadFull(w.file, chunk); err != nil {
			return fmt.Errorf("no samples: %w", err)
		}
		size := int64(binary.LittleEndian.Uint32(chunk[4:]))
		switch string(chunk[:4]) {
		case "fmt ":
			if err := w.readFormat(size); err != nil {
				return err
			}
			size = 0 // read already
		case "data":
			if w.FrameSize() == 0 {
				return errors.New("the samples have no format")
			}
			w.Reader = io.LimitReader(w.file, size)
			return nil
		}
		// Chunks are padded to an even size.
		if _, err := w.file.Seek(size+size%2, io.SeekCurrent); err != nil {
			return err
		}
	}
}

func (w *File) readFormat(size int64) error {
	if size < formatSize || size > extensibleSize {
		return fmt.Errorf("a format of %d bytes is not supported", size)
	}
	b := make([]byte, size+size%2)
	if _, err := io.ReadFull(w.file, b); err != nil {
		return err
	}
	le := binary.LittleEndian
	format := le.Uint16(b)
	if format == formatExtensible && size == extensibleSize {
		format = le.Uint16(b[subFormatOffset:])
	}
	w.Channels, w.SampleRate, w.BitsPerSample = int(le.Uint16(b[2:])), int(le.Uint32(b[4:])), int(le.Uint16(b[14:]))
	if format != formatPCM || w.SampleRate == 0 {
		return errors.New("not PCM")
	}
	return nil
}
