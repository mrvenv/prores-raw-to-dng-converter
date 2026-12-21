package gui

import (
	"slices"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"rawconv/internal/convert"
	"rawconv/internal/dng"
	"rawconv/internal/transrate"
)

// build lays out the window: the support strip on top, clips on the left, the preview in the middle,
// settings on the right, progress and log at the bottom.
func (u *ui) build() {
	u.preview = newPreviewPane(u)
	u.list = u.newClipList()
	u.hint = widget.NewLabel(dropHint)
	u.hint.Alignment = fyne.TextAlignCenter
	u.estimate = widget.NewLabel("")

	prefs := u.app.Preferences()
	settings := u.buildSettings()
	u.listSplit = newKeptSplit(container.NewHSplit(u.buildClips(), container.NewStack(u.preview.content, container.NewCenter(u.hint))),
		false, prefs.FloatWithFallback(prefListWidth, listWidth))
	middle := container.NewBorder(nil, nil, nil, container.NewHBox(widget.NewSeparator(), settings), u.listSplit.content())
	u.logSplit = newKeptSplit(container.NewVSplit(middle, u.buildProgress()),
		true, prefs.FloatWithFallback(prefLogHeight, logHeight))
	u.win.SetContent(container.New(resizeHook(u.fitPicker),
		container.NewBorder(container.NewVBox(u.supportStrip(), widget.NewSeparator()), nil, nil, nil, u.logSplit.content())))
	u.addStatisticsMenu()
	u.win.Canvas().SetOnTypedKey(func(e *fyne.KeyEvent) { u.preview.timeline.typed(e) })

	u.win.SetOnDropped(func(_ fyne.Position, uris []fyne.URI) {
		if u.busy {
			return
		}
		for _, uri := range uris {
			u.addPath(uri.Path())
		}
		u.clipsAdded()
	})
}

// saveLayout remembers the sizes the user gave the list and the log.
func (u *ui) saveLayout() {
	prefs := u.app.Preferences()
	prefs.SetFloat(prefListWidth, u.listSplit.size())
	prefs.SetFloat(prefLogHeight, u.logSplit.size())
}

func (u *ui) buildClips() fyne.CanvasObject {
	u.addBtn = widget.NewButtonWithIcon(addClipsLabel, theme.ContentAddIcon(), u.addFiles)
	u.addFolderBtn = widget.NewButtonWithIcon(addFolderLabel, theme.FolderOpenIcon(), u.addFolder)
	u.removeBtn = widget.NewButtonWithIcon(removeLabel, theme.ContentRemoveIcon(), u.removeSelected)
	u.clearBtn = widget.NewButtonWithIcon(clearLabel, theme.DeleteIcon(), u.clearClips)
	return container.NewPadded(container.NewBorder(
		container.NewGridWithColumns(2, u.addBtn, u.addFolderBtn),
		container.NewGridWithColumns(2, u.removeBtn, u.clearBtn), nil, nil, u.list))
}

// buildSettings is what to convert to, where, and the button that does it.
func (u *ui) buildSettings() fyne.CanvasObject {
	u.settings = container.NewStack() // filled below; the menus refresh it
	u.keepTexture = u.newStrengthControl(strengthSetting{keepTextureLabel, prefKeepTexture, prefTexture, convert.MaxTexture})
	u.noiseAware = u.newStrengthControl(strengthSetting{noiseAwareLabel, prefNoiseAware, prefNoise, convert.MaxNoise})
	u.buildCrop()
	u.audio = widget.NewCheck(audioLabel, nil)
	u.audio.SetChecked(true)
	u.buildCompression()
	u.exposure = widget.NewSelect(exposureLabels(), func(string) { u.syncPreview() })
	u.exposure.SetSelected(exposureAuto)
	format := u.buildFormat()

	u.outDir = widget.NewEntry()
	u.outDir.SetText(u.app.Preferences().StringWithFallback(prefOutDir, defaultOutDir()))
	u.outDir.OnChanged = func(s string) { u.app.Preferences().SetString(prefOutDir, s) }
	output := container.NewVBox(u.outDir, container.NewGridWithColumns(2,
		widget.NewButton(chooseLabel, u.chooseOutDir), widget.NewButton(openLabel, u.openOutDir)))

	u.start = widget.NewButton(convertLabel, u.run)
	u.start.Importance = widget.HighImportance
	u.start.Disable()
	u.cancel = widget.NewButton(cancelLabel, func() {
		if u.stop != nil {
			u.stop()
		}
	})
	u.cancel.Hide()

	// What differs between the formats scrolls in a low window; the rest stays
	// in its place at the bottom.
	choices := container.NewVBox(
		heading(formatLabel), format, u.dngSettings, u.rawSettings,
		container.NewBorder(nil, nil, widget.NewLabel(cropLabel), nil, u.crop),
		u.keepTexture.content, u.noiseAware.content)
	bottom := container.NewVBox(u.estimate, heading(outputLabel), output, container.NewStack(u.start, u.cancel))
	u.settings.Objects = []fyne.CanvasObject{container.NewBorder(nil, bottom, nil, nil, container.NewVScroll(choices))}
	return container.NewPadded(container.New(minWidth(settingsWidth), u.settings))
}

