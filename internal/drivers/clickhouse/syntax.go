package clickhouse

import "lotustab/internal/core/driver"

// SQLSyntax implements driver.SyntaxProvider.
func (d *Driver) SQLSyntax() driver.SQLSyntax {
	return driver.SQLSyntax{
		Keywords:               driver.Words(clickhouseKeywords),
		ReservedWords:          driver.Words(clickhouseReservedWords),
		Types:                  driver.Words(clickhouseTypes),
		Functions:              driver.Words(clickhouseFunctions),
		CaseSensitiveFunctions: true,
		IdentifierQuotes:       "`\"",
		BackslashEscapes:       true,
		DollarQuotedStrings:    true,
		HashComments:           true,
		OperatorChars:          "*+-%<>!=&|^~/?",
		Qualifier:              driver.QualifierDatabase,
	}
}
