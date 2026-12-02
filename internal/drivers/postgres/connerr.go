package postgres

import (
	"errors"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/puddle/v2"

	"lotustab/internal/core/driver"
)

// ClassifyError implements driver.ErrorClassifier.
//
// Dial/handshake failures come as *pgconn.ConnectError, and an Acquire on a
// pool closed by Conn.Close returns puddle.ErrClosedPool; neither reaches the
// server. pgx marks errors that happened before any byte of the request was
// written (zero-byte write, "conn closed") with SafeToRetry. A server error
// that ends the session (pg_terminate_backend, shutdown) arrives as a FATAL
// *pgconn.PgError while the statement was running.
func (d *Driver) ClassifyError(err error) driver.ConnFailure {
	if err == nil {
		return driver.ConnOK
	}
	var connectErr *pgconn.ConnectError
	if errors.As(err, &connectErr) {
		return driver.ConnNotSent
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		if pgSessionTerminated(pgErr) {
			return driver.ConnMaybeSent
		}
		return driver.ConnOK
	}
	if pgconn.Timeout(err) {
		return driver.ConnOK
	}
	if errors.Is(err, puddle.ErrClosedPool) || pgconn.SafeToRetry(err) {
		return driver.ConnNotSent
	}
	return driver.ClassifyGeneric(err)
}

// pgSessionTerminated reports server errors after which the session is gone:
// FATAL/PANIC severity, class 08 (connection exception), and 57P01-57P03
// (admin shutdown, crash shutdown, cannot connect now).
func pgSessionTerminated(e *pgconn.PgError) bool {
	switch e.Severity {
	case "FATAL", "PANIC":
		return true
	}
	switch e.Code {
	case "57P01", "57P02", "57P03":
		return true
	}
	return strings.HasPrefix(e.Code, "08")
}

var _ driver.ErrorClassifier = (*Driver)(nil)
