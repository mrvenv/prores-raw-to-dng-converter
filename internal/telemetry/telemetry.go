// Package telemetry sends anonymous usage statistics of the desktop app to
// the project's Umami server. It decides what is sent; whether anything may
// be sent is the user's choice, which the app asks for and keeps.
package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"time"

	"rawconv/internal/version"
)

// The Umami server and the project's entry on it.
const (
	defaultEndpoint = "https://umami-production-194c.up.railway.app/api/send"
	// defaultWebsite is the Umami website the project's site reports to as
	// well (docs/_includes/analytics.html); umamiHostname tells the app apart.
	defaultWebsite = "4da288cc-f785-464e-bc91-13599431d72f"
)

// Fixed fields of an Umami event (POST /api/send).
const (
	umamiEventType  = "event"
	umamiHostname   = "app"
	umamiURL        = "/conversion"
	conversionEvent = "conversion"
	jsonContentType = "application/json"
	// botReply is in the body Umami answers with, under status 200, when it
	// takes the client for a bot and drops the event.
	botReply = "beep"
)

const (
	// SendTimeout bounds one Send, so a slow network never holds the app up.
	SendTimeout = 5 * time.Second
	// maxReply is how much of the server's answer is read.
	maxReply = 4 << 10
	// devSuffix ends the version of every build that is not a release.
	devSuffix = "dev"
	// devEnv, set to anything, turns statistics on in a local build, to try
	// them out; `make dev` sets it.
	devEnv = "RAWCONV_STATISTICS"
)

// Client sends events to one Umami website. The zero Client is unavailable.
type Client struct {
	Endpoint string // address of Umami's /api/send
	Website  string // Umami website ID
}

// New is the client of this build. Local builds get an unavailable one:
// their conversions are development, not use. devEnv overrides that.
func New() Client {
	if strings.HasSuffix(version.Version, devSuffix) && os.Getenv(devEnv) == "" {
		return Client{}
	}
	return Client{Endpoint: defaultEndpoint, Website: defaultWebsite}
}

// Available reports whether there is somewhere to send events to.
func (c Client) Available() bool { return c.Endpoint != "" && c.Website != "" }

type umamiRequest struct {
	Type    string       `json:"type"`
	Payload umamiPayload `json:"payload"`
}

type umamiPayload struct {
	Website  string     `json:"website"`
	Hostname string     `json:"hostname"`
	URL      string     `json:"url"`
	Name     string     `json:"name"`
	Data     Conversion `json:"data"`
}

// Send reports one conversion.
func (c Client) Send(ctx context.Context, event Conversion) error {
	if !c.Available() {
		return errors.New("statistics: no server is set")
	}
	body, err := json.Marshal(umamiRequest{Type: umamiEventType, Payload: umamiPayload{
		Website: c.Website, Hostname: umamiHostname, URL: umamiURL, Name: conversionEvent, Data: event,
	}})
	if err != nil {
		return fmt.Errorf("statistics: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, SendTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("statistics: %w", err)
	}
	req.Header.Set("Content-Type", jsonContentType)
	req.Header.Set("User-Agent", userAgent(runtime.GOOS))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("statistics: %w", err)
	}
	defer resp.Body.Close() // only read from, so a close error loses nothing
	reply, err := io.ReadAll(io.LimitReader(resp.Body, maxReply))
	if err != nil {
		return fmt.Errorf("statistics: read reply: %w", err)
	}
	if resp.StatusCode != http.StatusOK || bytes.Contains(reply, []byte(botReply)) {
		return fmt.Errorf("statistics: server refused the event: %s: %s", resp.Status, reply)
	}
	return nil
}

// userAgent names the app the way browsers do: Umami reads the system from
// it and drops events of clients that do not look like one.
func userAgent(goos string) string {
	platform := map[string]string{
		"darwin":  "Macintosh; Intel Mac OS X 10_15_7",
		"windows": "Windows NT 10.0; Win64; x64",
	}[goos]
	if platform == "" {
		platform = "X11; Linux x86_64"
	}
	return fmt.Sprintf("Mozilla/5.0 (%s) rawconv/%s", platform, version.Version)
}
