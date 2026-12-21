//go:build integration

package mysql

import (
	"context"
	"testing"
	"time"

	"lotustab/internal/core/driver"
)

// Session state must not reach later queries. Setup as in
// integration_import_test.go; the profile has no default database.
func TestIntegrationSessionState(t *testing.T) {
	c := openImportIT(t)
	ctx := context.Background()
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
	noDatabase := func(after string) {
		t.Helper()
		for i := 0; i < 6; i++ {
			if got := query("SELECT DATABASE()", ""); got != nil {
				t.Fatalf("after %s: current database = %v, want none", after, got)
			}
		}
	}

	if got := query("SELECT DATABASE()", importITDatabase); got != importITDatabase {
		t.Fatalf("database = %v", got)
	}
	noDatabase("a query in another database")

	short, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	if _, err := c.Query(short, "SELECT SLEEP(5)", importITDatabase, 10, 0); err == nil {
		t.Fatal("expected a timeout")
	}
	cancel()
	noDatabase("a timed out query")

	query("USE "+importITDatabase, "")
	noDatabase("USE")

	id := query("SELECT CONNECTION_ID()", importITDatabase)
	if got := query("SELECT CONNECTION_ID()", importITDatabase); got != id {
		t.Fatalf("connection to another database is not reused: %v, %v", id, got)
	}

	for _, database := range []string{"", importITDatabase} {
		err := c.WithSession(ctx, database, func(s driver.ScriptSession) error {
			return driver.RunScript(ctx, s, []string{"USE mysql", "SET FOREIGN_KEY_CHECKS = 0", "SET @leak = 1"}, 10, nil)
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := query("SELECT CONCAT(@@FOREIGN_KEY_CHECKS, ':', COALESCE(DATABASE(), ''), ':', COALESCE(@leak, ''))", database); got != "1:"+database+":" {
			t.Fatalf("script state leaked: %v", got)
		}
	}

	if _, err := c.Query(ctx, "SELECT 1", "lotustab_missing", 10, 0); err == nil {
		t.Fatal("expected unknown database error")
	} else if got := (&Driver{}).ClassifyError(err); got != driver.ConnOK {
		t.Fatalf("unknown database classified as %v: %v", got, err)
	}
}
