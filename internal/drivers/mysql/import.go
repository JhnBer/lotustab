package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	gomysql "github.com/go-sql-driver/mysql"

	"lotustab/internal/core/driver"
	"lotustab/internal/drivers/sqlutil"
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
	var res *driver.ImportResult
	err := c.withSessionIn(ctx, req.Database, func(session *sql.Conn) error {
		defer sqlutil.DiscardSession(session)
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

var (
	_ driver.ImportDriver   = (*Driver)(nil)
	_ driver.ScriptImporter = (*conn)(nil)
)
