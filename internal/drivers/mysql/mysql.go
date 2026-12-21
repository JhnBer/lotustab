package mysql

import (
	"context"
	"database/sql"
	sqldriver "database/sql/driver"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	mysqldriver "github.com/go-sql-driver/mysql"

	"lotustab/internal/core/driver"
	"lotustab/internal/drivers/sqlutil"
)

const (
	id          = "mysql"
	defaultHost = "localhost"
	defaultPort = "3306"
)

// Driver implements driver.Driver for MySQL / MariaDB.
type Driver struct{}

// New returns a MySQL driver.
func New() *Driver {
	return &Driver{}
}

func (d *Driver) ID() string { return id }

func (d *Driver) DisplayName() string { return "MySQL" }

func (d *Driver) ConnectionSpec() []driver.Field {
	return []driver.Field{
		{Key: "host", LabelKey: "field.common.host", Type: driver.FieldText, Required: true, Default: defaultHost, Placeholder: "localhost", Group: "host_port"},
		{Key: "port", LabelKey: "field.common.port", Type: driver.FieldNumber, Required: true, Default: defaultPort, Placeholder: defaultPort, Group: "host_port"},
		{Key: "user", LabelKey: "field.common.user", Type: driver.FieldText, Required: true, Placeholder: "root", Group: "auth"},
		{Key: "password", LabelKey: "field.common.password", Type: driver.FieldPassword, Secret: true, Placeholder: "stored in keychain", Group: "auth"},
		{Key: "database", LabelKey: "field.common.database", Type: driver.FieldText, Placeholder: "optional", Fetchable: true},
		{
			Key:      "tls",
			LabelKey: "driver.mysql.field.tls.label",
			Type:     driver.FieldSelect,
			Default:  "false",
			Options: []driver.Option{
				{LabelKey: "driver.mysql.field.tls.option.disabled", Value: "false"},
				{LabelKey: "driver.mysql.field.tls.option.enabled", Value: "true"},
				{LabelKey: "driver.mysql.field.tls.option.skip-verify", Value: "skip-verify"},
			},
		},
	}
}

func (d *Driver) Open(ctx context.Context, cfg driver.ConnConfig) (driver.Conn, error) {
	mc, err := mysqlConfig(cfg)
	if err != nil {
		return nil, err
	}
	connector, err := mysqldriver.NewConnector(mc)
	if err != nil {
		return nil, fmt.Errorf("mysql open: %w", err)
	}
	db := mysqlPool(connector)

	killMC, err := mysqlConfig(cfg)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	killConnector, err := mysqldriver.NewConnector(killMC)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("mysql open: %w", err)
	}
	killDB := sql.OpenDB(killConnector)
	killDB.SetMaxOpenConns(1)
	killDB.SetMaxIdleConns(1)
	killDB.SetConnMaxLifetime(30 * time.Minute)
	killDB.SetConnMaxIdleTime(4 * time.Minute)

	connectCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := db.PingContext(connectCtx); err != nil {
		_ = db.Close()
		_ = killDB.Close()
		return nil, fmt.Errorf("mysql ping: %w", err)
	}
	return &conn{
		db:       db,
		killDB:   killDB,
		database: strings.TrimSpace(cfg.Param("database", "")),
		others: sqlutil.DBPools{Open: func(database string) (*sql.DB, error) {
			other := mc.Clone()
			other.DBName = database
			connector, err := mysqldriver.NewConnector(other)
			if err != nil {
				return nil, fmt.Errorf("mysql open: %w", err)
			}
			return mysqlPool(connector), nil
		}},
	}, nil
}

func mysqlPool(connector sqldriver.Connector) *sql.DB {
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(4)
	db.SetConnMaxLifetime(30 * time.Minute)
	db.SetConnMaxIdleTime(4 * time.Minute)
	return db
}

func mysqlConfig(cfg driver.ConnConfig) (*mysqldriver.Config, error) {
	port := cfg.Param("port", defaultPort)
	if _, err := strconv.ParseUint(port, 10, 16); err != nil {
		return nil, fmt.Errorf("invalid port: %s", port)
	}
	mc := mysqldriver.NewConfig()
	mc.User = cfg.Param("user", "")
	mc.Passwd = cfg.Password
	mc.Net = "tcp"
	mc.Addr = net.JoinHostPort(cfg.Param("host", defaultHost), port)
	mc.DBName = cfg.Param("database", "")
	mc.Params = map[string]string{}
	tls := cfg.Param("tls", "false")
	if tls != "" && tls != "false" {
		mc.TLSConfig = tls
	}
	mc.ParseTime = true
	mc.Timeout = 15 * time.Second
	mc.WriteTimeout = 30 * time.Second
	if cfg.Dial != nil {
		mc.DialFunc = cfg.Dial
	}
	return mc, nil
}

type conn struct {
	db       *sql.DB
	killDB   *sql.DB
	database string
	// others holds pools for databases other than the profile's own.
	others sqlutil.DBPools
}

func (c *conn) Ping(ctx context.Context) error {
	return c.db.PingContext(ctx)
}

