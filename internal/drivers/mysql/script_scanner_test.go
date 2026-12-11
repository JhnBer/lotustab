package mysql

import (
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
)

func scanAll(t *testing.T, script string) []string {
	t.Helper()
	s := newScriptScanner(strings.NewReader(script))
	var out []string
	for {
		stmt, err := s.Next()
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatalf("Next: %v", err)
		}
		out = append(out, stmt)
	}
}

func TestScriptScannerSplitsMysqldumpOutput(t *testing.T) {
	script := "-- MySQL dump 10.13\n" +
		"/*!40101 SET @OLD_CHARACTER_SET_CLIENT=@@CHARACTER_SET_CLIENT */;\n" +
		"/*!40014 SET FOREIGN_KEY_CHECKS=0 */;\n" +
		"\n" +
		"--\n" +
		"-- Table structure for table `t`\n" +
		"--\n" +
		"DROP TABLE IF EXISTS `t`;\n" +
		"CREATE TABLE `t` (\n  `id` int NOT NULL, -- trailing\n  `name` varchar(10)\n) ENGINE=InnoDB;\n" +
		"INSERT INTO `t` VALUES (1,'a;b'),(2,'it\\'s'),(3,'say \"hi\"'),(4,'x''y');\n" +
		"# hash comment\n" +
		"SELECT 1--1;\n"
	got := scanAll(t, script)
	want := []string{
		"/*!40101 SET @OLD_CHARACTER_SET_CLIENT=@@CHARACTER_SET_CLIENT */",
		"/*!40014 SET FOREIGN_KEY_CHECKS=0 */",
		"DROP TABLE IF EXISTS `t`",
		"CREATE TABLE `t` (\n  `id` int NOT NULL, \n  `name` varchar(10)\n) ENGINE=InnoDB",
		"INSERT INTO `t` VALUES (1,'a;b'),(2,'it\\'s'),(3,'say \"hi\"'),(4,'x''y')",
		"SELECT 1--1",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("statements:\n got %q\nwant %q", got, want)
	}
}

func TestScriptScannerDelimiter(t *testing.T) {
	script := "DELIMITER ;;\n" +
		"CREATE TRIGGER tr BEFORE INSERT ON t FOR EACH ROW BEGIN\n  SET NEW.a = 1;\n  SET NEW.b = 2;\nEND ;;\n" +
		"delimiter ;\n" +
		"SELECT 'delimiter' ;\n" +
		"DELIMITER $$\nCREATE PROCEDURE p() BEGIN SELECT 1; END$$\nDELIMITER ;\nSELECT 2"
	got := scanAll(t, script)
	want := []string{
		"CREATE TRIGGER tr BEFORE INSERT ON t FOR EACH ROW BEGIN\n  SET NEW.a = 1;\n  SET NEW.b = 2;\nEND",
		"SELECT 'delimiter'",
		"CREATE PROCEDURE p() BEGIN SELECT 1; END",
		"SELECT 2",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("statements:\n got %q\nwant %q", got, want)
	}
}

func TestScriptScannerCommentsAndIdentifiers(t *testing.T) {
	script := "/* only a comment */;\n" +
		"SELECT/* x */1;\n" +
		"SELECT `we``ird;name` FROM `a\\b`;\n" +
		"DELIMITERS_TABLE;\n" +
		"SELECT /*+ MAX_EXECUTION_TIME(10) */ 1;"
	got := scanAll(t, script)
	want := []string{
		"SELECT 1",
		"SELECT `we``ird;name` FROM `a\\b`",
		"DELIMITERS_TABLE",
		"SELECT /*+ MAX_EXECUTION_TIME(10) */ 1",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("statements:\n got %q\nwant %q", got, want)
	}
}

func TestScriptScannerStatementLimit(t *testing.T) {
	s := newScriptScanner(strings.NewReader(strings.Repeat("x", 100)))
	s.limit = 10
	if _, err := s.Next(); err == nil {
		t.Fatal("expected size error")
	}
}
