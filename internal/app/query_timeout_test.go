package app

import (
	"context"
	"errors"
	"testing"
	"time"
)

// The timeout cause must survive derived contexts (runWithReconnect wraps the
// query context with Track) and lose to a cancellation that came first.
func TestStatementErrTextUsesCancelCause(t *testing.T) {
	t.Run("timeout through child context", func(t *testing.T) {
		queryCtx, cancel := context.WithTimeoutCause(context.Background(), time.Millisecond, &queryTimeoutError{seconds: 3})
		defer cancel()
		child, cancelChild := context.WithCancel(queryCtx)
		defer cancelChild()
		<-child.Done()
		if got := statementErrText(child, child.Err()); got != "query timed out after 3 seconds" {
			t.Fatalf("got %q", got)
		}
	})
	t.Run("user cancel before timeout", func(t *testing.T) {
		userCtx, userCancel := context.WithCancel(context.Background())
		queryCtx, cancel := context.WithTimeoutCause(userCtx, time.Hour, &queryTimeoutError{seconds: 3600})
		defer cancel()
		userCancel()
		if got := statementErrText(queryCtx, queryCtx.Err()); got != "query was cancelled" {
			t.Fatalf("got %q", got)
		}
	})
	t.Run("live context keeps driver error", func(t *testing.T) {
		if got := statementErrText(context.Background(), errors.New("syntax error")); got != "syntax error" {
			t.Fatalf("got %q", got)
		}
	})
	t.Run("no error", func(t *testing.T) {
		if got := statementErrText(context.Background(), nil); got != "" {
			t.Fatalf("got %q", got)
		}
	})
}

func TestExecuteScriptTimeout(t *testing.T) {
	d := &stubDriver{}
	s := stubService(t, d)
	s.manager.Put("p1", &stubConn{blockQuery: true})

	batch, err := NewQueryServiceFromConnections(s).Execute(context.Background(), "p1", "SELECT 1; SELECT 2", "", 10, 0, 1, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Results) != 1 || batch.Results[0].Error != "query timed out after 1 seconds" {
		t.Fatalf("batch = %+v", batch)
	}
}

func TestExecuteScriptUserCancel(t *testing.T) {
	d := &stubDriver{}
	s := stubService(t, d)
	started := make(chan struct{})
	s.manager.Put("p1", &stubConn{blockQuery: true, queryStarted: started})

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-started
		cancel()
	}()
	batch, err := NewQueryServiceFromConnections(s).Execute(ctx, "p1", "SELECT 1; SELECT 2", "", 10, 0, 60, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Results) != 1 || batch.Results[0].Error != "query was cancelled" {
		t.Fatalf("batch = %+v", batch)
	}
}
