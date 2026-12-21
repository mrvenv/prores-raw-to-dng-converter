package main

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"fyne.io/fyne/v2/test"

	"rawconv/internal/telemetry"
)

// newStatisticsUI is a window whose statistics go to a local server, and
// the number of events that server got.
func newStatisticsUI(t *testing.T) (*ui, *atomic.Int64) {
	t.Helper()
	var received atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { received.Add(1) }))
	t.Cleanup(server.Close)
	a := test.NewTempApp(t)
	u := &ui{app: a, win: a.NewWindow(""), statistics: telemetry.Client{Endpoint: server.URL, Website: "test"}}
	u.build()
	return u, &received
}

func TestStatisticsNeedConsent(t *testing.T) {
	u, received := newStatisticsUI(t)
	send := func() int64 {
		u.sendStatistics(telemetry.Conversion{})
		u.sending.Wait()
		return received.Load()
	}
	if got := send(); got != 0 {
		t.Errorf("%d events sent before the user answered", got)
	}
	u.allowStatistics(false)
	if got := send(); got != 0 {
		t.Errorf("%d events sent after a refusal", got)
	}
	u.allowStatistics(true)
	if got := send(); got != 1 || !u.statisticsItem.Checked {
		t.Errorf("%d events, menu checked %v, want 1 and true", got, u.statisticsItem.Checked)
	}
	u.statisticsItem.Action() // turns it off again
	if got := send(); got != 1 || u.statisticsItem.Checked {
		t.Errorf("%d events, menu checked %v, want 1 and false", got, u.statisticsItem.Checked)
	}
}

func TestStatisticsAskOnce(t *testing.T) {
	u, _ := newStatisticsUI(t)
	u.askStatistics()
	question := u.win.Canvas().Overlays().Top()
	if question == nil {
		t.Fatal("no question was asked")
	}
	u.win.Canvas().Overlays().Remove(question)
	u.allowStatistics(false)
	u.askStatistics()
	if u.win.Canvas().Overlays().Top() != nil {
		t.Error("asked again after an answer")
	}
}

func TestNoStatisticsWithoutServer(t *testing.T) {
	a := test.NewTempApp(t)
	u := &ui{app: a, win: a.NewWindow("")}
	u.build()
	u.askStatistics()
	if u.win.Canvas().Overlays().Top() != nil || u.win.MainMenu() != nil {
		t.Error("a build that sends nothing asks about statistics")
	}
}
