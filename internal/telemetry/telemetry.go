// Package telemetry sends one anonymous usage report a day to lotustab.com.
//
// A report holds a random install ID, the app version, the OS and its version,
// the UI language and how many saved connections use each driver. It never
// holds hosts, names, credentials, queries or anything typed by the user.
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
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/google/uuid"
)

// DefaultEndpoint receives reports from release builds.
const DefaultEndpoint = "https://lotustab.com/api/telemetry"

// SchemaVersion is bumped when Report changes shape.
const SchemaVersion = 1

// Report is the JSON body posted to the endpoint.
type Report struct {
	Schema      int            `json:"schema"`
	InstallID   string         `json:"installId"`
	AppVersion  string         `json:"appVersion"`
	OS          string         `json:"os"`
	Arch        string         `json:"arch"`
	OSVersion   string         `json:"osVersion"`
	Locale      string         `json:"locale"`
	Connections int            `json:"connections"`
	Drivers     map[string]int `json:"drivers"`
}

type state struct {
	InstallID   string `json:"installId"`
	LastSentDay string `json:"lastSentDay"`
}

// Reporter posts at most one report per local calendar day.
type Reporter struct {
	path     string
	endpoint string
	client   *http.Client
	now      func() time.Time

	mu sync.Mutex
}

// NewReporter keeps its state (install ID, last send day) in statePath.
func NewReporter(statePath, endpoint string) *Reporter {
	return &Reporter{
		path:     statePath,
		endpoint: endpoint,
		client:   &http.Client{Timeout: 15 * time.Second},
		now:      time.Now,
	}
}

// NewReport fills the fields that come from the running process.
func NewReport(appVersion, locale string, drivers map[string]int) Report {
	total := 0
	for _, n := range drivers {
		total += n
	}
	if drivers == nil {
		drivers = map[string]int{}
	}
	return Report{
		Schema:      SchemaVersion,
		AppVersion:  appVersion,
		OS:          runtime.GOOS,
		Arch:        runtime.GOARCH,
		OSVersion:   osVersion(),
		Locale:      locale,
		Connections: total,
		Drivers:     drivers,
	}
}

// Send posts r unless a report already went out today. It sets r.InstallID.
// sent is false when today's report was already delivered.
func (rp *Reporter) Send(ctx context.Context, r Report) (sent bool, err error) {
	rp.mu.Lock()
	defer rp.mu.Unlock()

	st, err := rp.load()
	if err != nil {
		return false, err
	}
	today := rp.now().Format(time.DateOnly)
	if st.LastSentDay == today {
		return false, nil
	}
	r.InstallID = st.InstallID

	body, err := json.Marshal(r)
	if err != nil {
		return false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rp.endpoint, bytes.NewReader(body))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "LotusTab/"+r.AppVersion)
	resp, err := rp.client.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return false, fmt.Errorf("telemetry: %s", resp.Status)
	}

	st.LastSentDay = today
	return true, rp.save(st)
}

// load reads the state file, creating an install ID on first use.
func (rp *Reporter) load() (state, error) {
	var st state
	raw, err := os.ReadFile(rp.path)
	switch {
	case err == nil:
		// A corrupt file gets a fresh ID below rather than blocking reports.
		_ = json.Unmarshal(raw, &st)
	case !errors.Is(err, os.ErrNotExist):
		return st, err
	}
	if _, perr := uuid.Parse(st.InstallID); perr != nil {
		st = state{InstallID: uuid.NewString()}
		if err := rp.save(st); err != nil {
			return st, err
		}
	}
	return st, nil
}

func (rp *Reporter) save(st state) error {
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(rp.path), 0o755); err != nil {
		return err
	}
	tmp := rp.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, rp.path)
}
