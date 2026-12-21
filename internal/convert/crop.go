package convert

import (
	"fmt"
	"image"
	"strconv"
	"strings"

	"rawconv/internal/prr"
)

// Crop is a part of the picture to keep: an aspect ratio around the middle or
// a rectangle. The zero Crop keeps all of it. It is cut along the tiles of
// ProRes RAW, so that nothing is encoded again.
type Crop struct {
	name   string
	aspect float64
	rect   image.Rectangle
}

// Crops are the aspect ratios to offer.
var Crops = []Crop{
	{name: "16:9", aspect: 16.0 / 9}, {name: "17:9", aspect: 256.0 / 135}, {name: "1.85:1", aspect: 1.85}, {name: "2:1", aspect: 2},
	{name: "2.39:1", aspect: 2.39}, {name: "4:3", aspect: 4.0 / 3}, {name: "1:1", aspect: 1}, {name: "9:16", aspect: 9.0 / 16},
}

// cropRectFormat writes a rectangle as size and corner.
const cropRectFormat = "%dx%d+%d+%d"

// ParseCrop reads an aspect ratio such as "16:9" or a rectangle such as
// "3840x2160+256+16": width, height, and the corner's distance from the left and
// top.
func ParseCrop(s string) (Crop, error) {
	for _, c := range Crops {
		if c.name == s {
			return c, nil
		}
	}
	var w, h, x, y int
	if n, err := fmt.Sscanf(s, cropRectFormat, &w, &h, &x, &y); err == nil && n == 4 && w > 0 && h > 0 && x >= 0 && y >= 0 {
		c := Crop{rect: image.Rect(x, y, x+w, y+h)}
		if c.String() == s {
			return c, nil
		}
	}
	across, down, ok := strings.Cut(s, ratioSeparator)
	a, errA := strconv.ParseFloat(across, 64)
	b, errB := strconv.ParseFloat(down, 64)
	const narrowest, widest = 0.1, 10
	if !ok || errA != nil || errB != nil || !(a > 0 && b > 0 && a/b >= narrowest && a/b <= widest) {
		return Crop{}, fmt.Errorf("%q is not a crop such as 16:9 or 3840x2160+256+16", s)
	}
	return Crop{name: s, aspect: a / b}, nil
}

// IsSet reports whether c leaves anything out.
func (c Crop) IsSet() bool { return c != Crop{} }

// String is c as ParseCrop reads it, or "".
func (c Crop) String() string {
	if c.rect.Empty() {
		return c.name
	}
	return fmt.Sprintf(cropRectFormat, c.rect.Dx(), c.rect.Dy(), c.rect.Min.X, c.rect.Min.Y)
}

// In is what c keeps of a frame with header h: the nearest its tiles allow to
// an aspect ratio. A rectangle has to follow the tiles itself.
func (c Crop) In(h prr.Header) (image.Rectangle, error) {
	switch {
	case !c.IsSet():
		return h.Bounds(), nil
	case c.aspect > 0:
		seen := h.Visible()
		w, tall := c.cut(float64(seen.Dx()), float64(seen.Dy()))
		return h.CropAround(w, tall), nil
	}
	if !c.rect.In(h.Bounds()) || !h.CanCrop(c.rect) {
		nearest := h.CropAround(float64(c.rect.Dx()), float64(c.rect.Dy()))
		return image.Rectangle{}, fmt.Errorf("a crop to %v does not follow the tiles of this %dx%d clip; %v does", c, h.Width, h.Height, Crop{rect: nearest})
	}
	return c.rect, nil
}

// cut is the largest size of the aspect ratio inside w by h.
func (c Crop) cut(w, h float64) (float64, float64) {
	if w > h*c.aspect {
		return h * c.aspect, h
	}
	return w, w / c.aspect
}

// part is about how much of a picture of w by h pixels c keeps, 0..1.
func (c Crop) part(w, h int) float64 {
	area := float64(w) * float64(h)
	switch {
	case !c.IsSet() || area <= 0:
		return 1
	case c.aspect > 0:
		cw, ch := c.cut(float64(w), float64(h))
		return cw * ch / area
	default:
		return min(float64(c.rect.Dx())*float64(c.rect.Dy())/area, 1)
	}
}

// cropSensels moves the part r of a frame width sensels wide to the start of
// its buffer, and returns that part.
func cropSensels(buf []byte, width int, r image.Rectangle) []byte {
	row := r.Dx() * bytesPerSensel
	for y := range r.Dy() {
		from := ((r.Min.Y+y)*width + r.Min.X) * bytesPerSensel
		copy(buf[y*row:(y+1)*row], buf[from:from+row])
	}
	return buf[:r.Dy()*row]
}
