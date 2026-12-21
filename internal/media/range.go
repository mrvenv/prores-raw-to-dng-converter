package media

// Range is a part of a clip in frames. The zero Range is the whole clip.
type Range struct {
	// First is how many frames are left out before it, Count how many it
	// has; 0 is all that follow.
	First, Count int
}

// IsWhole reports whether r leaves nothing out.
func (r Range) IsWhole() bool { return r == Range{} }

// Of is r within a clip of total frames, or as it is if that is not known (0).
// A range of everything becomes the zero one, and one past the end has no
// frames: ok is false.
func (r Range) Of(total int) (part Range, ok bool) {
	if r.First < 0 || r.Count < 0 || total > 0 && r.First >= total {
		return Range{}, false
	}
	if total > 0 && (r.Count == 0 || r.Count > total-r.First) {
		r.Count = total - r.First
	}
	if r.First == 0 && r.Count == total {
		r.Count = 0
	}
	return r, true
}

// Frames is how many of a clip's total frames r has.
func (r Range) Frames(total int) int {
	left := max(total-r.First, 0)
	if r.Count > 0 && (r.Count < left || total == 0) {
		return r.Count
	}
	return left
}
