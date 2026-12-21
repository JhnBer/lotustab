package sqlutil

import (
	"database/sql"
	"testing"
)

func TestDBPools(t *testing.T) {
	var opened []string
	p := DBPools{Open: func(database string) (*sql.DB, error) {
		opened = append(opened, database)
		return sql.OpenDB(stubConnector{}), nil
	}}
	a, err := p.Get("a")
	if err != nil {
		t.Fatal(err)
	}
	again, _ := p.Get("a")
	b, _ := p.Get("b")
	if a != again || a == b || len(opened) != 2 {
		t.Fatalf("opened %v, want one pool per database", opened)
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if err := a.Ping(); err == nil {
		t.Fatal("pool is still open after Close")
	}
	if _, err := p.Get("a"); err == nil {
		t.Fatal("Get must fail after Close")
	}
}
