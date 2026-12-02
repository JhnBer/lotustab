package clickhouse

import (
	"database/sql"
	sqldriver "database/sql/driver"
	"errors"
	"io"
	"testing"

	"github.com/ClickHouse/clickhouse-go/v2"

	"lotustab/internal/core/driver"
)

func TestClassifyError(t *testing.T) {
	d := New()
	cases := []struct {
		name string
		err  error
		want driver.ConnFailure
	}{
		{"nil", nil, driver.ConnOK},
		{"server error", &clickhouse.Exception{Code: 47, Message: "Missing columns: 'geofence'"}, driver.ConnOK},
		{"plain error", errors.New("eof in text"), driver.ConnOK},
		{"not sent mark", driver.NotSent(io.EOF), driver.ConnNotSent},
		{"conn done", sql.ErrConnDone, driver.ConnNotSent},
		// clickhouse-go maps post-send EOF/EPIPE/ECONNRESET to ErrBadConn.
		{"bad conn", sqldriver.ErrBadConn, driver.ConnMaybeSent},
		{"network", io.EOF, driver.ConnMaybeSent},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := d.ClassifyError(tc.err); got != tc.want {
				t.Fatalf("ClassifyError(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}
