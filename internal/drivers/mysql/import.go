package mysql

import (
	"context"
	"database/sql"
	sqldriver "database/sql/driver"
	"errors"
	"fmt"
	"strings"

	gomysql "github.com/go-sql-driver/mysql"

	"lotustab/internal/core/driver"
)

// ImportFormats implements driver.ImportDriver.
func (d *Driver) ImportFormats() []string {
	return []string{driver.ImportFormatSQL}
}

// ImportScript implements driver.ScriptImporter. The script runs on its own
// session, which is discarded afterwards so that USE, SET (for example
// FOREIGN_KEY_CHECKS=0) and any transaction the script leaves open never reach
// the pool.
func (c *conn) ImportScript(ctx context.Context, req driver.ImportScriptRequest, progress func(driver.ImportProgress)) (*driver.ImportResult, error) {
	if req.Script == nil {
		return nil, fmt.Errorf("script is required")
	}
	database := strings.TrimSpace(req.Database)
	var res *driver.ImportResult
	err := c.withSession(ctx, func(session *sql.Conn) error {
		defer discardSession(session)
		if database != "" {
			if _, err := session.ExecContext(ctx, mysqlUse(database)); err != nil {
				return err
			}
		}
		var replacer *tableReplacer
		if req.ReplaceTables {
			replacer = newTableReplacer(session)
		}
		exec := func(ctx context.Context, stmt string) error {
			var err error
			if replacer != nil {
				err = replacer.before(ctx, stmt)
			}
			if err == nil {
				_, err = session.ExecContext(ctx, stmt)
			}
			if err == nil || skippableImportError(err) {
				return err
			}
			return driver.AbortImport(err)
		}
		var runErr error
		res, runErr = driver.RunImport(ctx, newScriptScanner(req.Script), exec, req.ContinueOnError, progress)
		return runErr
	})
	return res, err
}

// skippableImportError reports whether a failed statement left the session
// usable, so a "continue on error" import may go on.
func skippableImportError(err error) bool {
	var myErr *gomysql.MySQLError
	if !errors.As(err, &myErr) {
		return false
	}
	return (&Driver{}).ClassifyError(err) == driver.ConnOK
}

// discardSession closes the physical connection instead of returning it to
// the pool: database/sql drops a connection whose Raw callback reports ErrBadConn.
func discardSession(session *sql.Conn) {
	_ = session.Raw(func(any) error { return sqldriver.ErrBadConn })
}

var (
	_ driver.ImportDriver   = (*Driver)(nil)
	_ driver.ScriptImporter = (*conn)(nil)
)
