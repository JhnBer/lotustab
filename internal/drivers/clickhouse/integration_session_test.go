//go:build integration

package clickhouse

// Session state must not reach later queries, against a real ClickHouse.
//
//	docker run -d --rm --name lotustab-clickhouse -p 127.0.0.1:19000:9000 clickhouse/clickhouse-server:22.8-alpine
//	CLICKHOUSE_HOST=127.0.0.1 CLICKHOUSE_PORT=19000 \
//	  go test -tags integration -count=1 -run Integration -v ./internal/drivers/clickhouse/
//
// Skipped unless CLICKHOUSE_HOST is set. Reads only.

import (
	"context"
	"os"
	"testing"
	"time"

	"lotustab/internal/core/driver"
)

func TestIntegrationSessionState(t *testing.T) {
	host := os.Getenv("CLICKHOUSE_HOST")
	if host == "" {
		t.Skip("CLICKHOUSE_HOST is not set")
	}
	params := map[string]string{"host": host}
	if port := os.Getenv("CLICKHOUSE_PORT"); port != "" {
		params["port"] = port
	}
	ctx := context.Background()
	var c driver.Conn
	var err error
	for i := 0; i < 30; i++ {
		if c, err = New().Open(ctx, driver.ConnConfig{Params: params, Password: os.Getenv("CLICKHOUSE_PASSWORD")}); err == nil {
			break
		}
		time.Sleep(time.Second)
	}
	if err != nil {
		t.Fatal(err)
	}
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
	inDefault := func(after string) {
		t.Helper()
		for i := 0; i < 6; i++ {
			if got := query("SELECT currentDatabase()", ""); got != "default" {
				t.Fatalf("after %s: current database = %v", after, got)
			}
		}
	}

	if got := query("SELECT currentDatabase()", "system"); got != "system" {
		t.Fatalf("database = %v", got)
	}
	inDefault("a query in another database")
	query("USE system", "")
	inDefault("USE")
	err = c.WithSession(ctx, "", func(s driver.ScriptSession) error {
		return driver.RunScript(ctx, s, []string{"USE system", "SET max_threads = 1"}, 10, nil)
	})
	if err != nil {
		t.Fatal(err)
	}
	inDefault("a script")
	if got := query("SELECT toUInt8(changed) FROM system.settings WHERE name = 'max_threads'", ""); got != uint64(0) {
		t.Fatalf("SET leaked from the script: changed = %v (%T)", got, got)
	}
	if _, err := c.Query(ctx, "SELECT 1", "lotustab_missing", 10, 0); err == nil {
		t.Fatal("expected unknown database error")
	} else if got := New().ClassifyError(err); got != driver.ConnOK {
		t.Fatalf("unknown database classified as %v: %v", got, err)
	}
}
