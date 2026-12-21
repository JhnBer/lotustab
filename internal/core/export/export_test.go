package export

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lotustab/internal/core/driver"
)

func TestSQLDumpEscapesAndBatches(t *testing.T) {
	cols := []driver.Column{{Name: "id"}, {Name: "name"}, {Name: "note"}}
	var b strings.Builder
	w := newSQLDumpWriter(&b, "`t`", DialectMySQL, cols, 2)
	if err := w.writeHeader("CREATE TABLE `t` (id int);", true, true, true, true); err != nil {
		t.Fatal(err)
	}
	if err := w.writeRow([]any{int64(1), "a'b", nil}); err != nil {
		t.Fatal(err)
	}
	if err := w.writeRow([]any{int64(2), "x", []byte{0x00, 0xff}}); err != nil {
		t.Fatal(err)
	}
	if err := w.writeRow([]any{true, "z", nil}); err != nil {
		t.Fatal(err)
	}
	if err := w.writeFooter(true); err != nil {
		t.Fatal(err)
	}
	got := b.String()
	want := []string{
		"BEGIN;",
		"DROP TABLE IF EXISTS `t`;",
		"CREATE TABLE `t` (id int);",
		"INSERT INTO `t` (`id`, `name`, `note`) VALUES",
		"(1, 'a''b', NULL),",
		"(2, 'x', X'00ff');",
		"(1, 'z', NULL);",
		"COMMIT;",
	}
	for _, part := range want {
		if !strings.Contains(got, part) {
			t.Fatalf("missing %q in\n%s", part, got)
		}
	}
}

func TestSQLDumpPostgresBool(t *testing.T) {
	var b strings.Builder
	w := newSQLDumpWriter(&b, `"t"`, DialectPostgres, []driver.Column{{Name: "ok"}}, 10)
	if err := w.writeRow([]any{true}); err != nil {
		t.Fatal(err)
	}
	if err := w.writeFooter(false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "(TRUE);") {
		t.Fatalf("got %s", b.String())
	}
}

func TestWriteInsertsNoDDL(t *testing.T) {
	cols := []driver.Column{{Name: "id"}, {Name: "name"}}
	var b strings.Builder
	if err := WriteInserts(&b, "t", DialectMySQL, cols, [][]any{
		{int64(1), "a'b"},
		{int64(2), nil},
		{int64(3), "z"},
	}, 2); err != nil {
		t.Fatal(err)
	}
	got := b.String()
	if strings.Contains(got, "BEGIN") || strings.Contains(got, "DROP") || strings.Contains(got, "CREATE") || strings.Contains(got, "COMMIT") {
		t.Fatalf("unexpected DDL/tx in\n%s", got)
	}
	want := []string{
		"INSERT INTO `t` (`id`, `name`) VALUES",
		"(1, 'a''b'),",
		"(2, NULL);",
		"(3, 'z');",
	}
	for _, part := range want {
		if !strings.Contains(got, part) {
			t.Fatalf("missing %q in\n%s", part, got)
		}
	}
}

func TestWriteInsertsRequiresTable(t *testing.T) {
	err := WriteInserts(&strings.Builder{}, "  ", DialectMySQL, nil, nil, 0)
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestJSONRowsColumnOrder(t *testing.T) {
	cols := []driver.Column{{Name: "id"}, {Name: "name"}}
	got, err := JSONRows(cols, [][]any{{int64(1), "a"}, {nil, "b"}})
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"id":1,"name":"a"},{"id":null,"name":"b"}]`
	if string(got) != want {
		t.Fatalf("got %s want %s", got, want)
	}
}

func TestJSONResultSets(t *testing.T) {
	got, err := JSONResultSets([]JSONSet{{
		Index:   1,
		SQL:     "SELECT 1",
		Columns: []driver.Column{{Name: "n"}},
		Rows:    [][]any{{int64(1)}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"index":1,"sql":"SELECT 1","rows":[{"n":1}]}]`
	if string(got) != want {
		t.Fatalf("got %s want %s", got, want)
	}
}

