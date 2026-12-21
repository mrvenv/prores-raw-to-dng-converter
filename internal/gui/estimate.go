package gui

import (
	"context"
	"fmt"
	"path/filepath"

	"fyne.io/fyne/v2"

	"rawconv/internal/convert"
	"rawconv/internal/media"
	"rawconv/internal/transrate"
)

// dngSetting is the chosen one. Call it on the UI thread.
func (u *ui) dngSetting() dngSetting {
	return dngSetting{compressionByLabel(u.compression.Selected), u.keepTexture.percent(), u.noiseAware.percent()}
}

// clipSize is the expected size of c in the chosen format, or 0 while it is
// not known. Call it on the UI thread, holding u.mu.
func (u *ui) clipSize(c *clip) int64 {
	if c.probe == nil {
		return 0
	}
	opt := convert.Options{Range: c.part, Crop: u.selectedCrop()}
	if u.selectedFormat() == convert.FormatProResRAW {
		target, err := transrate.ParseTarget(u.target.Text)
		if err != nil {
			return 0 // still being typed; run explains it
		}
		opt.Target = target
		return convert.EstimateProResRAW(*c.probe, c.sourceSize, opt)
	}
	frameBytes := c.frameBytes[u.dngSetting()]
	if frameBytes == 0 {
		return 0
	}
	return convert.EstimateSize(*c.probe, frameBytes, opt)
}

// isMeasuring reports whether the size of c is being measured. Call it on
// the UI thread, holding u.mu.
func (u *ui) isMeasuring(c *clip) bool {
	_, tried := c.frameBytes[u.dngSetting()]
	return c.convertible(convert.FormatCinemaDNG) && !tried && u.selectedFormat() == convert.FormatCinemaDNG
}

// updateEstimate shows the expected size of every clip and of the whole
// list in the chosen format. Call it on the UI thread.
func (u *ui) updateEstimate() {
	var source, total int64
	known, unknown := 0, 0
	measuring := false
	u.mu.Lock()
	for _, c := range u.clips {
		size := u.clipSize(c)
		if size == 0 {
			unknown++
			measuring = measuring || u.isMeasuring(c)
			continue
		}
		known++
		source += c.sourceSize
		total += size
	}
	u.mu.Unlock()
	u.list.Refresh()
	switch {
	case known > 0:
		u.showEstimate(estimateText(source, total, known, unknown))
	case measuring:
		u.showEstimate(estimateMeasuring)
	default:
		u.showEstimate("")
	}
}

// showEstimate shows text and makes room for it.
func (u *ui) showEstimate(text string) {
	u.estimate.SetText(text)
	u.settings.Refresh()
}

// estimateText describes the size of the known clips together.
func estimateText(source, total int64, known, unknown int) string {
	noun := clipsWord
	if known == 1 {
		noun = clipWord
	}
	text := fmt.Sprintf(estimateFormat, convert.FormatSize(source), convert.FormatSize(total), known, noun)
	if unknown > 0 {
		text += fmt.Sprintf(unmeasuredFormat, unknown)
	}
	return text
}

// measureSizes compresses the first frame of every clip with the chosen
// settings, in the background, for the size estimate: how far a clip can
// be compressed depends on its noise. It replaces the run before it and
// leaves the processor to a running conversion. Call it on the UI thread.
func (u *ui) measureSizes() {
	if u.stopMeasuring != nil {
		u.stopMeasuring()
		u.stopMeasuring = nil
	}
	if u.busy || u.toolErr != nil || u.tools.FFmpeg == "" || u.selectedFormat() == convert.FormatProResRAW {
		return
	}
	setting := u.dngSetting()
	u.mu.Lock()
	var todo []*clip
	for _, c := range u.clips {
		if _, tried := c.frameBytes[setting]; c.convertible(convert.FormatCinemaDNG) && !tried {
			todo = append(todo, c)
		}
	}
	u.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	u.stopMeasuring = cancel
	src := u.source()
	go func() {
		defer cancel()
		u.measuring.Lock()
		defer u.measuring.Unlock()
		for _, c := range todo {
			frameBytes, err := measureFrame(ctx, src, c.path, setting)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				u.logf(probeErrorFormat, filepath.Base(c.path), err)
			}
			u.mu.Lock()
			if c.frameBytes == nil {
				c.frameBytes = map[dngSetting]int64{}
			}
			c.frameBytes[setting] = frameBytes
			u.mu.Unlock()
			fyne.Do(u.updateEstimate)
		}
	}()
}

// measureFrame is the size of the first frame of the clip at path.
func measureFrame(ctx context.Context, src media.Source, path string, s dngSetting) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	p, err := convert.LoadPreview(ctx, src, path)
	if err != nil {
		return 0, err
	}
	return p.FrameBytes(s.options())
}
