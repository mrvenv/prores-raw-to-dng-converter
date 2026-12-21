package mov

import (
	"encoding/binary"
	"fmt"
	"math"
	"sort"
)

// timeRun is a run of samples of one length; sample and time are where it
// starts.
type timeRun struct{ sample, time, count, length int64 }

// cutTrack is a track of which a Cutter keeps the samples from up to to.
type cutTrack struct {
	source    *atom
	timeScale int64
	runs      []timeRun
	// uniform is the size of every sample, or 0 if sizes has them.
	uniform  int64
	sizes    []int
	chunks   []int64
	perChunk []int
	from, to int64
	// keptFrom and keptTo are when the part starts and ends, which may be
	// within a sample.
	keptFrom, keptTo int64

	// offsets and counts are the chunks written.
	offsets []int64
	counts  []int
}

// piece is a run of samples that lies in one place of the source.
type piece struct {
	track        *cutTrack
	offset, size int64
	samples      int64
	seconds      float64 // after the start of the part
	first        bool
}

func readCutTrack(source *atom) (*cutTrack, error) {
	t := &cutTrack{source: source}
	stbl := sampleTable(source)
	header := source.child(typeMedia).child(typeMediaHeader)
	if stbl == nil || header == nil || timeScaleOf(header.payload) <= 0 {
		return nil, fmt.Errorf("%w: a track without times", ErrUnsupported)
	}
	t.timeScale = timeScaleOf(header.payload)
	if err := t.readRuns(stbl.child(typeTimes)); err != nil {
		return nil, err
	}
	if err := t.readSampleSizes(stbl); err != nil {
		return nil, err
	}
	var err error
	if t.chunks, err = readOffsets(stbl); err != nil {
		return nil, err
	}
	if t.perChunk, err = samplesPerChunk(stbl.child(typeChunkMap), len(t.chunks)); err != nil {
		return nil, err
	}
	return t, t.checkEdits()
}

func (t *cutTrack) readRuns(times *atom) error {
	b, err := table(times, timesEntrySize)
	if err != nil {
		return err
	}
	var sample, time int64
	for ; len(b) > 0; b = b[timesEntrySize:] {
		r := timeRun{sample, time, int64(binary.BigEndian.Uint32(b)), int64(binary.BigEndian.Uint32(b[4:]))}
		t.runs = append(t.runs, r)
		sample, time = sample+r.count, time+r.count*r.length
	}
	return nil
}

// readSampleSizes does not list the sizes of sound: hours of it have hundreds
// of millions of samples.
func (t *cutTrack) readSampleSizes(stbl *atom) error {
	sizes := stbl.child(typeSizes)
	if sizes == nil || len(sizes.payload) < sampleSizesOffset {
		return fmt.Errorf("%w: a track without sample sizes", ErrUnsupported)
	}
	if t.uniform = int64(binary.BigEndian.Uint32(sizes.payload[uniformSizeOffset:])); t.uniform == 0 {
		var err error
		t.sizes, err = readSizes(sizes)
		return err
	}
	if t.handler() != soundHandler {
		return nil
	}
	size, err := pcmFrameSize(t.description())
	if size > 0 {
		t.uniform = size // the table may count bytes per channel, or 1
	}
	return err
}

// description is the first sample description.
func (t *cutTrack) description() []byte {
	d := sampleTable(t.source).child(typeDescription)
	if d == nil || len(d.payload) < tableStart {
		return nil
	}
	return d.payload[tableStart:]
}

// handler says what kind of media the track has.
func (t *cutTrack) handler() string {
	const at = 8 // after version, flags and the component type
	h := t.source.child(typeMedia).child("hdlr")
	if h == nil || len(h.payload) < at+fourCCSize {
		return ""
	}
	return string(h.payload[at : at+fourCCSize])
}

// pcmFrameSize is what one sample of every channel takes, or 0 if the
// description is too short to say.
func pcmFrameSize(d []byte) (int64, error) {
	be := binary.BigEndian
	at := func(offset int) int64 { return int64(be.Uint32(d[offset:])) }
	if len(d) < soundPacketV1 {
		return 0, nil
	}
	perPacket, size := int64(1), int64(be.Uint16(d[soundChannels:]))*int64(be.Uint16(d[soundBits:]))/bitsPerByte
	switch version := be.Uint16(d[soundVersionOffset:]); {
	case version == 1 && len(d) >= soundFrameBytesV1+4:
		perPacket, size = at(soundPacketV1), at(soundFrameBytesV1)
	case version == 2 && len(d) >= soundPacketV2+8:
		size, perPacket = at(soundPacketV2), at(soundPacketV2+4)
	}
	if perPacket != 1 {
		return 0, fmt.Errorf("%w: compressed sound without a table of sizes", ErrUnsupported)
	}
	return size, nil
}

// checkEdits refuses tracks that do not simply play from their start.
func (t *cutTrack) checkEdits() error {
	edits := t.source.child(typeEdits)
	if edits == nil {
		return nil
	}
	list, err := parseAtom(edits.payload)
	if err != nil {
		return err
	}
	const entry32, entry64 = 12, 20
	entrySize, start := entry32, 4
	if isVersion64(list.payload) {
		entrySize, start = entry64, 8
	}
	entries, err := table(list, entrySize)
	if list.kind != typeEditList || err != nil {
		return fmt.Errorf("%w: a damaged edit list", ErrUnsupported)
	}
	for _, b := range entries[min(start, len(entries)):min(2*start, len(entries))] {
		if b != 0 {
			return fmt.Errorf("%w: a track that does not start with its first sample", ErrUnsupported)
		}
	}
	if len(entries) > entrySize {
		return fmt.Errorf("%w: an edited track", ErrUnsupported)
	}
	return nil
}

