package postgres

import (
	"context"
	"fmt"
	"maps"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"lotustab/internal/core/driver"
	"lotustab/internal/drivers/sqlutil"
)

const (
	id          = "postgres"
	defaultHost = "localhost"
	defaultPort = "5432"
)

// Driver implements driver.Driver for PostgreSQL.
type Driver struct{}

// New returns a PostgreSQL driver.
func New() *Driver {
	return &Driver{}
}

func (d *Driver) ID() string { return id }

func (d *Driver) DisplayName() string { return "PostgreSQL" }

func (d *Driver) ConnectionSpec() []driver.Field {
	return []driver.Field{
		{Key: "host", LabelKey: "field.common.host", Type: driver.FieldText, Required: true, Default: defaultHost, Placeholder: "localhost", Group: "host_port"},
		{Key: "port", LabelKey: "field.common.port", Type: driver.FieldNumber, Required: true, Default: defaultPort, Placeholder: defaultPort, Group: "host_port"},
		{Key: "user", LabelKey: "field.common.user", Type: driver.FieldText, Required: true, Placeholder: "postgres", Group: "auth"},
		{Key: "password", LabelKey: "field.common.password", Type: driver.FieldPassword, Secret: true, Placeholder: "stored in keychain", Group: "auth"},
		{Key: "database", LabelKey: "field.common.database", Type: driver.FieldText, Placeholder: "postgres", Fetchable: true},
		{
			Key:      "sslmode",
			LabelKey: "driver.postgres.field.sslmode.label",
			Type:     driver.FieldSelect,
			Default:  "prefer",
			Options: []driver.Option{
				{LabelKey: "driver.postgres.field.sslmode.option.disable", Value: "disable"},
				{LabelKey: "driver.postgres.field.sslmode.option.prefer", Value: "prefer"},
				{LabelKey: "driver.postgres.field.sslmode.option.require", Value: "require"},
				{LabelKey: "driver.postgres.field.sslmode.option.verify-full", Value: "verify-full"},
			},
		},
	}
}

func (d *Driver) Open(ctx context.Context, cfg driver.ConnConfig) (driver.Conn, error) {
	pool, err := openPool(ctx, cfg)
	if err != nil {
		return nil, err
	}
	database := cfg.Param("database", "")
	if err := pool.QueryRow(ctx, "SELECT current_database()").Scan(&database); err != nil {
		pool.Close()
		return nil, fmt.Errorf("postgres current database: %w", err)
	}
	params := maps.Clone(cfg.Params)
	if params == nil {
		params = map[string]string{}
	}
	return &conn{
		pool:     pool,
		cfg:      driver.ConnConfig{Params: params, Password: cfg.Password, Dial: cfg.Dial},
		database: database,
	}, nil
}

func openPool(ctx context.Context, cfg driver.ConnConfig) (*pgxpool.Pool, error) {
	dsn, err := dsnFrom(cfg)
	if err != nil {
		return nil, err
	}
	poolCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("postgres config: %w", err)
	}
	poolCfg.MaxConns = 4
	poolCfg.MaxConnLifetime = 30 * time.Minute
	poolCfg.MaxConnIdleTime = 4 * time.Minute
	poolCfg.HealthCheckPeriod = 30 * time.Second
	if cfg.Dial != nil {
		poolCfg.ConnConfig.DialFunc = cfg.Dial
	}

	connectCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	pool, err := pgxpool.NewWithConfig(connectCtx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("postgres open: %w", err)
	}
	if err := pool.Ping(connectCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("postgres ping: %w", err)
	}
	return pool, nil
}

