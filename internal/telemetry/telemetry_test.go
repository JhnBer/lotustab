package telemetry

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSendOncePerDayWithStableID(t *testing.T) {
	var got []Report
	status := http.StatusNoContent
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("unexpected request %s %q", r.Method, r.Header.Get("Content-Type"))
		}
		var rep Report
		if err := json.NewDecoder(r.Body).Decode(&rep); err != nil {
			t.Error(err)
		}
		got = append(got, rep)
		w.WriteHeader(status)
	}))
	defer srv.Close()

	path := filepath.Join(t.TempDir(), "telemetry.json")
	rp := NewReporter(path, srv.URL)
	day := time.Date(2026, 12, 14, 9, 0, 0, 0, time.Local)
	rp.now = func() time.Time { return day }

	report := NewReport("v1.2.3", "en", map[string]int{"postgres": 2, "mysql": 1})
	ctx := context.Background()

	if sent, err := rp.Send(ctx, report); err != nil || !sent {
		t.Fatalf("first send: sent=%v err=%v", sent, err)
	}
	if sent, err := rp.Send(ctx, report); err != nil || sent {
		t.Fatalf("same day: sent=%v err=%v", sent, err)
	}

	day = day.Add(20 * time.Hour) // next calendar day
	if sent, err := rp.Send(ctx, report); err != nil || !sent {
		t.Fatalf("next day: sent=%v err=%v", sent, err)
	}

	if len(got) != 2 {
		t.Fatalf("server got %d reports, want 2", len(got))
	}
	if got[0].InstallID == "" || got[0].InstallID != got[1].InstallID {
		t.Fatalf("install id not stable: %q vs %q", got[0].InstallID, got[1].InstallID)
	}
	if got[0].Connections != 3 || got[0].Drivers["postgres"] != 2 || got[0].Schema != SchemaVersion {
		t.Fatalf("unexpected report: %+v", got[0])
	}

	// A failed delivery is retried on the next call.
	day = day.Add(24 * time.Hour)
	status = http.StatusInternalServerError
	if sent, err := rp.Send(ctx, report); err == nil || sent {
		t.Fatalf("server error: sent=%v err=%v", sent, err)
	}
	status = http.StatusOK
	if sent, err := rp.Send(ctx, report); err != nil || !sent {
		t.Fatalf("retry: sent=%v err=%v", sent, err)
	}
}

func TestCorruptStateGetsNewID(t *testing.T) {
	path := filepath.Join(t.TempDir(), "telemetry.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := NewReporter(path, "").load()
	if err != nil || st.InstallID == "" {
		t.Fatalf("load: %+v %v", st, err)
	}
}

func TestParseOSRelease(t *testing.T) {
	in := "NAME=\"Ubuntu\"\nVERSION_ID=\"24.04\"\nID=ubuntu\nPRETTY_NAME=\"Ubuntu 24.04 LTS\"\n"
	if got := parseOSRelease(in); got != "ubuntu 24.04" {
		t.Fatalf("got %q", got)
	}
	if got := parseOSRelease("ID=arch\n"); got != "arch" {
		t.Fatalf("got %q", got)
	}
}
