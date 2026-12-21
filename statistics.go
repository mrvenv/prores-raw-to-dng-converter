package main

import (
	"context"
	"fmt"
	"net/url"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"rawconv/internal/telemetry"
)

// Values of prefStatistics.
const (
	statisticsOn  = "on"
	statisticsOff = "off"
)

// Statistics text and link.
const (
	statisticsMenu     = "Statistics"
	statisticsLabel    = "Send anonymous statistics"
	privacyLabel       = "What is sent"
	privacyURL         = "https://mrvenv.github.io/prores-raw-to-dng-converter/PRIVACY.html"
	statisticsTitle    = "Help improve the app?"
	statisticsAgree    = "Send statistics"
	statisticsDecline  = "No thanks"
	statisticsQuestion = "May the app send anonymous statistics after each conversion?\n\n" +
		"Sent: camera and recorder model, resolution, frame rate, a rough clip length, " +
		"compression, exposure correction, speed, whether it worked, your system and the app version.\n\n" +
		"Never sent: footage, file names or folders.\n\n" +
		"It shows which cameras to support next. You can change this in the Statistics menu."
)

// statisticsDialogWidth keeps the question to comfortable line lengths.
const statisticsDialogWidth = 520

// askStatistics asks once whether statistics may be sent; until the user
// answers, none are. Call it on the UI thread.
func (u *ui) askStatistics() {
	if !u.statistics.Available() || u.app.Preferences().String(prefStatistics) != "" {
		return
	}
	text := widget.NewLabel(statisticsQuestion)
	text.Wrapping = fyne.TextWrapWord
	content := container.NewVBox(text, widget.NewHyperlink(privacyLabel, privacyLink()))
	d := dialog.NewCustomConfirm(statisticsTitle, statisticsAgree, statisticsDecline, content, u.allowStatistics, u.win)
	d.Resize(fyne.NewSize(statisticsDialogWidth, d.MinSize().Height))
	d.Show()
}

// allowStatistics keeps the user's choice and shows it in the menu.
func (u *ui) allowStatistics(allowed bool) {
	choice := statisticsOff
	if allowed {
		choice = statisticsOn
	}
	u.app.Preferences().SetString(prefStatistics, choice)
	u.statisticsItem.Checked = allowed
	u.win.MainMenu().Refresh()
}

func (u *ui) statisticsAllowed() bool {
	return u.app.Preferences().String(prefStatistics) == statisticsOn
}

// addStatisticsMenu adds the menu that changes the choice later. A build
// that sends nothing has none.
func (u *ui) addStatisticsMenu() {
	if !u.statistics.Available() {
		return
	}
	u.statisticsItem = fyne.NewMenuItem(statisticsLabel, func() { u.allowStatistics(!u.statisticsAllowed()) })
	u.statisticsItem.Checked = u.statisticsAllowed()
	privacy := fyne.NewMenuItem(privacyLabel, func() {
		if err := u.app.OpenURL(privacyLink()); err != nil {
			u.logf("open %s: %v", privacyURL, err)
		}
	})
	u.win.SetMainMenu(fyne.NewMainMenu(fyne.NewMenu(statisticsMenu, u.statisticsItem, privacy)))
}

func privacyLink() *url.URL {
	link, err := url.Parse(privacyURL)
	if err != nil {
		panic(fmt.Sprintf("privacyURL %q: %v", privacyURL, err)) // a constant: a programmer error
	}
	return link
}

// sendStatistics sends event in the background, if the user agreed.
func (u *ui) sendStatistics(event telemetry.Conversion) {
	if !u.statistics.Available() || !u.statisticsAllowed() {
		return
	}
	u.sending.Go(func() {
		// Being offline is normal and lost statistics do not concern the
		// user, so an error is not shown.
		_ = u.statistics.Send(context.Background(), event)
	})
}
