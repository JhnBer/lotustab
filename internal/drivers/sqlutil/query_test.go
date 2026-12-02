package sqlutil

import (
	"context"
	"database/sql"
	sqldriver "database/sql/driver"
	"errors"
	"fmt"
	"io"
	"testing"
)

type fakeResult struct {
	n int64
}

func (f fakeResult) LastInsertId() (int64, error) { return 0, nil }
func (f fakeResult) RowsAffected() (int64, error) { return f.n, nil }

type fakeDB struct {
	queries  int
	execs    int
	affected int64
	queryErr error
	execErr  error
}

func (f *fakeDB) QueryContext(context.Context, string, ...any) (*sql.Rows, error) {
	f.queries++
	if f.queryErr != nil {
		return nil, f.queryErr
	}
	return nil, fmt.Errorf("no rows")
}

func (f *fakeDB) ExecContext(context.Context, string, ...any) (sql.Result, error) {
	f.execs++
	if f.execErr != nil {
		return nil, f.execErr
	}
	return fakeResult{n: f.affected}, nil
}

func TestQueryExecsDML(t *testing.T) {
	db := &fakeDB{affected: 7}
	got, err := Query(context.Background(), db, "INSERT INTO t VALUES (1)", 100)
	if err != nil {
		t.Fatal(err)
	}
	if db.queries != 0 || db.execs != 1 {
		t.Fatalf("queries=%d execs=%d", db.queries, db.execs)
	}
	if got.RowsAffected != 7 || !got.AffectedKnown {
		t.Fatalf("affected=%d known=%v", got.RowsAffected, got.AffectedKnown)
	}
}

func TestQueryExecsUpdateZeroKnown(t *testing.T) {
	db := &fakeDB{affected: 0}
	got, err := Query(context.Background(), db, "UPDATE t SET a = 1 WHERE false", 100)
	if err != nil {
		t.Fatal(err)
	}
	if db.execs != 1 || got.RowsAffected != 0 || !got.AffectedKnown {
		t.Fatalf("execs=%d affected=%d known=%v", db.execs, got.RowsAffected, got.AffectedKnown)
	}
}

func TestQueryBeginNotKnown(t *testing.T) {
	db := &fakeDB{affected: 0}
	got, err := Query(context.Background(), db, "BEGIN", 100)
	if err != nil {
		t.Fatal(err)
	}
	if db.queries != 0 || db.execs != 1 {
		t.Fatalf("queries=%d execs=%d", db.queries, db.execs)
	}
	if got.AffectedKnown {
		t.Fatal("BEGIN should not report affected")
	}
}

func TestQueryCommentThenInsert(t *testing.T) {
	db := &fakeDB{affected: 1}
	got, err := Query(context.Background(), db, "-- setup\nINSERT INTO t VALUES (1)", 100)
	if err != nil {
		t.Fatal(err)
	}
	if db.queries != 0 || db.execs != 1 || !got.AffectedKnown {
		t.Fatalf("queries=%d execs=%d known=%v", db.queries, db.execs, got.AffectedKnown)
	}
}

// A failed row-returning statement must not be re-run through Exec: it may
// already have had side effects. Exec would succeed here, so a fallback would
// turn the error into a fake success.
func TestQueryRowVerbErrorDoesNotFallBackToExec(t *testing.T) {
	for _, q := range []string{
		"SELECT 1",
		"WITH t AS (SELECT 1) SELECT * FROM t",
		"CALL proc()",
		"SELECT fn_with_side_effects()",
		"-- note\nSELECT 1",
	} {
		t.Run(q, func(t *testing.T) {
			queryErr := errors.New("driver query")
			db := &fakeDB{queryErr: queryErr}
			got, err := Query(context.Background(), db, q, 100)
			if !errors.Is(err, queryErr) {
				t.Fatalf("err=%v, want query error", err)
			}
			if got != nil {
				t.Fatalf("result=%+v, want nil", got)
			}
			if db.queries != 1 || db.execs != 0 {
				t.Fatalf("queries=%d execs=%d", db.queries, db.execs)
			}
		})
	}
}

func TestScanRowsColumnsError(t *testing.T) {
	db := sql.OpenDB(stubConnector{})
	defer db.Close()
	rows, err := db.QueryContext(context.Background(), "SELECT 1")
	if err != nil {
		t.Fatal(err)
	}
	// Columns() fails on closed rows.
	_ = rows.Close()
	got, err := scanRows(rows, 100)
	if err == nil {
		t.Fatalf("expected error, got result %+v", got)
	}
}

// stubConnector is a minimal database/sql driver that yields a real *sql.Rows.
type stubConnector struct{}

func (stubConnector) Connect(context.Context) (sqldriver.Conn, error) { return stubConn{}, nil }
func (stubConnector) Driver() sqldriver.Driver                        { return nil }

type stubConn struct{}

func (stubConn) Prepare(string) (sqldriver.Stmt, error) { return nil, errors.New("not supported") }
func (stubConn) Close() error                           { return nil }
func (stubConn) Begin() (sqldriver.Tx, error)           { return nil, errors.New("not supported") }
func (stubConn) QueryContext(context.Context, string, []sqldriver.NamedValue) (sqldriver.Rows, error) {
	return &stubRows{}, nil
}

type stubRows struct{}

func (*stubRows) Columns() []string                 { return []string{"a"} }
func (*stubRows) Close() error                      { return nil }
func (*stubRows) Next(dest []sqldriver.Value) error { return io.EOF }
