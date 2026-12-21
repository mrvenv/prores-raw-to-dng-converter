// Package color turns the colour description of a ProRes RAW frame into the
// one of a DNG and back, and measures what a clip does not say.
package color

import (
	"math"

	"rawconv/internal/prr"
)

// Matrix is a 3 by 3 matrix, row by row.
type Matrix [9]float64

// singularDeterminant: matrices with a smaller determinant are treated as
// not invertible.
const singularDeterminant = 1e-12

var d65 = [3]float64{0.95047, 1.0, 1.08883}

// MulVec is the product a*v.
func (a Matrix) MulVec(v [3]float64) [3]float64 {
	return [3]float64{
		a[0]*v[0] + a[1]*v[1] + a[2]*v[2],
		a[3]*v[0] + a[4]*v[1] + a[5]*v[2],
		a[6]*v[0] + a[7]*v[1] + a[8]*v[2],
	}
}

// Mul is the matrix product a*b.
func (a Matrix) Mul(b Matrix) Matrix {
	var m Matrix
	for col := range 3 {
		for row, v := range a.MulVec([3]float64{b[col], b[3+col], b[6+col]}) {
			m[3*row+col] = v
		}
	}
	return m
}

// Inverse is the inverse of a, if it has one.
func (a Matrix) Inverse() (Matrix, bool) {
	det := a[0]*(a[4]*a[8]-a[5]*a[7]) - a[1]*(a[3]*a[8]-a[5]*a[6]) + a[2]*(a[3]*a[7]-a[4]*a[6])
	if math.Abs(det) < singularDeterminant || math.IsNaN(det) {
		return Matrix{}, false
	}
	inv := Matrix{
		a[4]*a[8] - a[5]*a[7], a[2]*a[7] - a[1]*a[8], a[1]*a[5] - a[2]*a[4],
		a[5]*a[6] - a[3]*a[8], a[0]*a[8] - a[2]*a[6], a[2]*a[3] - a[0]*a[5],
		a[3]*a[7] - a[4]*a[6], a[1]*a[6] - a[0]*a[7], a[0]*a[4] - a[1]*a[3],
	}
	for i := range inv {
		inv[i] /= det
	}
	return inv, true
}

// chromaDist is the distance between the xy chromaticities of two XYZ values.
func chromaDist(a, b [3]float64) float64 {
	sa, sb := a[0]+a[1]+a[2], b[0]+b[1]+b[2]
	if sa == 0 || sb == 0 {
		return math.Inf(1)
	}
	return math.Hypot(a[0]/sa-b[0]/sb, a[1]/sa-b[1]/sb)
}

// Info is the DNG colour description derived from a ProRes RAW header.
type Info struct {
	ColorMatrix1     [9]float64 // XYZ -> camera
	AsShotNeutral    [3]float64
	BaselineExposure float64 // stops; log2 of the ProRes RAW gain, as Apple applies it
	PostWB           bool    // header matrix applies to white-balanced RGB
	Fallback         bool    // header matrix unusable, sRGB used instead
	AutoWB           bool    // header had no white balance; measured from pixels
	AutoExposure     bool    // header had no gain; exposure measured from pixels
}

// SRGBFromXYZ takes XYZ (D65) to linear sRGB. It is also used if the header matrix is singular.
var SRGBFromXYZ = Matrix{3.2406, -1.5372, -0.4986, -0.9689, 1.8758, 0.0415, 0.0557, -0.2040, 1.0570}

// FromHeader derives DNG colour tags. ProRes RAW provides a
// camera->XYZ(D65) matrix; whether it expects white-balanced input is
// detected by checking which interpretation maps a neutral to D65 white.
// White balance or exposure missing from the header comes from auto when
// it measured them; otherwise white balance is left neutral and exposure 0.
func FromHeader(h prr.Header, auto Auto) Info {
	var ci Info
	wbR, wbB := h.WBRed, h.WBBlue
	if !IsFactor(wbR) || !IsFactor(wbB) {
		wbR, wbB = 1, 1
		if auto.HasWB {
			wbR, wbB, ci.AutoWB = auto.WBRed, auto.WBBlue, true
		}
	}
	ci.AsShotNeutral = [3]float64{1 / wbR, 1, 1 / wbB}
	switch {
	case IsFactor(h.Gain):
		ci.BaselineExposure = math.Log2(h.Gain)
	case auto.HasExposure:
		ci.BaselineExposure, ci.AutoExposure = auto.Exposure, true
	}

	m := Matrix(h.ColorMatrix)
	cm, ok := m.Inverse()
	if !ok {
		ci.Fallback = true
		cm = SRGBFromXYZ
	} else {
		ci.PostWB = chromaDist(m.MulVec([3]float64{1, 1, 1}), d65) <
			chromaDist(m.MulVec(ci.AsShotNeutral), d65)
	}
	if ci.PostWB || ci.Fallback {
		// XYZ -> white-balanced camera, then undo WB to get raw camera space.
		for c := 0; c < 3; c++ {
			cm[c] /= wbR
			cm[6+c] /= wbB
		}
	}
	// DNG convention: normalise so the illuminant white has max channel 1.
	w := cm.MulVec(d65)
	if mx := math.Max(w[0], math.Max(w[1], w[2])); mx > 0 {
		for i := range cm {
			cm[i] /= mx
		}
	}
	ci.ColorMatrix1 = cm
	return ci
}
