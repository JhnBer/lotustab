package mysql

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
)

// maxScriptStatement guards against a file without delimiters (or not SQL at
// all) being buffered whole.
const maxScriptStatement = 512 << 20

// scriptScanner splits a MySQL script the way the mysql command-line client
// does: it honours DELIMITER, drops -- / # / plain block comments, keeps
// executable /*! ... */ comments, and does not split inside quotes.
type scriptScanner struct {
	r     *bufio.Reader
	delim string
	buf   bytes.Buffer
	limit int
}

func newScriptScanner(r io.Reader) *scriptScanner {
	return &scriptScanner{r: bufio.NewReaderSize(r, 256<<10), delim: ";", limit: maxScriptStatement}
}

// Next returns the next non-empty statement without its delimiter, or io.EOF.
func (s *scriptScanner) Next() (string, error) {
	for {
		stmt, err := s.scan()
		if stmt != "" {
			return stmt, nil
		}
		if err != nil {
			return "", err
		}
	}
}

// scan reads one delimiter-terminated piece. It returns "" for pieces that
// hold only comments or whitespace, and io.EOF once the input is exhausted.
func (s *scriptScanner) scan() (string, error) {
	s.buf.Reset()
	for {
		if s.buf.Len() > s.limit {
			return "", fmt.Errorf("statement is larger than %d MiB; is the file a SQL script?", s.limit>>20)
		}
		c, err := s.r.ReadByte()
		if err != nil {
			if !errors.Is(err, io.EOF) {
				return "", err
			}
			if stmt := s.text(); stmt != "" {
				return stmt, nil
			}
			return "", io.EOF
		}
		switch {
		case c == '\'' || c == '"' || c == '`':
			s.buf.WriteByte(c)
			if err := s.quoted(c); err != nil {
				return "", err
			}
		case c == '#':
			if err := s.skipLine(); err != nil {
				return "", err
			}
			s.buf.WriteByte('\n')
		case c == '-' && s.lineCommentAhead():
			if err := s.skipLine(); err != nil {
				return "", err
			}
			s.buf.WriteByte('\n')
		case c == '/' && s.peekByte() == '*':
			_, _ = s.r.ReadByte()
			if err := s.blockComment(); err != nil {
				return "", err
			}
		case (c == 'd' || c == 'D') && s.atStatementStart():
			ok, err := s.delimiterCommand()
			if err != nil {
				return "", err
			}
			if ok {
				return "", nil
			}
			s.buf.WriteByte(c)
		case c == s.delim[0] && s.delimiterAhead():
			return s.text(), nil
		default:
			s.buf.WriteByte(c)
		}
	}
}

func (s *scriptScanner) text() string {
	return strings.TrimSpace(s.buf.String())
}

func (s *scriptScanner) atStatementStart() bool {
	return len(bytes.TrimSpace(s.buf.Bytes())) == 0
}

func (s *scriptScanner) peekByte() byte {
	b, err := s.r.Peek(1)
	if err != nil {
		return 0
	}
	return b[0]
}

// delimiterAhead consumes the rest of the delimiter after its first byte.
func (s *scriptScanner) delimiterAhead() bool {
	rest := s.delim[1:]
	if rest == "" {
		return true
	}
	b, err := s.r.Peek(len(rest))
	if err != nil || string(b) != rest {
		return false
	}
	_, _ = s.r.Discard(len(rest))
	return true
}

// lineCommentAhead reports whether "-" starts a "-- " comment. MySQL needs
// whitespace or a control character after the second dash ("--1" is not a comment).
func (s *scriptScanner) lineCommentAhead() bool {
	b, _ := s.r.Peek(2)
	if len(b) == 0 || b[0] != '-' {
		return false
	}
	return len(b) == 1 || b[1] <= ' '
}

func (s *scriptScanner) skipLine() error {
	for {
		c, err := s.r.ReadByte()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if c == '\n' {
			return nil
		}
	}
}

// blockComment runs after "/*". Executable comments (/*! and /*+ hints) are
// SQL the server runs, so they are kept verbatim; others become one space.
func (s *scriptScanner) blockComment() error {
	keep := false
	if p := s.peekByte(); p == '!' || p == '+' {
		keep = true
		s.buf.WriteString("/*")
	}
	var prev byte
	for {
		c, err := s.r.ReadByte()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if keep {
			s.buf.WriteByte(c)
		}
		if prev == '*' && c == '/' {
			if !keep {
				s.buf.WriteByte(' ')
			}
			return nil
		}
		prev = c
	}
}

// quoted copies a quoted string or identifier after its opening quote.
func (s *scriptScanner) quoted(q byte) error {
	for {
		if s.buf.Len() > s.limit {
			return fmt.Errorf("unterminated quote: statement is larger than %d MiB", s.limit>>20)
		}
		c, err := s.r.ReadByte()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		s.buf.WriteByte(c)
		if c == '\\' && q != '`' {
			next, err := s.r.ReadByte()
			if err != nil {
				if errors.Is(err, io.EOF) {
					return nil
				}
				return err
			}
			s.buf.WriteByte(next)
			continue
		}
		if c == q {
			if s.peekByte() == q {
				_, _ = s.r.ReadByte()
				s.buf.WriteByte(q)
				continue
			}
			return nil
		}
	}
}

// delimiterCommand handles a client-side "DELIMITER <token>" line after its
// already-read first letter. It reports false (consuming nothing more) when
// the input is not a DELIMITER command.
func (s *scriptScanner) delimiterCommand() (bool, error) {
	const word = "elimiter"
	b, _ := s.r.Peek(len(word) + 1)
	if len(b) < len(word)+1 || !strings.EqualFold(string(b[:len(word)]), word) {
		return false, nil
	}
	if sep := b[len(word)]; sep != ' ' && sep != '\t' {
		return false, nil
	}
	_, _ = s.r.Discard(len(word))
	line, err := s.r.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return false, fmt.Errorf("DELIMITER needs a value")
	}
	s.delim = fields[0]
	return true, nil
}
