//go:build integration

package postgres

// Session state and per-database pools against a real PostgreSQL. Uses the same
// PG* variables and defaults as internal/app/integration_postgres_test.go; the
// test creates and drops its own database, lotustab_pool_it.

import (
	"context"
	"os"
	"sync"
	"testing"

	"lotustab/internal/core/driver"
)

const poolITDatabase = "lotustab_pool_it"

func TestIntegrationSessionState(t *testing.T) {
	env := func(key, def string) string {
		if v := os.Getenv(key); v != "" {
			return v
		}
		return def
	}
	ctx := context.Background()
	opened, err := New().Open(ctx, driver.ConnConfig{
		Params: map[string]string{
			"host": env("PGHOST", "127.0.0.1"), "port": env("PGPORT", "5432"), "user": env("PGUSER", "postgres"),
			"database": env("PGDATABASE", "lotustab"), "sslmode": "disable",
		},
		Password: env("PGPASSWORD", "postgres"),
	})
	if err != nil {
		t.Fatal(err)
	}
	c := opened.(*conn)
	defer c.Close()
	query := func(sql, database string) any {
		t.Helper()
		r, err := c.Query(ctx, sql, database, 10, 0)
		if err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		if len(r.Rows) == 0 {
			return nil
		}
		return r.Rows[0][0]
	}
	query("DROP DATABASE IF EXISTS "+poolITDatabase, "")
	query("CREATE DATABASE "+poolITDatabase, "")
	dropped := false
	defer func() {
		if !dropped {
			_, _ = c.Query(ctx, "DROP DATABASE IF EXISTS "+poolITDatabase+" WITH (FORCE)", "", 1, 0)
		}
	}()

	// Concurrent first use opens one pool.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.Query(ctx, "SELECT 1", poolITDatabase, 10, 0); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if n := len(c.others.list()); n != 1 {
		t.Fatalf("pools = %d, want 1", n)
	}
	first, _ := c.poolFor(ctx, poolITDatabase)
	if again, _ := c.poolFor(ctx, poolITDatabase); first != again {
		t.Fatal("pool is not reused")
	}
	if got := query("SELECT current_database()", poolITDatabase); got != poolITDatabase {
		t.Fatalf("database = %v", got)
	}

	for _, database := range []string{"", poolITDatabase} {
		want := query("SHOW search_path", database)
		err := c.WithSession(ctx, database, func(s driver.ScriptSession) error {
			return driver.RunScript(ctx, s, []string{"SET search_path = pg_catalog", "CREATE TEMP TABLE leak (id int)"}, 10, nil)
		})
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 6; i++ {
			if got := query("SHOW search_path", database); got != want {
				t.Fatalf("search_path leaked: %v, want %v", got, want)
			}
		}
		if got := query("SELECT to_regclass('pg_temp.leak')::text", database); got != nil {
			t.Fatalf("temporary table leaked: %v", got)
		}
	}

	// The cached pool holds idle sessions; they must not block DROP DATABASE.
	query("SELECT 1", poolITDatabase)
	query("DROP DATABASE "+poolITDatabase, "")
	dropped = true
	if _, err := c.Query(ctx, "SELECT 1", poolITDatabase, 10, 0); err == nil {
		t.Fatal("expected an error for a dropped database")
	}
	query("SELECT 1", "")
}