func dsnFrom(cfg driver.ConnConfig) (string, error) {
	host := cfg.Param("host", defaultHost)
	port := cfg.Param("port", defaultPort)
	if _, err := strconv.ParseUint(port, 10, 16); err != nil {
		return "", fmt.Errorf("invalid port: %s", port)
	}
	u := url.URL{
		Scheme: "postgres",
		Host:   net.JoinHostPort(host, port),
		Path:   "/" + cfg.Param("database", ""),
	}
	user := cfg.Param("user", "")
	if user != "" {
		u.User = url.UserPassword(user, cfg.Password)
	}
	q := url.Values{}
	q.Set("sslmode", cfg.Param("sslmode", "prefer"))
	u.RawQuery = q.Encode()
	return u.String(), nil
}

type conn struct {
	pool     *pgxpool.Pool
	cfg      driver.ConnConfig
	database string
}

func (c *conn) Ping(ctx context.Context) error {
	return c.pool.Ping(ctx)
}

func (c *conn) Query(ctx context.Context, sql, database string, limit, offset int) (*driver.QueryResult, error) {
	page := driver.PrepareQueryPage(sql, limit, offset)
	pool, cleanup, err := c.poolFor(ctx, database)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	result, err := queryPool(ctx, pool, page.MaxRows, page.SQL)
	if err != nil {
		return nil, err
	}
	return driver.FinishQueryPage(result, page), nil
}

func (c *conn) WithSession(ctx context.Context, database string, fn func(driver.ScriptSession) error) error {
	if fn == nil {
		return fmt.Errorf("session callback is required")
	}
	pool, cleanup, err := c.poolFor(ctx, database)
	if err != nil {
		return err
	}
	defer cleanup()
	acquired, err := pool.Acquire(ctx)
	if err != nil {
		return driver.NotSent(err)
	}
	defer acquired.Release()
	return fn(&pgSession{conn: acquired})
}

type pgSession struct {
	conn *pgxpool.Conn
}

func (s *pgSession) Query(ctx context.Context, sql string, maxRows int) (*driver.QueryResult, error) {
	return queryPool(ctx, s.conn, maxRows, sql)
}

func (s *pgSession) InTransaction(context.Context) (bool, error) {
	status := s.conn.Conn().PgConn().TxStatus()
	return status == 'T' || status == 'E', nil
}

func (s *pgSession) Rollback(ctx context.Context) error {
	_, err := s.conn.Exec(ctx, "ROLLBACK")
	return err
}

