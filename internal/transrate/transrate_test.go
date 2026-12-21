package transrate

import (
	"bytes"
	"context"
	"testing"

	"rawconv/internal/testclip"
)

var frames = map[string]testclip.Frame{"v0 HQ": testclip.HQ, "v1 standard": testclip.Standard}

func TestPassthrough(t *testing.T) {
	for name, frame := range frames {
		p, err := CheckPassthrough(context.Background(), NewPool(4), testclip.Packet(frame))
		if err != nil || p.Tiles == 0 || p.SameBytes != p.Tiles {
			t.Errorf("%s: %+v, %v", name, p, err)
		}
	}
}

func TestFitMeetsBudget(t *testing.T) {
	ctx := context.Background()
	for name, frame := range frames {
		pkt := testclip.Packet(frame)
		var before float64
		for _, ratio := range []float64{1, 0.8, 0.6, 0.5} {
			budget := int(ratio * float64(len(pkt)))
			f, err := Analyze(ctx, NewPool(4), pkt, Goal{Budget: budget})
			if err != nil {
				t.Fatal(err)
			}
			c := f.Fit(budget)
			// A tile is 1% of so small a frame, so it cannot come much closer.
			if c.Size > budget || float64(c.Size) < 0.97*float64(budget) {
				t.Errorf("%s: %d bytes for a budget of %d", name, c.Size, budget)
			}
			if c.Distortion < before {
				t.Errorf("%s: a smaller frame lost less: %v after %v", name, c.Distortion, before)
			}
			before = c.Distortion
			out, err := f.Encode(ctx, NewPool(4), c)
			if err != nil || len(out) != c.Size {
				t.Errorf("%s: coded to %d bytes, not %d (%v)", name, len(out), c.Size, err)
			}
			if ratio == 1 && !bytes.Equal(out, pkt) {
				t.Errorf("%s: changed although it fits", name)
			}
			if _, err := CheckPassthrough(ctx, NewPool(4), out); err != nil {
				t.Errorf("%s: the result does not decode: %v", name, err)
			}
			again, err := Analyze(ctx, NewPool(1), pkt, Goal{Budget: budget})
			if err != nil {
				t.Fatal(err)
			}
			if same, err := again.Encode(ctx, NewPool(1), again.Fit(budget)); err != nil || !bytes.Equal(same, out) {
				t.Errorf("%s: the result depends on the number of workers (%v)", name, err)
			}
		}
	}
}

func TestFitImpossibleBudget(t *testing.T) {
	pkt := testclip.Packet(testclip.HQ)
	f, err := Analyze(context.Background(), NewPool(4), pkt, Goal{Budget: 1})
	if err != nil {
		t.Fatal(err)
	}
	if c := f.Fit(1); c.Size <= 1 || c.Size >= len(pkt)/2 {
		t.Errorf("got %d of %d bytes, want the smallest possible frame", c.Size, len(pkt))
	}
}

func TestRequantizeTieTakesSmallerLevel(t *testing.T) {
	r := newRequantizer(10, 20)
	for v, want := range map[int32]int32{0: 0, 1: 0, 2: 1, 3: 1, 4: 2, 1001: 500} {
		if got, _ := r.compute(v); got != want {
			t.Errorf("%d became %d, want %d", v, got, want)
		}
	}
}

func TestAnalyzeStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Analyze(ctx, NewPool(1), testclip.Packet(testclip.HQ), Goal{Budget: 1}); err == nil {
		t.Error("no error after cancelling")
	}
}

func TestParseTarget(t *testing.T) {
	for in, want := range map[string]string{
		"50%": "50%", " 33.5 % ": "33.5%", "7%": "7%", "100%": "100%",
		"30G": "30GB", "30 GB": "30GB", "1.5t": "1.5TB", "800m": "800MB", "standard": "standard", "Standard": "standard",
	} {
		if got, err := ParseTarget(in); err != nil || got.String() != want {
			t.Errorf("%q: %v, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "0%", "101%", "NaN%", "30", "-3G", "0G", "GB", "hq", "NaNG", "1e30T"} {
		if got, err := ParseTarget(in); err == nil {
			t.Errorf("%q was read as %v", in, got)
		}
	}
}

func TestVideoBudget(t *testing.T) {
	clip := Clip{Width: 1000, Height: 800, Frames: 10, FileBytes: 11e6, VideoBytes: 10e6}
	for in, want := range map[string]int64{
		"50%":      4.5e6, // half the file, less 1 MB of audio
		"100%":     10e6,
		"6M":       5e6,
		"50M":      10e6, // never more than the source
		"standard": 3.1e6,
	} {
		target, err := ParseTarget(in)
		if err != nil {
			t.Fatal(err)
		}
		if got := target.VideoBudget(clip); got != want {
			t.Errorf("%s: %d, want %d", in, got, want)
		}
	}
}

// What one frame overdraws the others make up for.
func TestBudgetCorrects(t *testing.T) {
	b := NewBudget(500, 1000)
	if got := b.Share(500); got != 250 {
		t.Errorf("first share %d", got)
	}
	b.Spend(500, 300)
	if got := b.Share(500); got != 200 {
		t.Errorf("last share %d", got)
	}
}
