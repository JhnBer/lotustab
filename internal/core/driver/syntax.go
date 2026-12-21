package driver

import "strings"

// SyntaxProvider is an optional Driver capability: it describes the engine's
// SQL to the query editor. The frontend builds highlighting and completion from
// this description alone, so a new engine needs no frontend code. Without it
// the editor falls back to standard SQL. Shipped drivers must implement it
// (enforced by a test in internal/drivers).
type SyntaxProvider interface {
	SQLSyntax() SQLSyntax
}

// QualifierKind says what stands before the dot in a qualified table name.
type QualifierKind string

const (
	// QualifierSchema is schema.table inside the connected database (PostgreSQL).
	QualifierSchema QualifierKind = "schema"
	// QualifierDatabase is database.table across the server (MySQL, ClickHouse).
	QualifierDatabase QualifierKind = "database"
)

// SQLSyntax describes lexical rules, vocabulary and naming of one SQL dialect.
type SQLSyntax struct {
	// Keywords may also be used as plain names; ReservedWords must be quoted.
	// The two lists do not overlap.
	Keywords      []string `json:"keywords"`
	ReservedWords []string `json:"reservedWords"`
	Types         []string `json:"types"`
	Functions     []string `json:"functions"`
	// CaseSensitiveFunctions means function names must keep their spelling.
	CaseSensitiveFunctions bool `json:"caseSensitiveFunctions"`

	// IdentifierQuotes are the characters that quote names; the first one is
	// used for inserted names.
	IdentifierQuotes string `json:"identifierQuotes"`
	// FoldsIdentifiers means unquoted names are lower-cased by the server, so
	// names with capital letters need quotes.
	FoldsIdentifiers bool `json:"foldsIdentifiers"`

	BackslashEscapes    bool `json:"backslashEscapes"`
	DoubleQuotedStrings bool `json:"doubleQuotedStrings"`
	DollarQuotedStrings bool `json:"dollarQuotedStrings"`
	HashComments        bool `json:"hashComments"`
	// SpaceAfterDashes means -- starts a comment only before a space.
	SpaceAfterDashes bool   `json:"spaceAfterDashes"`
	OperatorChars    string `json:"operatorChars"`
	// VariablePrefixes are characters that start a variable or parameter.
	VariablePrefixes string `json:"variablePrefixes"`

	Qualifier QualifierKind `json:"qualifier"`
	// DefaultSchema holds tables that need no qualifier. Only for QualifierSchema.
	DefaultSchema string `json:"defaultSchema"`
}

// SyntaxOf returns the syntax d describes, or nil.
func SyntaxOf(d Driver) *SQLSyntax {
	p, ok := d.(SyntaxProvider)
	if !ok {
		return nil
	}
	s := p.SQLSyntax()
	return &s
}

// Words splits a space-separated word list.
func Words(list string) []string {
	return strings.Fields(list)
}
