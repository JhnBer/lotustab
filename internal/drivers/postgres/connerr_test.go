package postgres

import (
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/puddle/v2"

	"lotustab/internal/core/driver"
)

type safeToRetryErr struct{}

func (safeToRetryErr) Error() string     { return "write failed" }
func (safeToRetryErr) SafeToRetry() bool { return true }

func TestClassifyError(t *testing.T) {
	d := New()
	cases := []struct {
		name string
		err  error
		want driver.ConnFailure
	}{
		{"nil", nil, driver.ConnOK},
		{"server error", &pgconn.PgError{Code: "42703", Message: `column "geofence" does not exist`}, driver.ConnOK},
		{"server error wins over not-sent mark", driver.NotSent(&pgconn.PgError{Code: "23505"}), driver.ConnOK},
		{"backend terminated", &pgconn.PgError{Severity: "FATAL", Code: "57P01", Message: "terminating connection due to administrator command"}, driver.ConnMaybeSent},
		{"admin shutdown without severity", &pgconn.PgError{Code: "57P01"}, driver.ConnMaybeSent},
		{"connection exception class", &pgconn.PgError{Code: "08006"}, driver.ConnMaybeSent},
		{"connect error wrapping fatal auth", &pgconn.ConnectError{}, driver.ConnNotSent},
		{"plain error", errors.New("eof in text"), driver.ConnOK},
		{"connect error", fmt.Errorf("open: %w", &pgconn.ConnectError{}), driver.ConnNotSent},
		{"closed pool", puddle.ErrClosedPool, driver.ConnNotSent},
		{"safe to retry", fmt.Errorf("query: %w", safeToRetryErr{}), driver.ConnNotSent},
		{"not sent mark", driver.NotSent(io.EOF), driver.ConnNotSent},
		{"lost while reading", fmt.Errorf("receive: %w", io.ErrUnexpectedEOF), driver.ConnMaybeSent},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := d.ClassifyError(tc.err); got != tc.want {
				t.Fatalf("ClassifyError(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}
