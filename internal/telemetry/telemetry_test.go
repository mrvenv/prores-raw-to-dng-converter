package telemetry

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"rawconv/internal/convert"
	"rawconv/internal/dng"
	"rawconv/internal/ffmpeg"
	"rawconv/internal/transrate"
)

func TestSend(t *testing.T) {
	var body, agent string
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body) // a short body fails the checks below
		body, agent = string(b), r.UserAgent()
	}))
	defer server.Close()
	event := Conversion{Camera: "Panasonic DC-GH7", FPS: 23.976}
	if err := (Client{Endpoint: server.URL, Website: "id"}).Send(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"type":"event"`, `"website":"id"`, `"name":"conversion"`, `"camera":"Panasonic DC-GH7"`, `"fps":23.976`} {
		if !strings.Contains(body, want) {
			t.Errorf("%s is not in %s", want, body)
		}
	}
	if !strings.HasPrefix(agent, "Mozilla/5.0 (") {
		t.Errorf("user agent %q", agent)
	}
}

func TestSendReportsRefusal(t *testing.T) {
	for name, reply := range map[string]http.HandlerFunc{
		"bad request": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadRequest) },
		"bot":         func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `{"beep":"boop"}`) },
	} {
		server := httptest.NewServer(reply)
		if err := (Client{Endpoint: server.URL, Website: "id"}).Send(context.Background(), Conversion{}); err == nil {
			t.Errorf("%s: no error", name)
		}
		server.Close()
	}
	if err := (Client{}).Send(context.Background(), Conversion{}); err == nil {
		t.Error("no server: no error")
	}
}

func TestLocalBuildSendsOnlyWhenAsked(t *testing.T) {
	t.Setenv(devEnv, "")
	if New().Available() {
		t.Error("a dev build has a server to send to")
	}
	t.Setenv(devEnv, "1")
	if !New().Available() {
		t.Errorf("%s did not turn statistics on", devEnv)
	}
}

func TestNewConversion(t *testing.T) {
	res := convert.Result{
		Frames: 240,
		Probe:  ffmpeg.Probe{Width: 5728, Height: 3024, FrameRateN: 24000, FrameRateD: 1001, Frames: 240},
		Camera: convert.CameraInfo{Make: "Panasonic", Model: "DC-GH7"},
	}
	opt := convert.Options{Compression: dng.LosslessJPEG12, ExposureOffset: -1}
	got := NewConversion(res, nil, opt, time.Minute)
	got.Version, got.System = "", "" // of this build
	want := Conversion{
		Camera: "Panasonic DC-GH7", Recorder: unknown, Resolution: "5728x3024", FPS: 23.976,
		Length: "10-60 s", Compression: "12bit", ExposureOffset: -1, Outcome: outcomeDone, Speed: 4,
	}
	if got != want {
		t.Errorf("\n got %+v\nwant %+v", got, want)
	}
}

// An error's text holds paths, so only its kind may be sent.
func TestOutcome(t *testing.T) {
	for want, err := range map[string]error{
		outcomeNotProResRAW: fmt.Errorf("clip.mov: %w", convert.ErrNotProResRAW),
		outcomeDecode:       fmt.Errorf("%w 3: %w", convert.ErrDecode, io.EOF),
		outcomePermission:   &fs.PathError{Op: "open", Path: "/Users/anna/clip.mov", Err: fs.ErrPermission},
		outcomeOther:        errors.New("/Users/anna/clip.mov: broken"),
	} {
		got := NewConversion(convert.Result{}, err, convert.Options{}, time.Second)
		if got.Outcome != want || got.Speed != 0 || got.Camera != unknown || got.Length != unknown {
			t.Errorf("%v: got %+v, want outcome %q", err, got, want)
		}
	}
}

// The target's number is not in docs/PRIVACY.md and must not be sent.
func TestProResRAWTargetIsSentWithoutNumber(t *testing.T) {
	target, err := transrate.ParseTarget("31.7G")
	if err != nil {
		t.Fatal(err)
	}
	c := NewConversion(convert.Result{}, nil, convert.Options{Format: convert.FormatProResRAW, Target: target}, time.Second)
	if c.Compression != "prores-raw size" {
		t.Errorf("sent %q", c.Compression)
	}
}
