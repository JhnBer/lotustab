package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"lotustab/internal/core/connection"
	"lotustab/internal/core/driver"
	"lotustab/internal/storage"
)

type stubDriver struct {
	mu    sync.Mutex
	opens int
	delay time.Duration
}

func (d *stubDriver) ID() string          { return "stub" }
func (d *stubDriver) DisplayName() string { return "Stub" }
func (d *stubDriver) ConnectionSpec() []driver.Field {
	return nil
}
func (d *stubDriver) ColumnTypes() []string { return nil }
func (d *stubDriver) Open(context.Context, driver.ConnConfig) (driver.Conn, error) {
	if d.delay > 0 {
		time.Sleep(d.delay)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.opens++
	return &stubConn{id: d.opens}, nil
}

func (d *stubDriver) openCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.opens
}

type stubConn struct {
	id           int
	ping         error
	query        error
	listErr      error
	editErr      error
	lists        int
	edits        int
	closed       bool
	queries      int
	failAfter    int
	blockQuery   bool
	queryStarted chan struct{}
}

func (c *stubConn) Ping(context.Context) error { return c.ping }
func (c *stubConn) Query(ctx context.Context, _ string, _ string, _ int, _ int) (*driver.QueryResult, error) {
	c.queries++
	if c.queryStarted != nil {
		select {
		case <-c.queryStarted:
		default:
			close(c.queryStarted)
		}
	}
	if c.blockQuery {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if c.failAfter > 0 {
		if c.queries > c.failAfter {
			if c.query != nil {
				return nil, c.query
			}
			return nil, fmt.Errorf("stmt failed")
		}
		return &driver.QueryResult{}, nil
	}
	if c.query != nil {
		return nil, c.query
	}
	return &driver.QueryResult{}, nil
}
func (c *stubConn) WithSession(ctx context.Context, _ string, fn func(driver.ScriptSession) error) error {
	if fn == nil {
		return fmt.Errorf("session callback is required")
	}
	return fn(&stubSession{conn: c})
}

type stubSession struct {
	conn *stubConn
}

func (s *stubSession) Query(ctx context.Context, sql string, _ int) (*driver.QueryResult, error) {
	return s.conn.Query(ctx, sql, "", 0, 0)
}
func (s *stubSession) InTransaction(context.Context) (bool, error) { return false, nil }
func (s *stubSession) Rollback(context.Context) error              { return nil }
func (c *stubConn) Databases(context.Context) ([]string, error)    { return nil, nil }
func (c *stubConn) ListTables(context.Context, string) ([]driver.TableInfo, error) {
	c.lists++
	if c.listErr != nil {
		return nil, c.listErr
	}
	return []driver.TableInfo{}, nil
}
func (c *stubConn) SearchTables(context.Context, string, string, int) ([]driver.TableInfo, error) {
	return []driver.TableInfo{}, nil
}
func (c *stubConn) BrowseTable(context.Context, driver.TableBrowseRequest) (*driver.TableBrowseResult, error) {
	return &driver.TableBrowseResult{}, nil
}
func (c *stubConn) ApplyEdits(context.Context, driver.ApplyEditsRequest) error {
	c.edits++
	return c.editErr
}
func (c *stubConn) DescribeTable(context.Context, driver.TableRef) (*driver.TableStructure, error) {
	return &driver.TableStructure{Columns: []driver.ColumnInfo{}}, nil
}
func (c *stubConn) AlterTable(context.Context, driver.AlterTableRequest) error { return nil }
func (c *stubConn) DropTable(context.Context, driver.TableRef) error           { return nil }
func (c *stubConn) StreamTable(context.Context, driver.StreamTableRequest, func([]driver.Column, [][]any) error) error {
	return nil
}
func (c *stubConn) TableDDL(context.Context, driver.TableRef) (string, error) {
	return "", nil
}
func (c *stubConn) Close() error {
	c.closed = true
	return nil
}

func stubService(t *testing.T, d driver.Driver) *ConnectionsService {
	t.Helper()
	reg := driver.NewRegistry()
	if err := reg.Register(d); err != nil {
		t.Fatal(err)
	}
	store := storage.NewAt(filepath.Join(t.TempDir(), "connections.json"))
	profile := connection.Profile{ID: "p1", Name: "stub", DriverID: "stub", Params: map[string]string{}}
	if err := store.Upsert(profile); err != nil {
		t.Fatal(err)
	}
	return NewConnectionsService(reg, store, nil, connection.NewManager(), nil)
}

func TestEnsureOpenReconnectsStaleSession(t *testing.T) {
	d := &stubDriver{}
	s := stubService(t, d)
	dead := &stubConn{ping: io.EOF}
	s.manager.Put("p1", dead)

	conn, err := s.ensureOpen(context.Background(), "p1")
	if err != nil {
		t.Fatal(err)
	}
	if !dead.closed {
		t.Fatal("stale connection was not closed")
	}
	if d.openCount() != 1 {
		t.Fatalf("opens = %d, want 1", d.openCount())
	}
	got, ok := conn.(*stubConn)
	if !ok || got.id != 1 {
		t.Fatalf("got %#v", conn)
	}
}

func TestEnsureOpenKeepsHealthySession(t *testing.T) {
	d := &stubDriver{}
	s := stubService(t, d)
	live := &stubConn{id: 99}
	s.manager.Put("p1", live)

	conn, err := s.ensureOpen(context.Background(), "p1")
	if err != nil {
		t.Fatal(err)
	}
	if d.openCount() != 0 {
		t.Fatalf("opens = %d, want 0", d.openCount())
	}
	if conn != live {
		t.Fatal("healthy session was replaced")
	}
}

func TestExecuteDoesNotRetryAfterCancel(t *testing.T) {
	d := &stubDriver{}
	s := stubService(t, d)
	// NotSent would be retried if the context were still alive.
	stale := &stubConn{query: errNotSent}
	s.manager.Put("p1", stale)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	qs := NewQueryServiceFromConnections(s)
	_, err := qs.Execute(ctx, "p1", "SELECT 1", "", 10, 0, 0, "")
	if err == nil {
		t.Fatal("expected canceled query to fail")
	}
	if d.openCount() != 0 {
		t.Fatalf("opens = %d, want 0", d.openCount())
	}
}

func TestOpenOnceSharesConcurrentOpens(t *testing.T) {
	d := &stubDriver{delay: 80 * time.Millisecond}
	s := stubService(t, d)
	var wg sync.WaitGroup
	wg.Add(2)
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			defer wg.Done()
			_, err := s.ensureOpen(context.Background(), "p1")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if d.openCount() != 1 {
		t.Fatalf("opens = %d, want 1", d.openCount())
	}
}

func TestDisconnectCancelsQuery(t *testing.T) {
	d := &stubDriver{}
	s := stubService(t, d)
	started := make(chan struct{})
	s.manager.Put("p1", &stubConn{blockQuery: true, queryStarted: started})
	qs := NewQueryServiceFromConnections(s)

	done := make(chan error, 1)
	go func() {
		_, err := qs.Execute(context.Background(), "p1", "SELECT 1", "", 10, 0, 0, "")
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("query did not start")
	}
	if err := s.Disconnect("p1"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected canceled query")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("query was not canceled")
	}
}

func TestExecuteScriptRunsEachStatement(t *testing.T) {
	d := &stubDriver{}
	s := stubService(t, d)
	live := &stubConn{id: 1}
	s.manager.Put("p1", live)
	qs := NewQueryServiceFromConnections(s)
	got, err := qs.Execute(context.Background(), "p1", "SELECT 1; SELECT 2;", "", 10, 0, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if live.queries != 2 {
		t.Fatalf("queries=%d want 2", live.queries)
	}
	if got == nil || len(got.Results) != 2 {
		t.Fatalf("results=%v", got)
	}
}

func TestExecuteScriptKeepsPriorResultsOnError(t *testing.T) {
	d := &stubDriver{}
	s := stubService(t, d)
	live := &stubConn{id: 1, failAfter: 1, query: fmt.Errorf("syntax")}
	s.manager.Put("p1", live)
	qs := NewQueryServiceFromConnections(s)
	got, err := qs.Execute(context.Background(), "p1", "SELECT 1; SELECT 2; SELECT 3;", "", 10, 0, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if live.queries != 2 {
		t.Fatalf("queries=%d want 2", live.queries)
	}
	if got == nil || len(got.Results) != 2 {
		t.Fatalf("results=%v", got)
	}
	if got.Results[0].Error != "" || got.Results[1].Error == "" {
		t.Fatalf("errors: %+v", got.Results)
	}
}

func TestExecuteTimeout(t *testing.T) {
	d := &stubDriver{}
	s := stubService(t, d)
	s.manager.Put("p1", &stubConn{blockQuery: true})
	qs := NewQueryServiceFromConnections(s)
	_, err := qs.Execute(context.Background(), "p1", "SELECT 1", "", 10, 0, 1, "")
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("expected timeout error, got %v", err)
	}
}

func TestEnsureOpenKeepsSessionWhenCallerCanceled(t *testing.T) {
	d := &stubDriver{}
	s := stubService(t, d)
	// A ping that fails because the caller gave up must not drop the session.
	live := &stubConn{ping: context.Canceled}
	s.manager.Put("p1", live)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.ensureOpen(ctx, "p1"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if live.closed {
		t.Fatal("healthy connection was closed after caller cancel")
	}
	if _, ok := s.manager.Get("p1"); !ok {
		t.Fatal("connection was removed from the manager")
	}
}
