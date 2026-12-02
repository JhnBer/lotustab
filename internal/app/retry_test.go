package app

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"lotustab/internal/core/driver"
)

// stubDriver has no ErrorClassifier, so these tests exercise
// driver.ClassifyGeneric: io.EOF is "maybe sent", driver.NotSent(...) is
// "not sent", and plain errors are SQL errors.

var errNotSent = driver.NotSent(errors.New("acquire: connection refused"))

func TestExecuteMaybeSentIsNotRetried(t *testing.T) {
	d := &stubDriver{}
	s := stubService(t, d)
	stale := &stubConn{query: io.EOF}
	s.manager.Put("p1", stale)

	_, err := NewQueryServiceFromConnections(s).Execute(context.Background(), "p1", "INSERT INTO t VALUES (1)", "", 10, 0, 0, "")
	var maybe *maybeExecutedError
	if !errors.As(err, &maybe) || !errors.Is(err, io.EOF) {
		t.Fatalf("err = %v, want maybeExecutedError wrapping io.EOF", err)
	}
	if stale.queries != 1 || d.openCount() != 0 {
		t.Fatalf("queries=%d opens=%d, want 1 and 0", stale.queries, d.openCount())
	}
}

func TestExecuteNotSentIsRetriedOnce(t *testing.T) {
	d := &stubDriver{}
	s := stubService(t, d)
	stale := &stubConn{query: errNotSent}
	s.manager.Put("p1", stale)

	batch, err := NewQueryServiceFromConnections(s).Execute(context.Background(), "p1", "INSERT INTO t VALUES (1)", "", 10, 0, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Results) != 1 || batch.Results[0].Error != "" {
		t.Fatalf("batch = %+v", batch)
	}
	if stale.queries != 1 || d.openCount() != 1 || !stale.closed {
		t.Fatalf("queries=%d opens=%d closed=%v", stale.queries, d.openCount(), stale.closed)
	}
}

func TestExecuteSQLErrorDoesNotReconnect(t *testing.T) {
	d := &stubDriver{}
	s := stubService(t, d)
	sqlErr := errors.New(`column "geofence" does not exist`)
	live := &stubConn{query: sqlErr}
	s.manager.Put("p1", live)

	_, err := NewQueryServiceFromConnections(s).Execute(context.Background(), "p1", "SELECT geofence FROM t", "", 10, 0, 0, "")
	if !errors.Is(err, sqlErr) {
		t.Fatalf("err = %v", err)
	}
	var maybe *maybeExecutedError
	if errors.As(err, &maybe) {
		t.Fatal("SQL error must not be reported as a lost connection")
	}
	if live.queries != 1 || d.openCount() != 0 || live.closed {
		t.Fatalf("queries=%d opens=%d closed=%v", live.queries, d.openCount(), live.closed)
	}
}

func TestReadMaybeSentIsRetried(t *testing.T) {
	d := &stubDriver{}
	s := stubService(t, d)
	stale := &stubConn{listErr: io.EOF}
	s.manager.Put("p1", stale)

	tables, err := NewQueryServiceFromConnections(s).ListTables(context.Background(), "p1", "")
	if err != nil {
		t.Fatal(err)
	}
	if tables == nil || stale.lists != 1 || d.openCount() != 1 {
		t.Fatalf("tables=%v lists=%d opens=%d", tables, stale.lists, d.openCount())
	}
}

func TestApplyEditsMaybeSentIsNotRetried(t *testing.T) {
	d := &stubDriver{}
	s := stubService(t, d)
	stale := &stubConn{editErr: io.ErrUnexpectedEOF}
	s.manager.Put("p1", stale)

	err := NewQueryServiceFromConnections(s).ApplyEdits(context.Background(), "p1", driver.ApplyEditsRequest{
		Name: "t",
		Rows: []driver.RowEdit{{Key: map[string]any{"id": 1}, Cells: map[string]any{"a": 2}}},
	})
	var maybe *maybeExecutedError
	if !errors.As(err, &maybe) {
		t.Fatalf("err = %v, want maybeExecutedError", err)
	}
	if stale.edits != 1 || d.openCount() != 0 {
		t.Fatalf("edits=%d opens=%d", stale.edits, d.openCount())
	}
}

func TestScriptFirstStatementNotSentIsRetried(t *testing.T) {
	d := &stubDriver{}
	s := stubService(t, d)
	stale := &stubConn{query: errNotSent}
	s.manager.Put("p1", stale)

	batch, err := NewQueryServiceFromConnections(s).Execute(context.Background(), "p1", "INSERT INTO t VALUES (1); SELECT 1", "", 10, 0, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Results) != 2 || batch.Results[0].Error != "" || batch.Results[1].Error != "" {
		t.Fatalf("batch = %+v", batch)
	}
	if stale.queries != 1 || d.openCount() != 1 {
		t.Fatalf("queries=%d opens=%d", stale.queries, d.openCount())
	}
}

func TestScriptLaterStatementLostIsNotRetried(t *testing.T) {
	for _, tc := range []struct {
		name      string
		err       error
		wantMaybe bool
	}{
		{"maybe sent", io.EOF, true},
		{"not sent", errNotSent, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &stubDriver{}
			s := stubService(t, d)
			stale := &stubConn{query: tc.err, failAfter: 1}
			s.manager.Put("p1", stale)

			batch, err := NewQueryServiceFromConnections(s).Execute(context.Background(), "p1", "INSERT INTO t VALUES (1); SELECT 1; SELECT 2", "", 10, 0, 0, "")
			if err != nil {
				t.Fatal(err)
			}
			if len(batch.Results) != 2 || batch.Results[0].Error != "" || batch.Results[1].Error == "" {
				t.Fatalf("batch = %+v", batch)
			}
			gotMaybe := strings.Contains(batch.Results[1].Error, "may have been executed")
			if gotMaybe != tc.wantMaybe {
				t.Fatalf("error %q, want maybe-executed hint = %v", batch.Results[1].Error, tc.wantMaybe)
			}
			if stale.queries != 2 || d.openCount() != 0 {
				t.Fatalf("queries=%d opens=%d: script must not be re-run", stale.queries, d.openCount())
			}
		})
	}
}

func TestScriptFirstStatementMaybeSentIsNotRetried(t *testing.T) {
	d := &stubDriver{}
	s := stubService(t, d)
	stale := &stubConn{query: io.EOF}
	s.manager.Put("p1", stale)

	batch, err := NewQueryServiceFromConnections(s).Execute(context.Background(), "p1", "INSERT INTO t VALUES (1); SELECT 1", "", 10, 0, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Results) != 1 || !strings.Contains(batch.Results[0].Error, "may have been executed") {
		t.Fatalf("batch = %+v", batch)
	}
	if stale.queries != 1 || d.openCount() != 0 {
		t.Fatalf("queries=%d opens=%d", stale.queries, d.openCount())
	}
}

type classifyingStubDriver struct {
	stubDriver
	got driver.ConnFailure
}

func (d *classifyingStubDriver) ClassifyError(error) driver.ConnFailure { return d.got }

func TestClassifyErrUsesProfileDriver(t *testing.T) {
	d := &classifyingStubDriver{got: driver.ConnNotSent}
	s := stubService(t, d)
	// io.EOF is "maybe sent" generically; the driver's answer must win.
	if got := s.classifyErr("p1", io.EOF); got != driver.ConnNotSent {
		t.Fatalf("got %v, want driver classification", got)
	}
	if got := s.classifyErr("missing", io.EOF); got != driver.ConnMaybeSent {
		t.Fatalf("unknown profile: got %v, want generic fallback", got)
	}
}