func TestRunChunksGzipSQL(t *testing.T) {
	dir := t.TempDir()
	rows := [][]any{
		{int64(1), "a"},
		{int64(2), "b"},
		{int64(3), "c"},
	}
	result, err := Run(t.Context(), func(fn func(cols []driver.Column, rows [][]any) error) error {
		return fn([]driver.Column{{Name: "id"}, {Name: "name"}}, rows)
	}, Options{
		Format:          FormatSQL,
		Gzip:            true,
		ChunkSize:       2,
		IncludeCreate:   true,
		IncludeDrop:     true,
		InsertBatchSize: 10,
		WrapTransaction: true,
		Dialect:         DialectMySQL,
		Table:           "users",
		DDL:             "CREATE TABLE `users` (id int);",
		OutputDir:       dir,
		FileBase:        "users_20260101",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Rows != 3 {
		t.Fatalf("rows=%d", result.Rows)
	}
	if len(result.Files) != 2 {
		t.Fatalf("files=%v", result.Files)
	}
	for _, path := range result.Files {
		if filepath.Ext(path) != ".gz" {
			t.Fatalf("expected gzip file, got %s", path)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		gr, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		var decoded strings.Builder
		if _, err := io.Copy(&decoded, gr); err != nil {
			t.Fatal(err)
		}
		_ = gr.Close()
		body := decoded.String()
		if strings.Contains(path, "_001") {
			if !strings.Contains(body, "CREATE TABLE") {
				t.Fatalf("first chunk missing CREATE: %s", body)
			}
		} else if strings.Contains(body, "CREATE TABLE") {
			t.Fatalf("later chunk should not recreate table: %s", body)
		}
		if _, err := os.Stat(path + ".part"); err == nil {
			t.Fatal("part file left behind")
		}
	}
}

func TestRunCSV(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.csv")
	result, err := Run(t.Context(), func(fn func(cols []driver.Column, rows [][]any) error) error {
		return fn([]driver.Column{{Name: "id"}, {Name: "name"}}, [][]any{{int64(1), "a,b"}, {nil, "x"}})
	}, Options{
		Format:     FormatCSV,
		Table:      "t",
		OutputPath: path,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Rows != 2 {
		t.Fatalf("rows=%d", result.Rows)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(raw)
	if !strings.Contains(got, "id,name") || !strings.Contains(got, `"a,b"`) {
		t.Fatalf("csv=%s", got)
	}
}

func TestSelectQuery(t *testing.T) {
	got := SelectQuery(DialectMySQL, "db", "", "logs", "WHERE created_at > 1;")
	want := "SELECT * FROM `db`.`logs` WHERE created_at > 1"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestCountQuery(t *testing.T) {
	got := CountQuery(DialectMySQL, "db", "", "logs", "created_at > 1;")
	want := "SELECT COUNT(*) FROM `db`.`logs` WHERE created_at > 1"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestFileBaseForTable(t *testing.T) {
	if got := FileBaseForTable("", "users"); got != "users" {
		t.Fatalf("got %q", got)
	}
	if got := FileBaseForTable("prod_", "users"); got != "prod_users" {
		t.Fatalf("got %q", got)
	}
	if got := FileBaseForTable("a b", "t-1"); got != "a_bt-1" {
		t.Fatalf("got %q", got)
	}
}

func TestRunMultiSQL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dump.sql")
	result, err := RunMulti(t.Context(), []MultiTable{
		{
			Table: "users",
			DDL:   "CREATE TABLE `users` (id int);",
			Stream: func(fn func(cols []driver.Column, rows [][]any) error) error {
				return fn([]driver.Column{{Name: "id"}}, [][]any{{int64(1)}, {int64(2)}})
			},
		},
		{
			Table: "orders",
			DDL:   "CREATE TABLE `orders` (id int);",
			Stream: func(fn func(cols []driver.Column, rows [][]any) error) error {
				return fn([]driver.Column{{Name: "id"}}, [][]any{{int64(9)}})
			},
		},
	}, Options{
		Format:          FormatSQL,
		IncludeCreate:   true,
		IncludeDrop:     true,
		InsertBatchSize: 10,
		WrapTransaction: true,
		Dialect:         DialectMySQL,
		OutputPath:      path,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Rows != 3 {
		t.Fatalf("rows=%d", result.Rows)
	}
	if len(result.Files) != 1 {
		t.Fatalf("files=%v", result.Files)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(raw)
	want := []string{
		"BEGIN;",
		"DROP TABLE IF EXISTS `users`;",
		"CREATE TABLE `users` (id int);",
		"INSERT INTO `users`",
		"DROP TABLE IF EXISTS `orders`;",
		"CREATE TABLE `orders` (id int);",
		"INSERT INTO `orders`",
		"COMMIT;",
	}
	for _, part := range want {
		if !strings.Contains(got, part) {
			t.Fatalf("missing %q in\n%s", part, got)
		}
	}
	if strings.Count(got, "BEGIN;") != 1 || strings.Count(got, "COMMIT;") != 1 {
		t.Fatalf("expected one transaction around the file:\n%s", got)
	}
}

func TestRunMultiRequiresSQL(t *testing.T) {
	_, err := RunMulti(t.Context(), []MultiTable{{
		Table: "t",
		Stream: func(fn func(cols []driver.Column, rows [][]any) error) error {
			return fn(nil, nil)
		},
	}}, Options{Format: FormatCSV, OutputPath: filepath.Join(t.TempDir(), "x.csv")}, nil)
	if err == nil || !strings.Contains(err.Error(), "SQL") {
		t.Fatalf("expected SQL-only error, got %v", err)
	}
}

func TestRunSchemaCreateSkipsRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.sql")
	called := false
	result, err := Run(t.Context(), func(fn func(cols []driver.Column, rows [][]any) error) error {
		called = true
		return fn(nil, [][]any{{int64(1)}})
	}, Options{
		Content:    ContentSchemaAdd,
		Format:     FormatSQL,
		Dialect:    DialectPostgres,
		Schema:     "public",
		Table:      "users",
		DDL:        `CREATE TABLE "public"."users" (id int);`,
		OutputPath: path,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if called {
		t.Fatal("schema export streamed rows")
	}
	if result.Rows != 0 {
		t.Fatalf("rows=%d", result.Rows)
	}
	got := readSQL(t, path)
	if !strings.Contains(got, `CREATE TABLE IF NOT EXISTS "public"."users" (id int);`) {
		t.Fatalf("create=%s", got)
	}
	for _, banned := range []string{"DROP", "INSERT", "FOREIGN_KEY_CHECKS", "CASCADE"} {
		if strings.Contains(got, banned) {
			t.Fatalf("unexpected %s in\n%s", banned, got)
		}
	}
}

func TestRunSchemaDropPostgres(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.sql")
	_, err := Run(t.Context(), nil, Options{
		Content:    ContentSchemaReplace,
		Dialect:    DialectPostgres,
		Schema:     "public",
		Table:      "users",
		DDL:        `CREATE TABLE "public"."users" (id int);`,
		OutputPath: path,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := readSQL(t, path)
	drop := `DROP TABLE IF EXISTS "public"."users";`
	create := `CREATE TABLE "public"."users" (id int);`
	if strings.Index(got, drop) < 0 || strings.Index(got, create) < strings.Index(got, drop) {
		t.Fatalf("drop must precede create:\n%s", got)
	}
	if strings.Contains(got, "CASCADE") || strings.Contains(got, "FOREIGN_KEY_CHECKS") || strings.Contains(got, "INSERT") {
		t.Fatalf("got %s", got)
	}
	if strings.Contains(got, "CREATE TABLE IF NOT EXISTS") {
		t.Fatalf("drop should not rewrite create:\n%s", got)
	}
}

func TestRunSchemaDropMySQLForeignKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.sql")
	_, err := Run(t.Context(), nil, Options{
		Content:    ContentSchemaReplace,
		Dialect:    DialectMySQL,
		Database:   "app",
		Table:      "child",
		DDL:        "CREATE TABLE `child` (id int);",
		OutputPath: path,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := readSQL(t, path)
	if strings.Count(got, mysqlFKChecksOff) != 1 || strings.Count(got, mysqlFKChecksOn) != 1 {
		t.Fatalf("expected one save/restore pair:\n%s", got)
	}
	if strings.Index(got, mysqlFKChecksOff) > strings.Index(got, "DROP TABLE") {
		t.Fatalf("checks must be disabled before drop:\n%s", got)
	}
	if strings.Index(got, mysqlFKChecksOn) < strings.Index(got, "CREATE TABLE") {
		t.Fatalf("checks must be restored after create:\n%s", got)
	}
	if strings.Contains(got, "CASCADE") {
		t.Fatalf("got %s", got)
	}
}

func TestRunSchemaDropClickHouse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.sql")
	_, err := Run(t.Context(), nil, Options{
		Content:    ContentSchemaReplace,
		Dialect:    DialectClickHouse,
		Database:   "app",
		Table:      "events",
		DDL:        "CREATE TABLE `app`.`events` (id UInt64);",
		OutputPath: path,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := readSQL(t, path)
	if strings.Contains(got, "FOREIGN_KEY_CHECKS") {
		t.Fatalf("clickhouse drop must not disable foreign keys:\n%s", got)
	}
	if !strings.Contains(got, "DROP TABLE IF EXISTS `app`.`events`;") {
		t.Fatalf("got %s", got)
	}
}

func TestRunMultiSchemaMySQLDropOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dump.sql")
	called := false
	result, err := RunMulti(t.Context(), []MultiTable{
		{
			Database: "app",
			Table:    "child",
			DDL:      "CREATE TABLE `child` (id int);",
			Stream: func(fn func(cols []driver.Column, rows [][]any) error) error {
				called = true
				return nil
			},
		},
		{
			Database: "app",
			Table:    "parent",
			DDL:      "CREATE TABLE `parent` (id int);",
		},
	}, Options{
		Content:    ContentSchemaReplace,
		Dialect:    DialectMySQL,
		OutputPath: path,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if called {
		t.Fatal("schema export streamed rows")
	}
	if result.Rows != 0 {
		t.Fatalf("rows=%d", result.Rows)
	}
	got := readSQL(t, path)
	if strings.Count(got, mysqlFKChecksOff) != 1 || strings.Count(got, mysqlFKChecksOn) != 1 {
		t.Fatalf("expected one save/restore pair:\n%s", got)
	}
	if strings.Index(got, "DROP TABLE IF EXISTS `child`;") > strings.Index(got, "DROP TABLE IF EXISTS `parent`;") {
		t.Fatalf("catalog order changed:\n%s", got)
	}
	if strings.Contains(got, "INSERT") || strings.Contains(got, "CASCADE") {
		t.Fatalf("got %s", got)
	}
}

func TestRunMultiSchemaCreate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dump.sql")
	_, err := RunMulti(t.Context(), []MultiTable{
		{Table: "users", DDL: "CREATE TABLE `users` (id int);"},
		{Table: "orders", DDL: "create table `orders` (id int)"},
	}, Options{
		Content:    ContentSchemaAdd,
		Dialect:    DialectMySQL,
		OutputPath: path,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := readSQL(t, path)
	if !strings.Contains(got, "CREATE TABLE IF NOT EXISTS `users` (id int);") {
		t.Fatalf("users=%s", got)
	}
	if !strings.Contains(got, "CREATE TABLE IF NOT EXISTS `orders` (id int);") {
		t.Fatalf("orders=%s", got)
	}
	if strings.Count(got, "IF NOT EXISTS") != 2 {
		t.Fatalf("if not exists count:\n%s", got)
	}
	if strings.Contains(got, "DROP") || strings.Contains(got, "FOREIGN_KEY_CHECKS") || strings.Contains(got, "INSERT") {
		t.Fatalf("got %s", got)
	}
}

func TestRunSchemaRejectsNonCreate(t *testing.T) {
	_, err := Run(t.Context(), nil, Options{
		Content:    ContentSchemaAdd,
		Table:      "t",
		DDL:        "SELECT 1",
		OutputPath: filepath.Join(t.TempDir(), "t.sql"),
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "CREATE TABLE") {
		t.Fatalf("expected CREATE TABLE error, got %v", err)
	}
}

func TestRunSchemaKeepsExistingIfNotExists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.sql")
	_, err := Run(t.Context(), nil, Options{
		Content:    ContentSchemaAdd,
		Dialect:    DialectMySQL,
		Table:      "t",
		DDL:        "CREATE TABLE IF NOT EXISTS `t` (id int);",
		OutputPath: path,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := readSQL(t, path)
	if strings.Count(got, "IF NOT EXISTS") != 1 {
		t.Fatalf("doubled if not exists:\n%s", got)
	}
}

func readSQL(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestRunDeleteOnAbort(t *testing.T) {
	dir := t.TempDir()
	_, err := Run(t.Context(), func(fn func(cols []driver.Column, rows [][]any) error) error {
		if err := fn([]driver.Column{{Name: "id"}}, [][]any{{int64(1)}, {int64(2)}}); err != nil {
			return err
		}
		return fmt.Errorf("boom")
	}, Options{
		Format:        FormatCSV,
		ChunkSize:     1,
		Table:         "t",
		OutputDir:     dir,
		FileBase:      "t",
		DeleteOnAbort: true,
	}, nil)
	if err == nil {
		t.Fatal("expected error")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("leftover files: %v", names)
	}
}

func TestSQLLiteralBackslash(t *testing.T) {
	const in = `\'); DROP TABLE x; --`
	tests := []struct {
		dialect, want string
	}{
		{DialectPostgres, `'\''); DROP TABLE x; --'`},
		{DialectMySQL, `'\\''); DROP TABLE x; --'`},
		{DialectClickHouse, `'\\''); DROP TABLE x; --'`},
	}
	for _, tt := range tests {
		for _, v := range []any{in, []byte(in)} {
			if got := sqlLiteral(tt.dialect, v); got != tt.want {
				t.Errorf("%s %T: got %q want %q", tt.dialect, v, got, tt.want)
			}
		}
	}
}
