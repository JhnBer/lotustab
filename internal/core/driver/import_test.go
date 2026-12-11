package driver

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

type sliceScanner struct{ stmts []string }

func (s *sliceScanner) Next() (string, error) {
	if len(s.stmts) == 0 {
		return "", io.EOF
	}
	next := s.stmts[0]
	s.stmts = s.stmts[1:]
	return next, nil
}

func failOn(bad string, err error) func(context.Context, string) error {
	return func(_ context.Context, stmt string) error {
		if strings.Contains(stmt, bad) {
			return err
		}
		return nil
	}
}

func TestRunImportStopsOnFirstError(t *testing.T) {
	scan := &sliceScanner{stmts: []string{"a", "bad", "c"}}
	res, err := RunImport(context.Background(), scan, failOn("bad", errors.New("boom")), false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Statements != 1 || res.Failed != 1 || !res.Stopped {
		t.Fatalf("result = %+v", res)
	}
	if len(res.Errors) != 1 || res.Errors[0].Index != 2 || res.Errors[0].Message != "boom" {
		t.Fatalf("errors = %+v", res.Errors)
	}
}

func TestRunImportContinuesOnError(t *testing.T) {
	scan := &sliceScanner{stmts: []string{"bad1", "b", "bad2", "d"}}
	var last ImportProgress
	res, err := RunImport(context.Background(), scan, failOn("bad", errors.New("boom")), true, func(p ImportProgress) { last = p })
	if err != nil {
		t.Fatal(err)
	}
	if res.Statements != 2 || res.Failed != 2 || res.Stopped {
		t.Fatalf("result = %+v", res)
	}
	if last.Statements != 2 || last.Failed != 2 || last.Statement != "d" {
		t.Fatalf("progress = %+v", last)
	}
}

func TestRunImportAbortIgnoresContinue(t *testing.T) {
	lost := errors.New("connection lost")
	scan := &sliceScanner{stmts: []string{"a", "bad", "c"}}
	res, err := RunImport(context.Background(), scan, failOn("bad", AbortImport(lost)), true, nil)
	if !errors.Is(err, lost) {
		t.Fatalf("err = %v", err)
	}
	if res.Statements != 1 {
		t.Fatalf("result = %+v", res)
	}
}

func TestRunImportCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := RunImport(ctx, &sliceScanner{stmts: []string{"a"}}, failOn("x", nil), false, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestPreviewStatementKeepsUTF8(t *testing.T) {
	got := PreviewStatement(strings.Repeat("я", 400))
	if !strings.HasSuffix(got, "…") || !strings.HasPrefix(got, "я") {
		t.Fatalf("preview = %q", got)
	}
	for _, r := range strings.TrimSuffix(got, "…") {
		if r != 'я' {
			t.Fatalf("broken rune in %q", got)
		}
	}
}
