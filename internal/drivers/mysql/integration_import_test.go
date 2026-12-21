//go:build integration

package mysql

// Integration test of SQL script import against a real MySQL.
//
//	docker run -d --rm --name lotustab-mysql -e MYSQL_ROOT_PASSWORD=test -p 127.0.0.1:13306:3306 mysql:8.4
//	MYSQL_HOST=127.0.0.1 MYSQL_PORT=13306 MYSQL_PASSWORD=test \
//	  go test -tags integration -count=1 -run Integration -v ./internal/drivers/mysql/
//
// Skipped unless MYSQL_HOST is set. The test creates and drops its own
// database, lotustab_import_it.

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"

	"lotustab/internal/core/driver"
)

const importITDatabase = "lotustab_import_it"

func openImportIT(t *testing.T) *conn {
	t.Helper()
	host := os.Getenv("MYSQL_HOST")
	if host == "" {
		t.Skip("MYSQL_HOST is not set")
	}
	port := os.Getenv("MYSQL_PORT")
	if port == "" {
		port = defaultPort
	}
	user := os.Getenv("MYSQL_USER")
	if user == "" {
		user = "root"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cfg := driver.ConnConfig{
		Params:   map[string]string{"host": host, "port": port, "user": user},
		Password: os.Getenv("MYSQL_PASSWORD"),
	}
	var c driver.Conn
	var err error
	// A fresh container needs a few seconds before it accepts connections.
	for ctx.Err() == nil {
		if c, err = New().Open(ctx, cfg); err == nil {
			break
		}
		time.Sleep(time.Second)
	}
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	mc := c.(*conn)
	exec(t, mc.db, "DROP DATABASE IF EXISTS "+importITDatabase)
	exec(t, mc.db, "CREATE DATABASE "+importITDatabase)
	t.Cleanup(func() {
		exec(t, mc.db, "DROP DATABASE IF EXISTS "+importITDatabase)
		_ = mc.Close()
	})
	return mc
}

func exec(t *testing.T, db *sql.DB, q string) {
	t.Helper()
	if _, err := db.Exec(q); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func count(t *testing.T, db *sql.DB, q string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(q).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

const importITScript = `-- mysqldump-style header
/*!40101 SET NAMES utf8mb4 */;
/*!40014 SET @OLD_FOREIGN_KEY_CHECKS=@@FOREIGN_KEY_CHECKS, FOREIGN_KEY_CHECKS=0 */;
DROP TABLE IF EXISTS child;
CREATE TABLE child (id int PRIMARY KEY, parent_id int, note varchar(50),
  FOREIGN KEY (parent_id) REFERENCES parent (id));
CREATE TABLE parent (id int PRIMARY KEY);
INSERT INTO child VALUES (1, 1, 'a;b'), (2, 1, 'it\'s'), (3, 1, 'привет');
INSERT INTO parent VALUES (1);
DELIMITER ;;
CREATE TRIGGER child_bi BEFORE INSERT ON child FOR EACH ROW BEGIN
  SET NEW.note = UPPER(NEW.note);
END ;;
DELIMITER ;
INSERT INTO child VALUES (4, 1, 'upper');
`

func TestIntegrationImportScript(t *testing.T) {
	c := openImportIT(t)
	ctx := context.Background()

	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	_, _ = zw.Write([]byte(importITScript))
	_ = zw.Close()
	zr, err := gzip.NewReader(&gz)
	if err != nil {
		t.Fatal(err)
	}

	var progressCalls int
	res, err := c.ImportScript(ctx, driver.ImportScriptRequest{Script: zr, Database: importITDatabase}, func(driver.ImportProgress) {
		progressCalls++
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Failed != 0 || res.Stopped || res.Statements != 9 || progressCalls != 9 {
		t.Fatalf("result = %+v, progress calls = %d", res, progressCalls)
	}
	if n := count(t, c.db, "SELECT COUNT(*) FROM "+importITDatabase+".child"); n != 4 {
		t.Fatalf("child rows = %d", n)
	}
	var note string
	if err := c.db.QueryRow("SELECT note FROM " + importITDatabase + ".child WHERE id = 4").Scan(&note); err != nil || note != "UPPER" {
		t.Fatalf("trigger note = %q, %v", note, err)
	}
	if err := c.db.QueryRow("SELECT note FROM " + importITDatabase + ".child WHERE id = 3").Scan(&note); err != nil || note != "привет" {
		t.Fatalf("utf8 note = %q, %v", note, err)
	}
	// The import session set FOREIGN_KEY_CHECKS=0; pooled sessions must not see it.
	for i := 0; i < 8; i++ {
		if n := count(t, c.db, "SELECT @@FOREIGN_KEY_CHECKS"); n != 1 {
			t.Fatalf("FOREIGN_KEY_CHECKS leaked into the pool: %d", n)
		}
	}
}

func TestIntegrationImportScriptErrors(t *testing.T) {
	c := openImportIT(t)
	ctx := context.Background()
	script := "CREATE TABLE t (id int PRIMARY KEY);\nINSERT INTO t VALUES (1);\nINSERT INTO t VALUES (1);\nINSERT INTO t VALUES (2);\nBEGIN;\nINSERT INTO t VALUES (3);\n"

	res, err := c.ImportScript(ctx, driver.ImportScriptRequest{Script: strings.NewReader(script), Database: importITDatabase}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Stopped || res.Statements != 2 || res.Failed != 1 || len(res.Errors) != 1 || res.Errors[0].Index != 3 {
		t.Fatalf("stop-on-error result = %+v", res)
	}

	exec(t, c.db, "DROP TABLE "+importITDatabase+".t")
	res, err = c.ImportScript(ctx, driver.ImportScriptRequest{Script: strings.NewReader(script), Database: importITDatabase, ContinueOnError: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Stopped || res.Statements != 5 || res.Failed != 1 {
		t.Fatalf("continue result = %+v", res)
	}
	// The script left BEGIN open; the discarded session rolls row 3 back.
	if n := count(t, c.db, "SELECT COUNT(*) FROM "+importITDatabase+".t"); n != 2 {
		t.Fatalf("rows = %d, want 2", n)
	}
}

func TestIntegrationImportScriptReplaceTables(t *testing.T) {
	c := openImportIT(t)
	ctx := context.Background()
	db := importITDatabase
	exec(t, c.db, "CREATE TABLE "+db+".parent (id int PRIMARY KEY, old int)")
	exec(t, c.db, "CREATE TABLE "+db+".child (id int PRIMARY KEY, parent_id int, FOREIGN KEY (parent_id) REFERENCES "+db+".parent (id))")
	exec(t, c.db, "CREATE TABLE "+db+".untouched (id int PRIMARY KEY)")
	exec(t, c.db, "INSERT INTO "+db+".parent VALUES (1, 1), (2, 2)")
	exec(t, c.db, "INSERT INTO "+db+".child VALUES (1, 1)")
	exec(t, c.db, "INSERT INTO "+db+".untouched VALUES (1)")
	// No DROP TABLE, foreign key checks on, and parent created twice.
	script := "CREATE TABLE `parent` (id int PRIMARY KEY);\n" +
		"INSERT INTO parent VALUES (10);\n" +
		"CREATE TABLE IF NOT EXISTS `" + db + "`.`parent` (id int PRIMARY KEY);\n" +
		"INSERT INTO parent VALUES (11);\n"
	run := func(replace bool) *driver.ImportResult {
		t.Helper()
		res, err := c.ImportScript(ctx, driver.ImportScriptRequest{Script: strings.NewReader(script), Database: db, ReplaceTables: replace}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}

	if res := run(false); !res.Stopped || res.Statements != 0 {
		t.Fatalf("default result = %+v", res)
	}
	if n := count(t, c.db, "SELECT SUM(old) FROM "+db+".parent"); n != 3 {
		t.Fatalf("default import changed parent: %d", n)
	}

	if res := run(true); res.Failed != 0 || res.Statements != 4 {
		t.Fatalf("replace result = %+v", res)
	}
	if n := count(t, c.db, "SELECT SUM(id) FROM "+db+".parent"); n != 21 {
		t.Fatalf("parent ids sum = %d, want 21", n)
	}
	for _, table := range []string{"child", "untouched"} {
		if n := count(t, c.db, "SELECT COUNT(*) FROM "+db+"."+table); n != 1 {
			t.Fatalf("%s rows = %d, want 1", table, n)
		}
	}
	// Checks are restored inside the session: an orphan row is still rejected.
	script = "CREATE TABLE parent (id int PRIMARY KEY);\nINSERT INTO child VALUES (2, 999);\n"
	if res := run(true); res.Statements != 1 || res.Failed != 1 {
		t.Fatalf("foreign key checks not restored: %+v", res)
	}
}

func TestIntegrationImportScriptCancel(t *testing.T) {
	c := openImportIT(t)
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, err := c.ImportScript(ctx, driver.ImportScriptRequest{Script: strings.NewReader("SELECT SLEEP(30);\nSELECT 1;\n")}, nil)
	if err == nil {
		t.Fatal("expected cancellation error")
	}
	if time.Since(started) > 10*time.Second {
		t.Fatalf("cancel took %s", time.Since(started))
	}
}