// withSession runs fn on a session in the profile's own database.
func (c *conn) withSession(ctx context.Context, fn func(*sql.Conn) error) error {
	return c.withSessionIn(ctx, "", fn)
}

// withSessionIn runs fn on a session whose current database is database; empty
// means the profile's own.
func (c *conn) withSessionIn(ctx context.Context, database string, fn func(*sql.Conn) error) error {
	db := c.db
	if database = strings.TrimSpace(database); database != "" && database != c.database {
		var err error
		if db, err = c.others.Get(database); err != nil {
			return err
		}
	}
	session, err := db.Conn(ctx)
	if err != nil {
		return driver.NotSent(err)
	}
	defer session.Close()

	var connID uint64
	if err := session.QueryRowContext(ctx, "SELECT CONNECTION_ID()").Scan(&connID); err != nil {
		return err
	}
	if c.killDB != nil {
		stop := watchKill(ctx, func() {
			killCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, _ = c.killDB.ExecContext(killCtx, fmt.Sprintf("KILL QUERY %d", connID))
		})
		defer stop()
	}
	return fn(session)
}

func (c *conn) Query(ctx context.Context, sqlText, database string, limit, offset int) (*driver.QueryResult, error) {
	page := driver.PrepareQueryPage(sqlText, limit, offset)
	var result *driver.QueryResult
	err := c.withSessionIn(ctx, database, func(session *sql.Conn) error {
		if driver.StatementVerb(sqlText) == "USE" {
			defer sqlutil.DiscardSession(session)
		}
		var err error
		result, err = sqlutil.Query(ctx, session, page.SQL, page.MaxRows)
		return err
	})
	if err != nil {
		return nil, err
	}
	return driver.FinishQueryPage(result, page), nil
}

func (c *conn) WithSession(ctx context.Context, database string, fn func(driver.ScriptSession) error) error {
	if fn == nil {
		return fmt.Errorf("session callback is required")
	}
	return c.withSessionIn(ctx, database, func(session *sql.Conn) error {
		// A script may leave SET, USE or temporary tables behind.
		defer sqlutil.DiscardSession(session)
		return fn(sqlutil.ScriptConn{DB: session, Tx: mysqlInTransaction})
	})
}

func mysqlInTransaction(ctx context.Context, session *sql.Conn) (bool, error) {
	var n int
	if err := session.QueryRowContext(ctx, "SELECT @@in_transaction").Scan(&n); err == nil {
		return n != 0, nil
	}
	// MySQL: ROLLBACK is a no-op outside a transaction.
	return true, nil
}

func (c *conn) Databases(ctx context.Context) ([]string, error) {
	var names []string
	err := c.withSession(ctx, func(session *sql.Conn) error {
		var err error
		names, err = sqlutil.ListStrings(ctx, session, "SHOW DATABASES")
		return err
	})
	return names, err
}

func (c *conn) ListTables(ctx context.Context, database string) ([]driver.TableInfo, error) {
	database = strings.TrimSpace(database)
	var out []driver.TableInfo
	err := c.withSession(ctx, func(session *sql.Conn) error {
		var (
			rows *sql.Rows
			err  error
		)
		if database == "" {
			rows, err = session.QueryContext(ctx, `
			SELECT table_schema, table_name, table_type
			FROM information_schema.tables
			WHERE table_schema = DATABASE()
			ORDER BY table_name`)
		} else {
			rows, err = session.QueryContext(ctx, `
			SELECT table_schema, table_name, table_type
			FROM information_schema.tables
			WHERE table_schema = ?
			ORDER BY table_name`, database)
		}
		if err != nil {
			return err
		}
		defer rows.Close()

		out = make([]driver.TableInfo, 0)
		for rows.Next() {
			var schema, name, tableType string
			if err := rows.Scan(&schema, &name, &tableType); err != nil {
				return err
			}
			out = append(out, driver.TableInfo{
				Database: schema,
				Schema:   schema,
				Name:     name,
				Type:     mysqlObjectType(tableType),
			})
		}
		return rows.Err()
	})
	return out, err
}

func (c *conn) SearchTables(ctx context.Context, database, query string, limit int) ([]driver.TableInfo, error) {
	query = strings.TrimSpace(query)
	limit = driver.ClampSearchLimit(limit)
	if query == "" {
		return []driver.TableInfo{}, nil
	}
	database = strings.TrimSpace(database)
	if database == "" {
		database = c.database
	}
	// A server-wide information_schema scan is unusable on catalogs with tens of
	// thousands of schemas (e.g. Ensembl). Require an explicit database.
	if database == "" {
		return []driver.TableInfo{}, nil
	}
	pattern := sqlutil.LikeContains(query)
	var out []driver.TableInfo
	err := c.withSession(ctx, func(session *sql.Conn) error {
		rows, err := session.QueryContext(ctx, `
			SELECT table_schema, table_name, table_type
			FROM information_schema.tables
			WHERE table_schema = ?
			  AND table_name LIKE ? ESCAPE '\\'
			ORDER BY table_name
			LIMIT ?`, database, pattern, limit)
		if err != nil {
			return err
		}
		defer rows.Close()

		out = make([]driver.TableInfo, 0)
		for rows.Next() {
			var schema, name, tableType string
			if err := rows.Scan(&schema, &name, &tableType); err != nil {
				return err
			}
			out = append(out, driver.TableInfo{
				Database: schema,
				Schema:   schema,
				Name:     name,
				Type:     mysqlObjectType(tableType),
			})
		}
		return rows.Err()
	})
	return out, err
}

