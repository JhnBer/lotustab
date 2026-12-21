package driver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
)

// ImportFormatSQL is a plain or gzip-compressed SQL script.
const ImportFormatSQL = "sql"

// ImportDriver is an optional Driver capability: the engine can import files.
// ImportFormats lists the accepted formats (for example ImportFormatSQL); the
// frontend offers import only for drivers that report at least one.
type ImportDriver interface {
	ImportFormats() []string
}

// ScriptImporter is an optional Conn capability: run a SQL script on one
// isolated session. Session state the script changes (USE, SET, open
// transactions) must not leak into later queries on the same connection.
type ScriptImporter interface {
	ImportScript(ctx context.Context, req ImportScriptRequest, progress func(ImportProgress)) (*ImportResult, error)
}

// StatementScanner yields the statements of a script one at a time.
type StatementScanner interface {
	// Next returns the next non-empty statement, or io.EOF after the last one.
	Next() (string, error)
}

// ImportScriptRequest describes one script import.
type ImportScriptRequest struct {
	// Script is read once, from start to end.
	Script io.Reader
	// Database is selected before the first statement; empty keeps the
	// connection default (the script may still switch with USE).
	Database string
	// ContinueOnError skips statements the server rejects instead of stopping.
	ContinueOnError bool
	// ReplaceTables drops an existing table, with its data, before the script
	// creates one with the same name. Tables the script does not create are kept.
	ReplaceTables bool
}

// ImportProgress is reported after each statement.
type ImportProgress struct {
	Statements int64
	Failed     int64
	Statement  string
}

// ImportError is one statement the server rejected.
type ImportError struct {
	Index     int64  `json:"index"`
	Statement string `json:"statement"`
	Message   string `json:"message"`
}

// ImportResult summarizes a script import.
type ImportResult struct {
	// Statements counts statements that ran successfully.
	Statements int64 `json:"statements"`
	// Failed counts statements the server rejected.
	Failed int64 `json:"failed"`
	// Errors holds the first MaxImportErrors failures.
	Errors []ImportError `json:"errors"`
	// Stopped is true when a failed statement ended the import early.
	Stopped bool `json:"stopped"`
}

// MaxImportErrors caps ImportResult.Errors.
const MaxImportErrors = 100

const importStatementPreview = 500

type abortImportError struct{ err error }

func (e abortImportError) Error() string { return e.err.Error() }
func (e abortImportError) Unwrap() error { return e.err }

// AbortImport marks an exec error that ends the import even when
// ContinueOnError is set, such as a lost connection.
func AbortImport(err error) error {
	if err == nil {
		return nil
	}
	return abortImportError{err: err}
}

// RunImport reads statements from scan and passes each to exec. A statement
// error stops the import (Stopped) unless opts.ContinueOnError is set; scan
// errors, AbortImport errors and cancellation are returned as errors along
// with the partial result.
func RunImport(
	ctx context.Context,
	scan StatementScanner,
	exec func(ctx context.Context, statement string) error,
	continueOnError bool,
	progress func(ImportProgress),
) (*ImportResult, error) {
	res := &ImportResult{Errors: []ImportError{}}
	var index int64
	for {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		stmt, err := scan.Next()
		if errors.Is(err, io.EOF) {
			return res, nil
		}
		if err != nil {
			return res, err
		}
		index++
		execErr := exec(ctx, stmt)
		if execErr != nil {
			if cerr := ctx.Err(); cerr != nil {
				return res, cerr
			}
			var abort abortImportError
			if errors.As(execErr, &abort) {
				return res, fmt.Errorf("statement %d: %w", index, abort.err)
			}
			res.Failed++
			if len(res.Errors) < MaxImportErrors {
				res.Errors = append(res.Errors, ImportError{
					Index:     index,
					Statement: PreviewStatement(stmt),
					Message:   execErr.Error(),
				})
			}
		} else {
			res.Statements++
		}
		if progress != nil {
			progress(ImportProgress{Statements: res.Statements, Failed: res.Failed, Statement: stmt})
		}
		if execErr != nil && !continueOnError {
			res.Stopped = true
			return res, nil
		}
	}
}

// PreviewStatement shortens a statement for progress display and error lists.
func PreviewStatement(stmt string) string {
	stmt = strings.TrimSpace(stmt)
	if len(stmt) <= importStatementPreview {
		return stmt
	}
	cut := importStatementPreview
	for cut > 0 && !utf8Start(stmt[cut]) {
		cut--
	}
	return stmt[:cut] + "…"
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }
