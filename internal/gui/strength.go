package gui

import (
	"fmt"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"rawconv/internal/convert"
)

const (
	strengthFormat = "%d%%"
	strengthStep   = 10
)

// strengthControl switches a filter on and says how strongly it works.
type strengthControl struct {
	check  *widget.Check
	slider *widget.Slider
	value  *widget.Label
	// strength is the row of slider and value, shown while the filter works.
	strength, content *fyne.Container
}

// strengthSetting describes a strengthControl.
type strengthSetting struct {
	label string
	// prefOn and prefStrength are the preferences that remember it.
	prefOn, prefStrength string
	most                 int // in percent
}

// newStrengthControl makes a control of a setting that the preview shows.
func (u *ui) newStrengthControl(s strengthSetting) *strengthControl {
	prefs := u.app.Preferences()
	c := &strengthControl{
		check: widget.NewCheck(s.label, nil), slider: widget.NewSlider(strengthStep, float64(s.most)), value: widget.NewLabel(""),
	}
	c.slider.Step = strengthStep
	c.slider.OnChanged = func(v float64) { c.value.SetText(fmt.Sprintf(strengthFormat, int(v))) }
	c.slider.SetValue(prefs.FloatWithFallback(s.prefStrength, convert.UsualStrength))
	c.slider.OnChanged(c.slider.Value) // SetValue is silent if it changes nothing
	c.slider.OnChangeEnded = func(v float64) {
		prefs.SetFloat(s.prefStrength, v)
		u.tuningChanged()
	}
	c.check.SetChecked(prefs.Bool(s.prefOn))
	c.check.OnChanged = func(on bool) {
		prefs.SetBool(s.prefOn, on)
		c.syncSlider()
		u.settings.Refresh()
		u.tuningChanged()
	}
	c.strength = container.NewBorder(nil, nil, nil, c.value, c.slider)
	c.content = container.NewVBox(c.check, c.strength)
	c.syncSlider()
	return c
}

// percent is the chosen strength, or 0 while the filter is off or has no
// effect.
func (c *strengthControl) percent() int {
	if !c.check.Checked || c.check.Disabled() {
		return 0
	}
	return int(c.slider.Value)
}

// allow says whether the filter has an effect with the other settings.
func (c *strengthControl) allow(on bool) {
	enable(c.check, on)
	c.syncSlider()
}

func (c *strengthControl) syncSlider() {
	if c.percent() > 0 {
		c.strength.Show()
	} else {
		c.strength.Hide()
	}
	c.content.Refresh()
}

// tuningChanged shows what a new strength does.
func (u *ui) tuningChanged() {
	u.updateEstimate()
	u.measureSizes()
	u.syncPreview()
}