func (c *conn) BrowseTable(ctx context.Context, req driver.TableBrowseRequest) (*driver.TableBrowseResult, error) {
	req = driver.ClampTableBrowse(req)
	if req.Name == "" {
		return nil, fmt.Errorf("table name is required")
	}
	dbName := req.Database
	if dbName == "" {
		dbName = req.Schema
	}
	qualified := mysqlQualified(dbName, req.Name)
	where, args, err := sqlutil.WhereClause(sqlutil.QuoteMySQL, sqlutil.Question, req.Filters)
	if err != nil {
		return nil, err
	}

	var out *driver.TableBrowseResult
	err = c.withSession(ctx, func(session *sql.Conn) error {
		start := time.Now()
		total, err := sqlutil.Count(ctx, session, "SELECT COUNT(*) FROM "+qualified+where, args...)
		if err != nil {
			return err
		}

		pk, err := mysqlPrimaryKey(ctx, session, dbName, req.Name)
		if err != nil {
			return err
		}
		order := sqlutil.OrderClause(sqlutil.QuoteMySQL, req.OrderBy, req.OrderDir)
		if order == "" {
			order = sqlutil.KeyOrderClause(sqlutil.QuoteMySQL, pk)
		}

		selectSQL := "SELECT * FROM " + qualified + where + order + " LIMIT ? OFFSET ?"
		selectArgs := append(append([]any{}, args...), req.Limit, req.Offset)
		result, err := sqlutil.QueryContext(ctx, session, req.Limit, selectSQL, selectArgs...)
		if err != nil {
			return err
		}
		out = driver.BrowseFromQuery(result, total)
		out.DurationMs = time.Since(start).Milliseconds()
		out.PrimaryKey = pk
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (c *conn) ApplyEdits(ctx context.Context, req driver.ApplyEditsRequest) error {
	req = driver.ClampApplyEdits(req)
	if req.Name == "" {
		return fmt.Errorf("table name is required")
	}
	dbName := req.Database
	if dbName == "" {
		dbName = req.Schema
	}
	return c.withSession(ctx, func(session *sql.Conn) error {
		pk, err := mysqlPrimaryKey(ctx, session, dbName, req.Name)
		if err != nil {
			return err
		}
		if len(pk) == 0 {
			return fmt.Errorf("table has no primary key")
		}

		tx, err := session.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()

		qualified := mysqlQualified(dbName, req.Name)
		err = sqlutil.ApplyRowEdits(ctx, func(ctx context.Context, q string, args ...any) (int64, error) {
			res, execErr := tx.ExecContext(ctx, q, args...)
			if execErr != nil {
				return 0, execErr
			}
			return res.RowsAffected()
		}, sqlutil.QuoteMySQL, sqlutil.Question, qualified, pk, req.Rows, nil)
		if err != nil {
			return err
		}
		return tx.Commit()
	})
}

func mysqlPrimaryKey(ctx context.Context, q sqlutil.Querier, database, name string) ([]string, error) {
	var (
		rows *sql.Rows
		err  error
	)
	if database == "" {
		rows, err = q.QueryContext(ctx, `
			SELECT COLUMN_NAME
			FROM information_schema.KEY_COLUMN_USAGE
			WHERE TABLE_SCHEMA = DATABASE()
			  AND TABLE_NAME = ?
			  AND CONSTRAINT_NAME = 'PRIMARY'
			ORDER BY ORDINAL_POSITION`, name)
	} else {
		rows, err = q.QueryContext(ctx, `
			SELECT COLUMN_NAME
			FROM information_schema.KEY_COLUMN_USAGE
			WHERE TABLE_SCHEMA = ?
			  AND TABLE_NAME = ?
			  AND CONSTRAINT_NAME = 'PRIMARY'
			ORDER BY ORDINAL_POSITION`, database, name)
	}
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

func mysqlQualified(database, name string) string {
	if database == "" {
		return sqlutil.QuoteMySQL(name)
	}
	return sqlutil.QuoteMySQL(database) + "." + sqlutil.QuoteMySQL(name)
}

func mysqlObjectType(tableType string) string {
	switch strings.ToUpper(strings.TrimSpace(tableType)) {
	case "VIEW", "SYSTEM VIEW":
		return driver.ObjectView
	default:
		return driver.ObjectTable
	}
}

func (c *conn) Close() error {
	errs := []error{c.others.Close(), c.db.Close()}
	if c.killDB != nil {
		errs = append(errs, c.killDB.Close())
	}
	return errors.Join(errs...)
}
