//go:build integration

package app

// Integration test of reconnect/retry behaviour against a real PostgreSQL.
// It drives QueryService the same way the query tab does and kills the app's
// backend with pg_terminate_backend to simulate a lost connection.
//
// Run (see docs/development.md, "Integration tests"):
//
//	docker compose -f .docker/docker-compose.yaml up -d
//	go test -tags integration -count=1 -run Integration -v ./internal/app/
//
// Connection: PGHOST, PGPORT, PGUSER, PGPASSWORD, PGDATABASE (defaults match
// the Compose file). The user needs CREATEDB: the test creates and drops its
// own database, so it only terminates sessions it opened itself.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zalando/go-keyring"

	"lotustab/internal/core/connection"
	"lotustab/internal/core/driver"
	"lotustab/internal/drivers/postgres"
	"lotustab/internal/secrets"
	"lotustab/internal/storage"
)

const (
	itDatabase = "lotustab_it"
	itTable    = "retry_check"
	// itSleep is a distinctive pg_sleep argument, so the killer only finds
	// statements started by this test.
	itSleep = "pg_sleep(19.731)"
)

func itEnv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func itParams(database string) map[string]string {
	return map[string]string{
		"host":     itEnv("PGHOST", "127.0.0.1"),
		"port":     itEnv("PGPORT", "5432"),
		"user":     itEnv("PGUSER", "postgres"),
		"database": database,
		"sslmode":  "disable",
	}
}

type pgIntegration struct {
	t     *testing.T
	qs    *QueryService
	admin driver.Conn // connected to PGDATABASE, never to itDatabase
}

func newPGIntegration(t *testing.T) *pgIntegration {
	t.Helper()
	password := itEnv("PGPASSWORD", "postgres")
	admin, err := postgres.New().Open(context.Background(), driver.ConnConfig{
		Params:   itParams(itEnv("PGDATABASE", "lotustab")),
		Password: password,
	})
	if err != nil {
		t.Fatalf("connect to PostgreSQL (start it with `docker compose -f .docker/docker-compose.yaml up -d`, override PGHOST/PGPORT/...): %v", err)
	}
	t.Cleanup(func() { _ = admin.Close() })

	it := &pgIntegration{t: t, admin: admin}
	it.exec("", "DROP DATABASE IF EXISTS "+itDatabase+" WITH (FORCE)")
	it.exec("", "CREATE DATABASE "+itDatabase)
	t.Cleanup(func() { it.exec("", "DROP DATABASE IF EXISTS "+itDatabase+" WITH (FORCE)") })
	it.exec(itDatabase, "CREATE TABLE "+itTable+" (id serial PRIMARY KEY, at timestamptz DEFAULT now())")

	reg := driver.NewRegistry()
	if err := reg.Register(postgres.New()); err != nil {
		t.Fatal(err)
	}
	store := storage.NewAt(filepath.Join(t.TempDir(), "connections.json"))
	if err := store.Upsert(connection.Profile{ID: "p1", Name: "integration", DriverID: "postgres", Params: itParams(itDatabase)}); err != nil {
		t.Fatal(err)
	}
	keyring.MockInit() // in-memory keychain: never touches the real one
	sec := secrets.New()
	if err := sec.Set("p1", secrets.KindPassword, password); err != nil {
		t.Fatal(err)
	}
	it.qs = NewQueryServiceFromConnections(NewConnectionsService(reg, store, sec, connection.NewManager(), nil))
	return it
}

// exec runs SQL on the admin connection. A non-empty database opens a
// short-lived connection for that call only, so it leaves no session in itDatabase.
func (it *pgIntegration) exec(database, sql string) *driver.QueryResult {
	it.t.Helper()
	conn := it.admin
	if database != "" {
		var err error
		conn, err = postgres.New().Open(context.Background(), driver.ConnConfig{
			Params:   itParams(database),
			Password: itEnv("PGPASSWORD", "postgres"),
		})
		if err != nil {
			it.t.Fatalf("connect to %s: %v", database, err)
		}
		defer conn.Close()
	}
	r, err := conn.Query(context.Background(), sql, "", 100, 0)
	if err != nil {
		it.t.Fatalf("%s: %v", sql, err)
	}
	return r
}

func (it *pgIntegration) count() int64 {
	it.t.Helper()
	return it.exec(itDatabase, "SELECT count(*) FROM "+itTable).Rows[0][0].(int64)
}

// terminate kills the app's sessions in itDatabase whose query matches like
// and returns how many it killed.
func (it *pgIntegration) terminate(like string) int64 {
	it.t.Helper()
	r := it.exec("", `SELECT count(pg_terminate_backend(pid)) FROM pg_stat_activity
		WHERE datname = '`+itDatabase+`' AND backend_type = 'client backend' AND query LIKE '`+like+`'`)
	return r.Rows[0][0].(int64)
}

func (it *pgIntegration) run(sql string, timeoutSeconds int) (*driver.QueryBatch, error) {
	return it.qs.Execute(context.Background(), "p1", sql, "", 100, 0, timeoutSeconds, "")
}

