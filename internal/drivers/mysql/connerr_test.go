package mysql

import (
	"database/sql"
	sqldriver "database/sql/driver"
	"errors"
	"fmt"
	"io"
	"testing"

	gomysql "github.com/go-sql-driver/mysql"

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
		{"server error", &gomysql.MySQLError{Number: 1054, Message: "Unknown column 'geofence'"}, driver.ConnOK},
		{"query interrupted (our KILL QUERY)", &gomysql.MySQLError{Number: 1317}, driver.ConnOK},
		{"server shutdown", &gomysql.MySQLError{Number: 1053}, driver.ConnMaybeSent},
		{"connection killed", &gomysql.MySQLError{Number: 1927}, driver.ConnMaybeSent},
		{"idle disconnect", &gomysql.MySQLError{Number: 4031}, driver.ConnMaybeSent},
		{"plain error", errors.New("eof in text"), driver.ConnOK},
		{"bad conn (nothing written)", sqldriver.ErrBadConn, driver.ConnNotSent},
		{"conn done", fmt.Errorf("exec: %w", sql.ErrConnDone), driver.ConnNotSent},
		{"not sent mark", driver.NotSent(gomysql.ErrInvalidConn), driver.ConnNotSent},
		{"invalid conn (mid-command)", gomysql.ErrInvalidConn, driver.ConnMaybeSent},
		{"network", fmt.Errorf("read: %w", io.ErrUnexpectedEOF), driver.ConnMaybeSent},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := d.ClassifyError(tc.err); got != tc.want {
				t.Fatalf("ClassifyError(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}
