package mysql

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"lotustab/internal/drivers/sqlutil"
)

// tableReplacer drops an existing table right before the script creates one
// with the same name.
type tableReplacer struct {
	session *sql.Conn
	// seen holds tables the script already created. They are not dropped again,
	// so a repeated CREATE TABLE IF NOT EXISTS keeps the rows imported so far.
	seen map[string]bool
}

func newTableReplacer(session *sql.Conn) *tableReplacer {
	return &tableReplacer{session: session, seen: map[string]bool{}}
}

// before runs ahead of stmt; it does nothing unless stmt is a CREATE TABLE.
func (r *tableReplacer) before(ctx context.Context, stmt string) error {
	database, table, ok := parseCreateTable(stmt)
	if !ok {
		return nil
	}
	var current sql.NullString
	var fkChecks bool
	if err := r.session.QueryRowContext(ctx, "SELECT DATABASE(), @@SESSION.foreign_key_checks").Scan(&current, &fkChecks); err != nil {
		return err
	}
	if database == "" {
		database = current.String
	}
	if database == "" {
		return nil // CREATE TABLE itself reports that no database is selected.
	}
	// Names may be case-insensitive on the server. Treating T and t as one table
	// can at worst skip a drop, never lose imported rows.
	key := strings.ToLower(database + "\x00" + table)
	if r.seen[key] {
		return nil
	}
	// A table referenced by foreign keys cannot be dropped while they are checked.
	if fkChecks {
		if _, err := r.session.ExecContext(ctx, "SET SESSION foreign_key_checks = 0"); err != nil {
			return err
		}
	}
	_, dropErr := r.session.ExecContext(ctx, "DROP TABLE IF EXISTS "+sqlutil.QuoteMySQL(database)+"."+sqlutil.QuoteMySQL(table))
	if fkChecks {
		if _, err := r.session.ExecContext(ctx, "SET SESSION foreign_key_checks = 1"); err != nil {
			return err
		}
	}
	if dropErr != nil {
		return fmt.Errorf("drop existing table %s: %w", table, dropErr)
	}
	r.seen[key] = true
	return nil
}

// parseCreateTable returns the table a CREATE TABLE statement creates. The
// database is empty when the name is not qualified. Temporary tables, CREATE OR
// REPLACE and statements wrapped whole in a /*! */ comment (which the server
// may skip) are not matched. stmt comes from scriptScanner, so plain comments
// are already gone.
func parseCreateTable(stmt string) (database, table string, ok bool) {
	p := &createParser{s: stmt}
	if !p.word("CREATE") {
		return "", "", false
	}
	p.space()
	if !p.word("TABLE") {
		return "", "", false
	}
	p.space()
	if start := p.s; p.word("IF") {
		p.space()
		if p.word("NOT") {
			p.space()
			if !p.word("EXISTS") {
				return "", "", false
			}
			p.space()
		} else {
			p.s = start
		}
	}
	table = p.ident()
	if table == "" {
		return "", "", false
	}
	p.space()
	if strings.HasPrefix(p.s, ".") {
		p.s = p.s[1:]
		p.space()
		database, table = table, p.ident()
		if table == "" {
			return "", "", false
		}
	}
	return database, table, true
}

type createParser struct{ s string }

// space skips whitespace and the markers of executable comments, as in
// "CREATE TABLE /*!32312 IF NOT EXISTS*/ `t`".
func (p *createParser) space() {
	for {
		p.s = strings.TrimLeft(p.s, " \t\r\n\f\v")
		switch {
		case strings.HasPrefix(p.s, "/*!"):
			p.s = strings.TrimLeft(p.s[3:], "0123456789")
		case strings.HasPrefix(p.s, "*/"):
			p.s = p.s[2:]
		default:
			return
		}
	}
}

// word consumes a keyword, case-insensitively, when it is a whole word.
func (p *createParser) word(w string) bool {
	if len(p.s) < len(w) || !strings.EqualFold(p.s[:len(w)], w) {
		return false
	}
	if len(p.s) > len(w) && isBareIdentByte(p.s[len(w)]) {
		return false
	}
	p.s = p.s[len(w):]
	return true
}

// ident consumes a quoted or bare identifier; empty means there is none.
func (p *createParser) ident() string {
	if p.s == "" {
		return ""
	}
	if q := p.s[0]; q == '`' || q == '"' {
		var b strings.Builder
		for i := 1; i < len(p.s); i++ {
			if p.s[i] != q {
				b.WriteByte(p.s[i])
				continue
			}
			if i+1 < len(p.s) && p.s[i+1] == q {
				b.WriteByte(q)
				i++
				continue
			}
			p.s = p.s[i+1:]
			return b.String()
		}
		return ""
	}
	n := 0
	for n < len(p.s) && isBareIdentByte(p.s[n]) {
		n++
	}
	id := p.s[:n]
	p.s = p.s[n:]
	return id
}

func isBareIdentByte(c byte) bool {
	return c == '_' || c == '$' || c >= 0x80 ||
		(c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}
