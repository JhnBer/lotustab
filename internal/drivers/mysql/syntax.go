package mysql

import "lotustab/internal/core/driver"

// SQLSyntax implements driver.SyntaxProvider.
func (d *Driver) SQLSyntax() driver.SQLSyntax {
	return driver.SQLSyntax{
		Keywords:            driver.Words(mysqlKeywords),
		ReservedWords:       driver.Words(mysqlReservedWords),
		Types:               driver.Words(mysqlTypes),
		Functions:           driver.Words(mysqlFunctions),
		IdentifierQuotes:    "`",
		BackslashEscapes:    true,
		DoubleQuotedStrings: true,
		HashComments:        true,
		SpaceAfterDashes:    true,
		OperatorChars:       "*+-%<>!=&|^~/",
		VariablePrefixes:    "@?",
		Qualifier:           driver.QualifierDatabase,
	}
}