func heading(text string) fyne.CanvasObject {
	return widget.NewLabelWithStyle(text, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
}

func (u *ui) buildCompression() {
	u.compression = widget.NewSelect(compressionLabels(), func(label string) {
		u.app.Preferences().SetString(prefCompression, compressionByLabel(label).String())
		u.syncTuning()
		u.updateEstimate()
		u.measureSizes()
		u.syncPreview()
	})
	// A Select is only as wide as its placeholder and cuts longer options
	// off. The placeholder itself never shows: a mode is always selected.
	u.compression.PlaceHolder = widestLabel(u.compression.Options)
	saved, err := dng.ParseCompression(u.app.Preferences().StringWithFallback(prefCompression, dng.LosslessJPEG12.String()))
	if err != nil {
		saved = dng.LosslessJPEG12 // stale or hand-edited preference
	}
	u.compression.SetSelected(saved.Label())
}

func (u *ui) buildCrop() {
	options := []string{cropNone}
	for _, c := range convert.Crops {
		options = append(options, c.String())
	}
	u.crop = widget.NewSelect(options, nil)
	u.crop.SetSelected(cropNone)
	if saved := u.app.Preferences().String(prefCrop); slices.Contains(options, saved) {
		u.crop.SetSelected(saved)
	}
	u.crop.OnChanged = func(name string) {
		u.app.Preferences().SetString(prefCrop, name)
		u.updateEstimate()
		u.syncPreview()
	}
}

// buildProgress is the bottom strip: what is happening, and the log.
func (u *ui) buildProgress() fyne.CanvasObject {
	u.status = widget.NewLabel(lookingForFFmpeg)
	u.status.Wrapping = fyne.TextWrapWord
	u.total = newThinBar()
	u.logBox = widget.NewMultiLineEntry()
	u.logBox.Wrapping = fyne.TextWrapWord
	u.logBox.SetMinRowsVisible(logRowsVisible)
	top := container.NewVBox(container.New(fixedHeight(totalBarHeight), u.total), u.status)
	return container.NewPadded(container.NewBorder(top, nil, nil, nil, u.logBox))
}

// newThinBar is a progress bar for fixedHeight: too thin for a percentage.
func newThinBar() *widget.ProgressBar {
	bar := widget.NewProgressBar()
	bar.TextFormatter = func() string { return "" }
	return bar
}

func (u *ui) setBusy(busy bool) {
	u.busy = busy
	u.preview.timeline.showPart() // locked while converting
	u.measureSizes()              // stops while converting, and goes on afterwards
	for _, b := range []*widget.Button{u.addBtn, u.addFolderBtn, u.removeBtn, u.clearBtn} {
		if busy {
			b.Disable()
		} else {
			b.Enable()
		}
	}
	if busy {
		u.start.Hide()
		u.cancel.Show()
		return
	}
	u.cancel.Hide()
	u.start.Show()
}

// buildFormat makes the format menu and the settings of each format. The
// other menus must exist already.
func (u *ui) buildFormat() fyne.CanvasObject {
	prefs := u.app.Preferences()
	u.target = widget.NewSelectEntry(targetPresets)
	u.target.SetPlaceHolder(targetHint)
	u.target.SetText(prefs.StringWithFallback(prefTarget, defaultTarget))
	u.target.OnChanged = func(s string) {
		prefs.SetString(prefTarget, s)
		u.syncTuning()
		u.updateEstimate()
		u.syncPreview()
	}
	u.dngSettings = container.NewVBox(widget.NewLabel(compressionLabel), u.compression,
		container.NewBorder(nil, nil, widget.NewLabel(exposureLabel), nil, u.exposure), u.audio)
	u.rawSettings = container.NewVBox(widget.NewLabel(targetLabel), u.target)

	u.format = widget.NewRadioGroup(formatLabels(), func(label string) {
		prefs.SetString(prefFormat, formatByLabel(label).String())
		showFor(u.selectedFormat(), u.dngSettings, u.rawSettings)
		u.syncTuning()
		u.settings.Refresh()
		u.updateEstimate()
		u.measureSizes()
		u.syncPreview()
	})
	u.format.Required = true
	saved, err := convert.ParseFormat(prefs.String(prefFormat))
	if err != nil {
		saved = convert.FormatCinemaDNG // not chosen yet, or a hand-edited preference
	}
	u.format.SetSelected(saved.Label())
	return u.format
}

// syncTuning enables the tuning options that change what is made with the
// other settings from the clips in the list. Call it on the UI thread.
func (u *ui) syncTuning() {
	u.mu.Lock()
	hasDNG := slices.ContainsFunc(u.clips, func(c *clip) bool { return !isClip(c.path) })
	u.mu.Unlock()
	format, compression := u.selectedFormat(), compressionByLabel(u.compression.Selected)
	copies := format == convert.FormatProResRAW && u.isLossless()
	u.keepTexture.allow(!copies && convert.TextureApplies(format, compression))
	u.noiseAware.allow(!copies && convert.NoiseApplies(format, compression, hasDNG))
}

// isLossless reports whether the size typed for ProRes RAW means copying.
func (u *ui) isLossless() bool {
	target, err := transrate.ParseTarget(u.target.Text)
	return err == nil && target.IsLossless()
}

func enable(w fyne.Disableable, on bool) {
	if on {
		w.Enable()
	} else {
		w.Disable()
	}
}

// showFor shows the settings of format f and hides the other ones.
func showFor(f convert.Format, forDNG, forProResRAW fyne.CanvasObject) {
	if f == convert.FormatProResRAW {
		forDNG.Hide()
		forProResRAW.Show()
		return
	}
	forProResRAW.Hide()
	forDNG.Show()
}

// widestLabel is the label that takes the most room as regular text.
func widestLabel(labels []string) string {
	widest := ""
	var width float32
	for _, l := range labels {
		if w := fyne.MeasureText(l, theme.TextSize(), fyne.TextStyle{}).Width; w > width {
			widest, width = l, w
		}
	}
	return widest
}

// keptSplit is a split whose one side keeps its size when the window
// changes; Fyne's own split keeps the proportion.
type keptSplit struct {
	split *container.Split
	// trailing is whether the right or lower side is the one kept.
	trailing bool
	// kept is that side's size and total the one of both, as last laid out.
	kept, total float32
}

func newKeptSplit(split *container.Split, trailing bool, kept float64) *keptSplit {
	return &keptSplit{split: split, trailing: trailing, kept: float32(kept)}
}

func (k *keptSplit) content() fyne.CanvasObject { return container.New(k, k.split) }

// size is the size of the kept side, also after the user dragged the split.
func (k *keptSplit) size() float64 {
	if k.total <= 0 {
		return float64(k.kept) // not laid out yet
	}
	part := k.split.Offset
	if k.trailing {
		part = 1 - part
	}
	return part * float64(k.total)
}

// Layout implements fyne.Layout.
func (k *keptSplit) Layout(_ []fyne.CanvasObject, size fyne.Size) {
	total := size.Height
	if k.split.Horizontal {
		total = size.Width
	}
	if total > 0 && total != k.total {
		k.kept, k.total = float32(k.size()), total
		part := min(float64(k.kept/total), 1)
		if k.trailing {
			part = 1 - part
		}
		k.split.Offset = part
	}
	k.split.Move(fyne.NewPos(0, 0))
	k.split.Resize(size)
}

// MinSize implements fyne.Layout.
func (k *keptSplit) MinSize([]fyne.CanvasObject) fyne.Size { return k.split.MinSize() }

// resizeHook fills the window with its one object and is called whenever
// the window has a new size.
type resizeHook func()

// Layout implements fyne.Layout.
func (h resizeHook) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	objects[0].Resize(size)
	h()
}

// MinSize implements fyne.Layout.
func (h resizeHook) MinSize(objects []fyne.CanvasObject) fyne.Size { return objects[0].MinSize() }

// minWidth gives its object at least this width.
type minWidth float32

// Layout implements fyne.Layout.
func (w minWidth) Layout(objects []fyne.CanvasObject, size fyne.Size) { objects[0].Resize(size) }

// MinSize implements fyne.Layout.
func (w minWidth) MinSize(objects []fyne.CanvasObject) fyne.Size {
	return objects[0].MinSize().Max(fyne.NewSize(float32(w), 0))
}

// fixedHeight gives its object a height below what the object asks for.
type fixedHeight float32

// Layout implements fyne.Layout.
func (h fixedHeight) Layout(objects []fyne.CanvasObject, size fyne.Size) { objects[0].Resize(size) }

// MinSize implements fyne.Layout.
func (h fixedHeight) MinSize([]fyne.CanvasObject) fyne.Size { return fyne.NewSize(0, float32(h)) }