// runKilled starts sql (which must contain itSleep) and terminates its backend
// once the sleep is running.
func (it *pgIntegration) runKilled(sql string) (*driver.QueryBatch, error) {
	it.t.Helper()
	type res struct {
		b   *driver.QueryBatch
		err error
	}
	ch := make(chan res, 1)
	go func() { b, err := it.run(sql, 0); ch <- res{b, err} }()
	deadline := time.Now().Add(5 * time.Second)
	for it.terminate("%"+itSleep+"%") == 0 {
		if time.Now().After(deadline) {
			it.t.Fatal("statement with " + itSleep + " never started")
		}
		time.Sleep(50 * time.Millisecond)
	}
	r := <-ch
	return r.b, r.err
}

func logResults(t *testing.T, b *driver.QueryBatch) {
	t.Helper()
	for _, r := range b.Results {
		t.Logf("stmt %d: %q error=%q", r.Index, r.SQL, r.Error)
	}
}

func TestIntegrationPostgresReconnect(t *testing.T) {
	it := newPGIntegration(t)

	t.Run("sql error is not a lost connection", func(t *testing.T) {
		_, err := it.run("SELECT geofence FROM pg_class", 0)
		t.Logf("err: %v", err)
		if err == nil || strings.Contains(err.Error(), "connection lost") || !strings.Contains(err.Error(), "42703") {
			t.Fatalf("want plain SQLSTATE 42703 error, got %v", err)
		}
	})

	t.Run("killed insert is not retried", func(t *testing.T) {
		before := it.count()
		_, err := it.runKilled("INSERT INTO " + itTable + " (at) SELECT now() FROM " + itSleep)
		t.Logf("err: %v", err)
		if err == nil || !strings.Contains(err.Error(), "may have been executed") || !strings.Contains(err.Error(), "57P01") {
			t.Fatalf("want maybe-executed 57P01 error, got %v", err)
		}
		if got := it.count(); got != before {
			t.Fatalf("rows %d -> %d, want unchanged", before, got)
		}
	})

	t.Run("script does not re-run executed statements", func(t *testing.T) {
		before := it.count()
		b, err := it.runKilled("INSERT INTO " + itTable + " DEFAULT VALUES; SELECT " + itSleep + "; SELECT 'not reached'")
		if err != nil {
			t.Fatal(err)
		}
		logResults(t, b)
		if len(b.Results) != 2 || b.Results[0].Error != "" || !strings.Contains(b.Results[1].Error, "may have been executed") {
			t.Fatalf("results: %+v", b.Results)
		}
		if got := it.count(); got != before+1 {
			t.Fatalf("rows %d -> %d, want +1 (script re-run would give +2)", before, got)
		}
	})

	t.Run("killed transaction is rolled back", func(t *testing.T) {
		before := it.count()
		b, err := it.runKilled("BEGIN; INSERT INTO " + itTable + " DEFAULT VALUES; SELECT " + itSleep + "; COMMIT")
		if err != nil {
			t.Fatal(err)
		}
		logResults(t, b)
		if len(b.Results) != 3 || !strings.Contains(b.Results[2].Error, "may have been executed") {
			t.Fatalf("results: %+v", b.Results)
		}
		if got := it.count(); got != before {
			t.Fatalf("rows %d -> %d, want unchanged", before, got)
		}
	})

	t.Run("reads recover after all app sessions are killed", func(t *testing.T) {
		if _, err := it.run("SELECT 1", 0); err != nil { // warm the app pool
			t.Fatal(err)
		}
		t.Logf("terminated app sessions: %d", it.terminate("%"))
		page, err := it.qs.BrowseTable(context.Background(), "p1", driver.TableBrowseRequest{Schema: "public", Name: itTable, Limit: 10})
		if err != nil {
			t.Fatalf("browse after kill: %v", err)
		}
		t.Logf("browse ok: %d rows", len(page.Rows))
		if _, err := it.run("SELECT 1", 0); err != nil {
			t.Fatalf("select after kill: %v", err)
		}
	})

	t.Run("timeout", func(t *testing.T) {
		_, err := it.run("SELECT pg_sleep(10)", 2)
		if err == nil || err.Error() != "query timed out after 2 seconds" {
			t.Fatalf("got %v", err)
		}
	})

	t.Run("script timeout", func(t *testing.T) {
		b, err := it.run("SELECT 1; SELECT pg_sleep(10)", 2)
		if err != nil {
			t.Fatal(err)
		}
		logResults(t, b)
		if len(b.Results) != 2 || b.Results[1].Error != "query timed out after 2 seconds" {
			t.Fatalf("results: %+v", b.Results)
		}
	})

	t.Run("script cancel", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(time.Second, cancel)
		b, err := it.qs.Execute(ctx, "p1", "SELECT 1; SELECT pg_sleep(10)", "", 100, 0, 0, "")
		if err != nil {
			t.Fatal(err)
		}
		logResults(t, b)
		if len(b.Results) != 2 || b.Results[1].Error != "query was cancelled" {
			t.Fatalf("results: %+v", b.Results)
		}
	})
}
