package sqlutil

import (
	"database/sql"
	sqldriver "database/sql/driver"
	"errors"
	"sync"
)

// DBPools keeps one *sql.DB per database, opened on first use. Selecting the
// database at connect time instead of with USE means a pooled session is never
// left pointing at another database. Open must not touch the network, as
// sql.OpenDB does not. Idle connections are closed by the limits Open sets.
type DBPools struct {
	Open func(database string) (*sql.DB, error)

	mu     sync.Mutex
	dbs    map[string]*sql.DB
	closed bool
}

// Get returns the pool for database.
func (p *DBPools) Get(database string) (*sql.DB, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil, errors.New("connection is closed")
	}
	if db, ok := p.dbs[database]; ok {
		return db, nil
	}
	db, err := p.Open(database)
	if err != nil {
		return nil, err
	}
	if p.dbs == nil {
		p.dbs = map[string]*sql.DB{}
	}
	p.dbs[database] = db
	return db, nil
}

// Close closes every pool. Get fails afterwards.
func (p *DBPools) Close() error {
	p.mu.Lock()
	dbs := p.dbs
	p.dbs = nil
	p.closed = true
	p.mu.Unlock()
	var errs []error
	for _, db := range dbs {
		errs = append(errs, db.Close())
	}
	return errors.Join(errs...)
}

// DiscardSession closes the physical connection instead of returning it to
// the pool: database/sql drops a connection whose Raw callback reports
// ErrBadConn. Use it after running SQL that may have changed session state
// (USE, SET, temporary tables, an open transaction).
func DiscardSession(session *sql.Conn) {
	_ = session.Raw(func(any) error { return sqldriver.ErrBadConn })
}
