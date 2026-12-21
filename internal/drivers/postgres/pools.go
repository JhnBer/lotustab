package postgres

import (
	"context"
	"errors"
	"maps"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"lotustab/internal/core/driver"
)

// otherPoolIdleTime is shorter than for the profile's own database: an idle
// session blocks DROP DATABASE for everyone else.
const otherPoolIdleTime = time.Minute

// dbPools keeps one pool per database other than the profile's own. PostgreSQL
// cannot switch databases within a session, so each needs its own connections.
type dbPools struct {
	mu      sync.Mutex
	entries map[string]*dbPool
	closed  bool
}

type dbPool struct {
	opening chan struct{} // held while the pool is being opened
	pool    *pgxpool.Pool // guarded by dbPools.mu
}

// get returns the pool for database, opening it on first use. Concurrent
// callers wait for one open; if it fails, the next caller tries again.
func (p *dbPools) get(ctx context.Context, database string, open func() (*pgxpool.Pool, error)) (*pgxpool.Pool, error) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil, errPoolsClosed
	}
	e, ok := p.entries[database]
	if !ok {
		e = &dbPool{opening: make(chan struct{}, 1)}
		if p.entries == nil {
			p.entries = map[string]*dbPool{}
		}
		p.entries[database] = e
	}
	pool := e.pool
	p.mu.Unlock()
	if pool != nil {
		return pool, nil
	}

	select {
	case e.opening <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-e.opening }()
	p.mu.Lock()
	pool = e.pool
	p.mu.Unlock()
	if pool != nil {
		return pool, nil
	}

	pool, err := open()
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	closed := p.closed
	if !closed {
		e.pool = pool
	}
	p.mu.Unlock()
	if closed {
		pool.Close()
		return nil, errPoolsClosed
	}
	return pool, nil
}

var errPoolsClosed = errors.New("connection is closed")

// list returns the open pools.
func (p *dbPools) list() []*pgxpool.Pool {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []*pgxpool.Pool
	for _, e := range p.entries {
		if e.pool != nil {
			out = append(out, e.pool)
		}
	}
	return out
}

// releaseIdle drops idle sessions; the pools stay usable.
func (p *dbPools) releaseIdle() {
	for _, pool := range p.list() {
		pool.Reset()
	}
}

// close closes every pool. get fails afterwards.
func (p *dbPools) close() {
	p.mu.Lock()
	p.closed = true
	p.mu.Unlock()
	for _, pool := range p.list() {
		pool.Close()
	}
}

func (c *conn) poolFor(ctx context.Context, database string) (*pgxpool.Pool, error) {
	database = strings.TrimSpace(database)
	if database == "" || database == c.database {
		return c.pool, nil
	}
	pool, err := c.others.get(ctx, database, func() (*pgxpool.Pool, error) {
		params := maps.Clone(c.cfg.Params)
		if params == nil {
			params = map[string]string{}
		}
		params["database"] = database
		return openPool(ctx, driver.ConnConfig{Params: params, Password: c.cfg.Password, Dial: c.cfg.Dial}, otherPoolIdleTime)
	})
	if err != nil {
		// Opening a pool (dial, handshake, ping) runs before the caller's
		// statement is sent.
		return nil, driver.NotSent(err)
	}
	return pool, nil
}

// beforeStatement releases idle sessions in other databases when stmt needs a
// database nobody is connected to (DROP DATABASE, ALTER DATABASE ... RENAME,
// CREATE DATABASE ... TEMPLATE).
func (c *conn) beforeStatement(stmt string) {
	switch driver.StatementVerb(stmt) {
	case "DROP", "ALTER", "CREATE":
		if strings.Contains(strings.ToUpper(stmt), "DATABASE") {
			c.others.releaseIdle()
		}
	}
}

// discard closes the physical connection instead of returning it to the pool,
// so SET, SET ROLE and temporary tables of a script do not reach later queries.
func discard(acquired *pgxpool.Conn) {
	raw := acquired.Hijack()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = raw.Close(ctx)
}
