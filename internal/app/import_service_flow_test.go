package app

import (
	"compress/gzip"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lotustab/internal/core/driver"
)

// importDriver is a stub driver that reports SQL import support.
type importDriver struct{ stubDriver }

func (d *importDriver) ImportFormats() []string { return []string{driver.ImportFormatSQL} }

// importConn records what ImportScript received and reports one statement
// per non-empty script line.
type importConn struct {
	stubConn
	script  string
	req     driver.ImportScriptRequest
	calls   int
	started chan struct{}
	block   bool
	result  *driver.ImportResult
}

func (c *importConn) ImportScript(ctx context.Context, req driver.ImportScriptRequest, progress func(driver.ImportProgress)) (*driver.ImportResult, error) {
	c.calls++
	c.req = req
	raw, err := io.ReadAll(req.Script)
	if err != nil {
		return nil, err
	}
	c.script = string(raw)
	if c.started != nil {
		close(c.started)
	}
	if c.block {
		<-ctx.Done()
		return &driver.ImportResult{Statements: 1}, ctx.Err()
	}
	if c.result != nil {
		return c.result, nil
	}
	var n int64
	for _, line := range strings.Split(c.script, "\n") {
		if strings.TrimSpace(line) != "" {
			n++
			progress(driver.ImportProgress{Statements: n, Statement: line})
		}
	}
	return &driver.ImportResult{Statements: n}, nil
}

func writeScript(t *testing.T, name, script string, gz bool) (string, int64) {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	var w io.Writer = f
	var zw *gzip.Writer
	if gz {
		zw = gzip.NewWriter(f)
		w = zw
	}
	if _, err := io.WriteString(w, script); err != nil {
		t.Fatal(err)
	}
	if zw != nil {
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return path, info.Size()
}

func importService(t *testing.T, d driver.Driver) (*ImportService, *ConnectionsService) {
	t.Helper()
	conns := stubService(t, d)
	return NewImportService(conns), conns
}

func TestImportSQLRunsGzipScriptOnLiveConnection(t *testing.T) {
	s, conns := importService(t, &importDriver{})
	conn := &importConn{}
	conns.manager.Put("p1", conn)
	const script = "CREATE TABLE t (id int);\nINSERT INTO t VALUES (1);\n"
	path, size := writeScript(t, "dump.sql.gz", script, true)

	res, err := s.ImportSQL(context.Background(), ImportRequest{
		ProfileID:       "p1",
		Database:        " shop ",
		Path:            path,
		ContinueOnError: true,
		ReplaceTables:   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if conn.script != script {
		t.Fatalf("driver got script %q", conn.script)
	}
	if conn.req.Database != "shop" || !conn.req.ContinueOnError || !conn.req.ReplaceTables {
		t.Fatalf("driver got request %+v", conn.req)
	}
	if res.Statements != 2 || res.Canceled || res.Stopped {
		t.Fatalf("result = %+v", res)
	}
	if res.Bytes != size {
		t.Fatalf("bytes = %d, want file size %d", res.Bytes, size)
	}
	if res.Errors == nil {
		t.Fatal("errors must be an empty list, not null, for the frontend")
	}
}

func TestImportSQLPassesStatementErrors(t *testing.T) {
	s, conns := importService(t, &importDriver{})
	conns.manager.Put("p1", &importConn{result: &driver.ImportResult{
		Statements: 3,
		Failed:     1,
		Stopped:    true,
		Errors:     []driver.ImportError{{Index: 4, Statement: "INSERT", Message: "duplicate"}},
	}})
	path, _ := writeScript(t, "dump.sql", "SELECT 1;\n", false)

	res, err := s.ImportSQL(context.Background(), ImportRequest{ProfileID: "p1", Path: path})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Stopped || res.Failed != 1 || len(res.Errors) != 1 || res.Errors[0].Message != "duplicate" {
		t.Fatalf("result = %+v", res)
	}
}

func TestImportSQLRequiresLiveConnection(t *testing.T) {
	d := &importDriver{}
	s, _ := importService(t, d)
	path, _ := writeScript(t, "dump.sql", "SELECT 1;\n", false)

	if s.CanImport("p1") || s.HasImportableConnection() {
		t.Fatal("import offered without a live connection")
	}
	_, err := s.ImportSQL(context.Background(), ImportRequest{ProfileID: "p1", Path: path})
	if err == nil || !strings.Contains(err.Error(), "connect") {
		t.Fatalf("err = %v", err)
	}
	if d.openCount() != 0 {
		t.Fatal("import must not open a connection on its own")
	}
}

func TestImportSQLRejectsDriverWithoutImport(t *testing.T) {
	s, conns := importService(t, &stubDriver{})
	conns.manager.Put("p1", &stubConn{})
	path, _ := writeScript(t, "dump.sql", "SELECT 1;\n", false)

	if s.CanImport("p1") || s.HasImportableConnection() {
		t.Fatal("import offered for a driver without ImportFormats")
	}
	if _, err := s.ImportSQL(context.Background(), ImportRequest{ProfileID: "p1", Path: path}); err == nil {
		t.Fatal("expected unsupported error")
	}
}

func TestImportSQLCanImportFollowsConnection(t *testing.T) {
	s, conns := importService(t, &importDriver{})
	conns.manager.Put("p1", &importConn{})
	if !s.CanImport("p1") || !s.HasImportableConnection() {
		t.Fatal("live import connection not reported")
	}
	if err := conns.manager.Remove("p1"); err != nil {
		t.Fatal(err)
	}
	if s.CanImport("p1") || s.HasImportableConnection() {
		t.Fatal("import still offered after disconnect")
	}
}

func TestImportSQLValidatesRequest(t *testing.T) {
	s, conns := importService(t, &importDriver{})
	conns.manager.Put("p1", &importConn{})
	for name, req := range map[string]ImportRequest{
		"no profile": {Path: "/tmp/x.sql"},
		"no path":    {ProfileID: "p1"},
		"missing":    {ProfileID: "p1", Path: filepath.Join(t.TempDir(), "missing.sql")},
	} {
		if _, err := s.ImportSQL(context.Background(), req); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestImportSQLCancelAndSingleRun(t *testing.T) {
	s, conns := importService(t, &importDriver{})
	conn := &importConn{block: true, started: make(chan struct{})}
	conns.manager.Put("p1", conn)
	path, _ := writeScript(t, "dump.sql", "SELECT SLEEP(10);\n", false)

	ctx, cancel := context.WithCancel(context.Background())
	type outcome struct {
		res *ImportResult
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		res, err := s.ImportSQL(ctx, ImportRequest{ProfileID: "p1", Path: path})
		done <- outcome{res, err}
	}()
	select {
	case <-conn.started:
	case <-time.After(5 * time.Second):
		t.Fatal("import did not start")
	}

	if _, err := s.ImportSQL(context.Background(), ImportRequest{ProfileID: "p1", Path: path}); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("second import err = %v", err)
	}

	cancel()
	var got outcome
	select {
	case got = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("cancel did not stop the import")
	}
	if got.err != nil || got.res == nil || !got.res.Canceled || got.res.Statements != 1 {
		t.Fatalf("canceled outcome = %+v, %v", got.res, got.err)
	}

	// The busy flag is released: a new import runs.
	conn.block = false
	conn.started = nil
	if _, err := s.ImportSQL(context.Background(), ImportRequest{ProfileID: "p1", Path: path}); err != nil {
		t.Fatalf("import after cancel: %v", err)
	}
	if conn.calls != 2 {
		t.Fatalf("driver calls = %d, want 2", conn.calls)
	}
}
