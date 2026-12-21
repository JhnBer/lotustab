package postgres

import "lotustab/internal/core/driver"

// SQLSyntax implements driver.SyntaxProvider.
func (d *Driver) SQLSyntax() driver.SQLSyntax {
	return driver.SQLSyntax{
		Keywords:            driver.Words(postgresKeywords),
		ReservedWords:       driver.Words(postgresReservedWords),
		Types:               driver.Words(postgresTypes),
		Functions:           driver.Words(postgresFunctions),
		IdentifierQuotes:    `"`,
		FoldsIdentifiers:    true,
		DollarQuotedStrings: true,
		OperatorChars:       "+-*/<>=~!@#%^&|`?",
		Qualifier:           driver.QualifierSchema,
		DefaultSchema:       "public",
	}
}