func (c *conn) Databases(ctx context.Context) ([]string, error) {
	rows, err := c.pool.Query(ctx, `SELECT datname FROM pg_database WHERE datallowconn ORDER BY 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if out == nil {
		out = []string{}
	}
	return out, nil
}

func (c *conn) ListTables(ctx context.Context, database string) ([]driver.TableInfo, error) {
	pool, cleanup, err := c.poolFor(ctx, database)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	rows, err := pool.Query(ctx, `
		SELECT table_schema, table_name, table_type
		FROM information_schema.tables
		WHERE table_schema NOT IN ('pg_catalog', 'information_schema')
		ORDER BY table_schema, table_name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	dbName := strings.TrimSpace(database)
	if dbName == "" {
		dbName = c.database
	}

	out := make([]driver.TableInfo, 0)
	for rows.Next() {
		var schema, name, tableType string
		if err := rows.Scan(&schema, &name, &tableType); err != nil {
			return nil, err
		}
		kind := driver.ObjectTable
		if strings.EqualFold(tableType, "VIEW") {
			kind = driver.ObjectView
		}
		out = append(out, driver.TableInfo{Database: dbName, Schema: schema, Name: name, Type: kind})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *conn) SearchTables(ctx context.Context, database, query string, limit int) ([]driver.TableInfo, error) {
	query = strings.TrimSpace(query)
	limit = driver.ClampSearchLimit(limit)
	if query == "" {
		return []driver.TableInfo{}, nil
	}
	pool, cleanup, err := c.poolFor(ctx, database)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	dbName := strings.TrimSpace(database)
	if dbName == "" {
		dbName = c.database
	}

	rows, err := pool.Query(ctx, `
		SELECT table_schema, table_name, table_type
		FROM information_schema.tables
		WHERE table_schema NOT IN ('pg_catalog', 'information_schema')
		  AND table_name ILIKE $1 ESCAPE '\'
		ORDER BY table_schema, table_name
		LIMIT $2`, sqlutil.LikeContains(query), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]driver.TableInfo, 0)
	for rows.Next() {
		var schema, name, tableType string
		if err := rows.Scan(&schema, &name, &tableType); err != nil {
			return nil, err
		}
		kind := driver.ObjectTable
		if strings.EqualFold(tableType, "VIEW") {
			kind = driver.ObjectView
		}
		out = append(out, driver.TableInfo{Database: dbName, Schema: schema, Name: name, Type: kind})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *conn) BrowseTable(ctx context.Context, req driver.TableBrowseRequest) (*driver.TableBrowseResult, error) {
	req = driver.ClampTableBrowse(req)
	if req.Name == "" {
		return nil, fmt.Errorf("table name is required")
	}
	pool, cleanup, err := c.poolFor(ctx, req.Database)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	qualified := postgresQualified(req.Schema, req.Name)
	where, args, err := sqlutil.WhereClause(sqlutil.QuotePostgres, sqlutil.Dollar, req.Filters)
	if err != nil {
		return nil, err
	}
	start := time.Now()

	var total int64
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM "+qualified+where, args...).Scan(&total); err != nil {
		return nil, err
	}

	pk, err := postgresPrimaryKey(ctx, pool, req.Schema, req.Name)
	if err != nil {
		return nil, err
	}
	order := sqlutil.OrderClause(sqlutil.QuotePostgres, req.OrderBy, req.OrderDir)
	if order == "" {
		order = sqlutil.KeyOrderClause(sqlutil.QuotePostgres, pk)
	}

	n := len(args)
	selectSQL := "SELECT * FROM " + qualified + where + order +
		" LIMIT " + sqlutil.Dollar(n+1) + " OFFSET " + sqlutil.Dollar(n+2)
	selectArgs := append(append([]any{}, args...), req.Limit, req.Offset)
	result, err := queryPool(ctx, pool, req.Limit, selectSQL, selectArgs...)
	if err != nil {
		return nil, err
	}
	out := driver.BrowseFromQuery(result, total)
	out.DurationMs = time.Since(start).Milliseconds()
	out.PrimaryKey = pk
	return out, nil
}

func (c *conn) ApplyEdits(ctx context.Context, req driver.ApplyEditsRequest) error {
	req = driver.ClampApplyEdits(req)
	if req.Name == "" {
		return fmt.Errorf("table name is required")
	}
	pool, cleanup, err := c.poolFor(ctx, req.Database)
	if err != nil {
		return err
	}
	defer cleanup()

	pk, err := postgresPrimaryKey(ctx, pool, req.Schema, req.Name)
	if err != nil {
		return err
	}
	if len(pk) == 0 {
		return fmt.Errorf("table has no primary key")
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	qualified := postgresQualified(req.Schema, req.Name)
	casts, err := postgresColumnCasts(ctx, pool, req.Schema, req.Name, editColumnNames(pk, req.Rows))
	if err != nil {
		return err
	}
	err = sqlutil.ApplyRowEdits(ctx, func(ctx context.Context, q string, args ...any) (int64, error) {
		tag, execErr := tx.Exec(ctx, q, args...)
		if execErr != nil {
			return 0, execErr
		}
		return tag.RowsAffected(), nil
	}, sqlutil.QuotePostgres, sqlutil.Dollar, qualified, pk, req.Rows, casts)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func postgresPrimaryKey(ctx context.Context, pool *pgxpool.Pool, schema, name string) ([]string, error) {
	const q = `
		SELECT a.attname
		FROM pg_namespace n
		JOIN pg_class c ON c.relnamespace = n.oid
		JOIN pg_index i ON i.indrelid = c.oid
		JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum = ANY(i.indkey)
		WHERE n.nspname = CASE WHEN $1 = '' THEN current_schema() ELSE $1 END
		  AND c.relname = $2
		  AND i.indisprimary
		ORDER BY array_position(i.indkey, a.attnum)`
	rows, err := pool.Query(ctx, q, schema, name)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]string, 0)
	for rows.Next() {
		var col string
		if err := rows.Scan(&col); err != nil {
			return nil, err
		}
		out = append(out, col)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *conn) Close() error {
	c.pool.Close()
	return nil
}

func (c *conn) poolFor(ctx context.Context, database string) (*pgxpool.Pool, func(), error) {
	database = strings.TrimSpace(database)
	if database == "" || database == c.database {
		return c.pool, func() {}, nil
	}
	params := maps.Clone(c.cfg.Params)
	if params == nil {
		params = map[string]string{}
	}
	params["database"] = database
	pool, err := openPool(ctx, driver.ConnConfig{Params: params, Password: c.cfg.Password, Dial: c.cfg.Dial})
	if err != nil {
		// Opening a pool (dial, handshake, ping) runs before the caller's
		// statement is sent.
		return nil, nil, driver.NotSent(err)
	}
	return pool, pool.Close, nil
}

func postgresQualified(schema, name string) string {
	if schema == "" {
		return sqlutil.QuotePostgres(name)
	}
	return sqlutil.QuotePostgres(schema) + "." + sqlutil.QuotePostgres(name)
}

func queryPool(ctx context.Context, q pgxQuerier, maxRows int, sqlText string, args ...any) (*driver.QueryResult, error) {
	start := time.Now()
	rows, err := q.Query(ctx, sqlText, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	fields := rows.FieldDescriptions()
	columns := make([]driver.Column, len(fields))
	for i, f := range fields {
		columns[i] = driver.Column{
			Name: f.Name,
			Type: typeName(f.DataTypeOID, f.TypeModifier),
		}
	}

	out := make([][]any, 0)
	truncated := false
	for rows.Next() {
		if len(out) >= maxRows {
			truncated = true
			break
		}
		values, err := rows.Values()
		if err != nil {
			return nil, err
		}
		row := make([]any, len(values))
		for i, v := range values {
			row[i] = cellValue(uint32(fields[i].DataTypeOID), v)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	tag := rows.CommandTag()
	affected := tag.RowsAffected()
	if affected == 0 && len(out) > 0 {
		affected = int64(len(out))
	}
	verb := strings.ToUpper(strings.TrimSpace(tag.String()))
	if fields := strings.Fields(verb); len(fields) > 0 {
		verb = fields[0]
	}

	return &driver.QueryResult{
		Columns:       columns,
		Rows:          out,
		RowsAffected:  affected,
		AffectedKnown: driver.VerbAffectsRows(verb),
		DurationMs:    time.Since(start).Milliseconds(),
		Truncated:     truncated,
	}, nil
}

func typeName(oid uint32, typmod int32) string {
	switch oid {
	case 16:
		return "bool"
	case 20:
		return "int8"
	case 21:
		return "int2"
	case 23:
		return "int4"
	case 25:
		return "text"
	case 114:
		return "json"
	case 700:
		return "float4"
	case 701:
		return "float8"
	case 1043:
		return "varchar"
	case 1082:
		return "date"
	case 1114:
		return "timestamp"
	case 1184:
		return "timestamptz"
	case 1700:
		return numericTypeName(typmod)
	case 2950:
		return "uuid"
	case 3802:
		return "jsonb"
	default:
		return fmt.Sprintf("oid:%d", oid)
	}
}

// numericTypeName formats a numeric column. Postgres stores an unconstrained
// numeric as typmod -1. Otherwise typmod is ((precision << 16) | scale) + 4.
func numericTypeName(typmod int32) string {
	if typmod < 0 {
		return "numeric"
	}
	mod := typmod - 4
	precision := (mod >> 16) & 0xFFFF
	scale := mod & 0xFFFF
	return fmt.Sprintf("numeric(%d,%d)", precision, scale)
}
