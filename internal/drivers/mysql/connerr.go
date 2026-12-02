package mysql

import (
	"database/sql"
	sqldriver "database/sql/driver"
	"errors"

	gomysql "github.com/go-sql-driver/mysql"

	"lotustab/internal/core/driver"
)

// Server errors after which the session is gone.
const (
	erServerShutdown           = 1053 // ER_SERVER_SHUTDOWN
	erConnectionKilled         = 1927 // ER_CONNECTION_KILLED (MariaDB, KILL CONNECTION)
	erClientInteractionTimeout = 4031 // ER_CLIENT_INTERACTION_TIMEOUT (MySQL 8.0.24+ idle disconnect)
)

// ClassifyError implements driver.ErrorClassifier.
//
// go-sql-driver/mysql returns driver.ErrBadConn only when nothing was written
// to the socket, so it is safe to retry. ErrInvalidConn means the connection
// broke mid-command and the server may have executed it.
func (d *Driver) ClassifyError(err error) driver.ConnFailure {
	if err == nil {
		return driver.ConnOK
	}
	var myErr *gomysql.MySQLError
	if errors.As(err, &myErr) {
		switch myErr.Number {
		case erServerShutdown, erConnectionKilled, erClientInteractionTimeout:
			return driver.ConnMaybeSent
		}
		return driver.ConnOK
	}
	if driver.IsNotSent(err) || errors.Is(err, sqldriver.ErrBadConn) || errors.Is(err, sql.ErrConnDone) {
		return driver.ConnNotSent
	}
	if errors.Is(err, gomysql.ErrInvalidConn) {
		return driver.ConnMaybeSent
	}
	return driver.ClassifyGeneric(err)
}

var _ driver.ErrorClassifier = (*Driver)(nil)