// timeOf is when a sample starts, in units of the track.
func (t *cutTrack) timeOf(sample int64) int64 {
	i := sort.Search(len(t.runs), func(i int) bool { return t.runs[i].sample > sample }) - 1
	if i < 0 {
		return 0
	}
	r := t.runs[i]
	return r.time + min(sample-r.sample, r.count)*r.length
}

// sampleAt is the sample that plays at time, or how many there are if it is
// past the end.
func (t *cutTrack) sampleAt(time int64) int64 {
	i := sort.Search(len(t.runs), func(i int) bool { return t.runs[i].time > time }) - 1
	if i < 0 {
		return 0
	}
	r := t.runs[i]
	if r.length == 0 {
		return r.sample
	}
	return r.sample + min((time-r.time)/r.length, r.count)
}

// keep picks the samples that play from start up to end.
func (t *cutTrack) keep(start, end int64) {
	t.keptFrom, t.keptTo = start, end
	if len(t.runs) == 0 {
		return
	}
	t.from, t.to = t.sampleAt(start), t.sampleAt(end)
	if t.timeOf(t.to) < end {
		last := t.runs[len(t.runs)-1]
		t.to = min(t.to+1, last.sample+last.count)
	}
}

// toScale converts a time of t to another scale, to the nearest unit.
func (t *cutTrack) toScale(time, scale int64) int64 {
	return int64(math.Round(float64(time) * float64(scale) / float64(t.timeScale)))
}

func (t *cutTrack) seconds(time int64) float64 { return float64(time) / float64(t.timeScale) }

// lasts is how long the part is in units of scale.
func (t *cutTrack) lasts(scale int64) int64 {
	return t.toScale(t.shown(t.from, t.to-t.from), scale)
}

// pieces are where the kept samples lie.
func (t *cutTrack) pieces() []piece {
	var out []piece
	sample := int64(0)
	for i, offset := range t.chunks {
		count := int64(t.perChunk[i])
		from, to := max(sample, t.from), min(sample+count, t.to)
		if from < to {
			out = append(out, piece{
				track: t, offset: offset + t.bytes(sample, from), size: t.bytes(from, to), samples: to - from,
				seconds: t.seconds(t.timeOf(from) - t.timeOf(t.from)), first: from == t.from,
			})
		}
		sample += count
	}
	return out
}

// bytes is what the samples from up to to take.
func (t *cutTrack) bytes(from, to int64) int64 {
	if t.uniform > 0 {
		return (to - from) * t.uniform
	}
	var sum int64
	for _, size := range t.sizes[min(from, int64(len(t.sizes))):min(to, int64(len(t.sizes)))] {
		sum += int64(size)
	}
	return sum
}

// sizeTable is that of the kept samples. A uniform size stays as it was
// written, whatever it counts.
func (t *cutTrack) sizeTable() []byte {
	if t.uniform > 0 {
		old := sampleTable(t.source).child(typeSizes).payload
		uniform := int(binary.BigEndian.Uint32(old[uniformSizeOffset:]))
		return u32(0, uniform, int(t.to-t.from))
	}
	kept := t.sizes[t.from:t.to]
	return append(u32(0, 0, len(kept)), u32(kept...)...)
}

// shown is how long count samples from the given one play within the part.
func (t *cutTrack) shown(sample, count int64) int64 {
	return min(t.timeOf(sample+count), t.keptTo) - max(t.timeOf(sample), t.keptFrom)
}

// timeTable is that of the kept samples. The first and the last are shorter
// if the part starts or ends within them, as it does within the one sample of
// a timecode track.
func (t *cutTrack) timeTable() *atom {
	var counts, lengths []int
	add := func(count, length int64) {
		if count <= 0 {
			return
		}
		if n := len(counts); n > 0 && lengths[n-1] == int(length) {
			counts[n-1] += int(count)
			return
		}
		counts, lengths = append(counts, int(count)), append(lengths, int(length))
	}
	add(1, t.shown(t.from, 1))
	for _, r := range t.runs {
		add(min(r.sample+r.count, t.to-1)-max(r.sample, t.from+1), r.length)
	}
	if t.to-t.from > 1 {
		add(1, t.shown(t.to-1, 1))
	}
	entries := u32(0, len(counts))
	for i := range counts {
		entries = append(entries, u32(counts[i], lengths[i])...)
	}
	return leaf(typeTimes, entries)
}

func (t *cutTrack) isTimecode() bool { return sampleTag(t.source) == timecodeEntry }

// laterTimecode is the frame number at the start of the part, given that of
// the sample it falls into.
func (t *cutTrack) laterTimecode(number uint32) uint32 {
	d := t.description()
	if len(d) < timecodeMinSize {
		return number
	}
	be := binary.BigEndian
	frameTime, perSecond := int64(be.Uint32(d[timecodeFrameTime:])), int64(d[timecodePerSecond])
	if frameTime <= 0 {
		return number
	}
	later := int64(number) + (t.keptFrom-t.timeOf(t.from)+frameTime/2)/frameTime
	flags := be.Uint32(d[timecodeFlags:])
	if flags&timecode24Hour == 0 || perSecond == 0 {
		return uint32(later)
	}
	return uint32(later % framesPerDay(perSecond, flags&timecodeDrop != 0))
}

// framesPerDay is where a 24-hour timecode starts over. Drop-frame counting
// leaves out 2 numbers of 30 in every minute but each tenth one.
func framesPerDay(perSecond int64, drop bool) int64 {
	const secondsPerDay, droppedMinutes, droppedPer30 = 24 * 60 * 60, 24 * 60 * 9 / 10, 2
	day := perSecond * secondsPerDay
	if drop {
		day -= perSecond / 30 * droppedPer30 * droppedMinutes
	}
	return day
}
