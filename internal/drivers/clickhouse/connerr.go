package clickhouse

import (
	"database/sql"
	sqldriver "database/sql/driver"
	"errors"

	"github.com/ClickHouse/clickhouse-go/v2"

	"lotustab/internal/core/driver"
)

// ClassifyError implements driver.ErrorClassifier.
//
// Unlike go-sql-driver/mysql, clickhouse-go's database/sql adapter turns any
// EOF / EPIPE / ECONNRESET / *net.OpError into driver.ErrBadConn, including
// after the query was sent. So ErrBadConn here means "maybe sent"; only
// failures marked with driver.NotSent (session acquire) are safe to retry.
func (d *Driver) ClassifyError(err error) driver.ConnFailure {
	if err == nil {
		return driver.ConnOK
	}
	var chErr *clickhouse.Exception
	if errors.As(err, &chErr) {
		return driver.ConnOK
	}
	if driver.IsNotSent(err) || errors.Is(err, sql.ErrConnDone) {
		return driver.ConnNotSent
	}
	if errors.Is(err, sqldriver.ErrBadConn) {
		return driver.ConnMaybeSent
	}
	return driver.ClassifyGeneric(err)
}

var _ driver.ErrorClassifier = (*Driver)(nil)
