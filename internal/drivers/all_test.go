package drivers

import (
	"strings"
	"testing"

	"lotustab/internal/core/driver"
)

// Optional driver interfaces are still required for shipped engines: without
// an ErrorClassifier the app treats every lost connection as "maybe sent" and
// never retries, which silently degrades reconnect behaviour.
func TestDriversImplementErrorClassifier(t *testing.T) {
	for _, d := range All() {
		if _, ok := d.(driver.ErrorClassifier); !ok {
			t.Errorf("driver %q does not implement driver.ErrorClassifier", d.ID())
		}
	}
}

// Without a SyntaxProvider the query editor silently falls back to standard SQL.
func TestDriversDescribeSyntax(t *testing.T) {
	for _, d := range All() {
		s := driver.SyntaxOf(d)
		if s == nil {
			t.Errorf("driver %q does not implement driver.SyntaxProvider", d.ID())
			continue
		}
		lists := map[string][]string{
			"keywords": s.Keywords, "reservedWords": s.ReservedWords, "types": s.Types, "functions": s.Functions,
		}
		for name, words := range lists {
			if len(words) == 0 {
				t.Errorf("driver %q: %s is empty", d.ID(), name)
			}
			seen := map[string]bool{}
			for _, w := range words {
				if seen[w] {
					t.Errorf("driver %q: %s lists %q twice", d.ID(), name, w)
				}
				seen[w] = true
			}
		}
		reserved := map[string]bool{}
		for _, w := range s.ReservedWords {
			reserved[w] = true
		}
		for _, w := range s.Keywords {
			if reserved[w] {
				t.Errorf("driver %q: %q is both a keyword and a reserved word", d.ID(), w)
			}
		}
		for _, w := range append(append([]string{}, s.Keywords...), s.ReservedWords...) {
			if w != strings.ToLower(w) {
				t.Errorf("driver %q: keyword %q must be lower-case", d.ID(), w)
			}
		}
		if s.IdentifierQuotes == "" {
			t.Errorf("driver %q: identifierQuotes is empty", d.ID())
		}
		switch s.Qualifier {
		case driver.QualifierSchema:
			if s.DefaultSchema == "" {
				t.Errorf("driver %q: defaultSchema is empty", d.ID())
			}
		case driver.QualifierDatabase:
			if s.DefaultSchema != "" {
				t.Errorf("driver %q: defaultSchema is only for qualifier %q", d.ID(), driver.QualifierSchema)
			}
		default:
			t.Errorf("driver %q: unknown qualifier %q", d.ID(), s.Qualifier)
		}
	}
}

func TestDriverIDsUnique(t *testing.T) {
	reg := driver.NewRegistry()
	for _, d := range All() {
		if err := reg.Register(d); err != nil {
			t.Fatal(err)
		}
	}
}
