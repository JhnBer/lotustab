// Package drivers lists the database engines shipped with LotusTab.
package drivers

import (
	"lotustab/internal/core/driver"
	"lotustab/internal/drivers/clickhouse"
	"lotustab/internal/drivers/mysql"
	"lotustab/internal/drivers/postgres"
)

// All returns one instance of every shipped driver, in registration order.
// main.go registers exactly this list, and tests use it to check that each
// driver implements the expected capabilities.
func All() []driver.Driver {
	return []driver.Driver{
		postgres.New(),
		mysql.New(),
		clickhouse.New(),
	}
}
