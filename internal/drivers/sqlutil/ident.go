package sqlutil

import (
	"strconv"
	"strings"
	"unicode"
)

// ValidIdent reports whether s is a safe unquoted SQL identifier.
func ValidIdent(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		if unicode.IsLetter(r) || r == '_' {
			continue
		}
		if i > 0 && (unicode.IsDigit(r) || r == '$') {
			continue
		}
		return false
	}
	return true
}

// NormalizeWhere trims a user-supplied predicate: surrounding space, a trailing
// semicolon, and an optional leading WHERE keyword.
func NormalizeWhere(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimRight(s, "; \t\n\r")
	s = strings.TrimSpace(s)
	if len(s) >= 5 && strings.EqualFold(s[:5], "where") {
		rest := s[5:]
		if rest == "" || rest[0] == ' ' || rest[0] == '\t' || rest[0] == '\n' || rest[0] == '\r' {
			s = strings.TrimSpace(rest)
		}
	}
	return s
}

// SelectStar builds SELECT * FROM <qualified> with an optional WHERE clause.
func SelectStar(qualified, where string) string {
	q := "SELECT * FROM " + qualified
	if where = NormalizeWhere(where); where != "" {
		q += " WHERE " + where
	}
	return q
}

// QuoteMySQL wraps an identifier in backticks, doubling internal backticks.
func QuoteMySQL(ident string) string {
	return "`" + strings.ReplaceAll(ident, "`", "``") + "`"
}

// QuoteClickHouse wraps an identifier in backticks, doubling internal backticks.
// Unlike MySQL, ClickHouse also reads backslash escapes inside backticks.
func QuoteClickHouse(ident string) string {
	return QuoteMySQL(strings.ReplaceAll(ident, `\`, `\\`))
}

// QuotePostgres wraps an identifier in double quotes, doubling internal quotes.
func QuotePostgres(ident string) string {
	return `"` + strings.ReplaceAll(ident, `"`, `""`) + `"`
}

// QuoteString wraps a value in single quotes, doubling internal quotes. It is
// only safe where a backslash is an ordinary character (PostgreSQL). Use
// QuoteStringBackslash for MySQL and ClickHouse.
func QuoteString(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

var backslashLiteral = strings.NewReplacer(`\`, `\\`, `'`, `''`, "\x00", `\0`)

// QuoteStringBackslash wraps a value in single quotes for engines that read
// backslash escapes in string literals (MySQL, ClickHouse). Quotes are doubled
// rather than backslash-escaped, so the literal still cannot be closed early
// when MySQL runs with NO_BACKSLASH_ESCAPES.
func QuoteStringBackslash(s string) string {
	return "'" + backslashLiteral.Replace(s) + "'"
}

// FormatDefault returns a SQL DEFAULT expression. Bare keywords, numbers, and
// already-quoted / cast expressions are passed through; other values go
// through quote, the string quoting of the target engine.
func FormatDefault(quote func(string) string, expr string) string {
	if expr == "" {
		return quote("")
	}
	s := strings.TrimSpace(expr)
	if s == "" {
		return quote("")
	}
	upper := strings.ToUpper(s)
	switch {
	case upper == "NULL", upper == "TRUE", upper == "FALSE":
		return s
	case strings.HasPrefix(upper, "CURRENT_"), strings.HasPrefix(upper, "LOCALTIME"), strings.HasPrefix(upper, "LOCALTIMESTAMP"), strings.HasPrefix(upper, "NOW("):
		return s
	case strings.Contains(s, "::"), strings.Contains(s, "("):
		return s
	case (strings.HasPrefix(s, "'") && strings.HasSuffix(s, "'")) || (strings.HasPrefix(s, `"`) && strings.HasSuffix(s, `"`)):
		return s
	}
	if _, err := strconv.ParseFloat(s, 64); err == nil {
		return s
	}
	return quote(s)
}

// LikeContains returns a LIKE/ILIKE pattern that matches any string containing query.
// %, _, and \ in query are escaped with a backslash.
func LikeContains(query string) string {
	return "%" + EscapeLike(query) + "%"
}

// EscapeLike escapes LIKE wildcards so they match literally.
func EscapeLike(query string) string {
	var b strings.Builder
	b.Grow(len(query))
	for i := 0; i < len(query); i++ {
		c := query[i]
		if c == '%' || c == '_' || c == '\\' {
			b.WriteByte('\\')
		}
		b.WriteByte(c)
	}
	return b.String()
}

// OrderClause returns a leading ORDER BY fragment, or empty if orderBy is unset.
func OrderClause(quote func(string) string, orderBy, orderDir string) string {
	if orderBy == "" {
		return ""
	}
	dir := "ASC"
	if strings.EqualFold(orderDir, "desc") {
		dir = "DESC"
	}
	return " ORDER BY " + quote(orderBy) + " " + dir
}

// KeyOrderClause returns a leading ORDER BY fragment for key columns, each ASC.
// An empty key returns an empty string. Browse uses this only when the user has
// not chosen a sort column.
func KeyOrderClause(quote func(string) string, key []string) string {
	parts := make([]string, 0, len(key))
	for _, col := range key {
		if col == "" {
			continue
		}
		parts = append(parts, quote(col)+" ASC")
	}
	if len(parts) == 0 {
		return ""
	}
	return " ORDER BY " + strings.Join(parts, ", ")
}
