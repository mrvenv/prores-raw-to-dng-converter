package noise

import (
	"encoding/binary"
	"math"
	"math/rand/v2"
	"testing"
)

const (
	testBlack = 256
	testWhite = 60000
)

// noisyRamp is a picture that gets brighter to the right, with noise n.
func noisyRamp(n Model) Picture {
	const width, height, brightest = 1024, 512, 30000
	random := rand.New(rand.NewPCG(1, 2))
	s := Picture{Width: width, Height: height, BlackLevel: testBlack, WhiteLevel: testWhite}
	for range height {
		for x := range width {
			signal := brightest * math.Pow(float64(x)/width, 3)
			v := testBlack + signal + random.NormFloat64()*math.Sqrt(n.Gain*signal+n.Floor)
			s.Data = binary.LittleEndian.AppendUint16(s.Data, uint16(math.Round(max(v, 0))))
		}
	}
	return s
}

func TestMeasure(t *testing.T) {
	const tolerance = 0.15
	want := Model{Gain: 4, Floor: 900}
	got := Measure(noisyRamp(want))
	if math.Abs(got.Gain/want.Gain-1) > tolerance || math.Abs(got.Floor/want.Floor-1) > tolerance {
		t.Errorf("measured %+v, want %+v", got, want)
	}
}

func TestMeasureNeedsUnclippedPicture(t *testing.T) {
	s := Picture{Width: 512, Height: 512, BlackLevel: testBlack, WhiteLevel: testWhite}
	for range s.Width * s.Height {
		s.Data = binary.LittleEndian.AppendUint16(s.Data, testWhite)
	}
	if n := Measure(s); n.IsKnown() {
		t.Errorf("measured %+v in a clipped picture", n)
	}
	if n := Measure(Picture{Width: 2, Height: 2, Data: make([]byte, 8)}); n.IsKnown() {
		t.Errorf("measured %+v in a tiny picture", n)
	}
}
