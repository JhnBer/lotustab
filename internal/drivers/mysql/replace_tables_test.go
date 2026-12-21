package mysql

import "testing"

func TestParseCreateTable(t *testing.T) {
	tests := []struct {
		stmt, database, table string
		ok                    bool
	}{
		{"CREATE TABLE `users` (id int)", "", "users", true},
		{"create table users(id int)", "", "users", true},
		{"CREATE TABLE IF NOT EXISTS `shop`.`users` (id int)", "shop", "users", true},
		{"CREATE TABLE /*!32312 IF NOT EXISTS*/ `users` (id int)", "", "users", true},
		{"CREATE\n  TABLE shop . users (id int)", "shop", "users", true},
		{"CREATE TABLE `we``ird.name` (id int)", "", "we`ird.name", true},
		{"CREATE TABLE \"users\" (id int)", "", "users", true},
		{"CREATE TABLE таблица (id int)", "", "таблица", true},
		{"CREATE TABLE copy LIKE users", "", "copy", true},

		{"CREATE TEMPORARY TABLE t (id int)", "", "", false},
		{"CREATE OR REPLACE TABLE t (id int)", "", "", false},
		{"CREATE TABLESPACE ts", "", "", false},
		{"CREATE VIEW v AS SELECT 1", "", "", false},
		{"/*!50001 CREATE TABLE v (id int) */", "", "", false},
		{"INSERT INTO t VALUES ('CREATE TABLE x (id int)')", "", "", false},
		{"CREATE TABLE", "", "", false},
		{"CREATE TABLE `unterminated", "", "", false},
		{"", "", "", false},
	}
	for _, tt := range tests {
		database, table, ok := parseCreateTable(tt.stmt)
		if database != tt.database || table != tt.table || ok != tt.ok {
			t.Errorf("parseCreateTable(%q) = %q, %q, %v; want %q, %q, %v",
				tt.stmt, database, table, ok, tt.database, tt.table, tt.ok)
		}
	}
}
