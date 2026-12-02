package driver

import (
	"errors"
	"fmt"
	"io"
	"net"
	"syscall"
	"testing"
)

func TestClassifyGeneric(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want ConnFailure
	}{
		{"nil", nil, ConnOK},
		{"sql error", errors.New(`syntax error at or near "SELEC"`), ConnOK},
		{"eof in message text", errors.New(`column "geofence" does not exist`), ConnOK},
		{"connection words in text", errors.New("connection reset by peer"), ConnOK},
		{"eof", io.EOF, ConnMaybeSent},
		{"wrapped unexpected eof", fmt.Errorf("read: %w", io.ErrUnexpectedEOF), ConnMaybeSent},
		{"net closed", net.ErrClosed, ConnMaybeSent},
		{"reset", fmt.Errorf("read tcp: %w", syscall.ECONNRESET), ConnMaybeSent},
		{"broken pipe", syscall.EPIPE, ConnMaybeSent},
		{"op error", &net.OpError{Op: "read", Err: errors.New("x")}, ConnMaybeSent},
		{"not sent", NotSent(errors.New("dial failed")), ConnNotSent},
		{"not sent wins over network", NotSent(io.EOF), ConnNotSent},
		{"wrapped not sent", fmt.Errorf("acquire: %w", NotSent(io.EOF)), ConnNotSent},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ClassifyGeneric(tc.err); got != tc.want {
				t.Fatalf("ClassifyGeneric(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

func TestNotSentKeepsMessageAndChain(t *testing.T) {
	if NotSent(nil) != nil {
		t.Fatal("NotSent(nil) must be nil")
	}
	base := errors.New("dial tcp: refused")
	err := NotSent(base)
	if err.Error() != base.Error() {
		t.Fatalf("message = %q", err.Error())
	}
	if !errors.Is(err, base) {
		t.Fatal("NotSent must unwrap to the original error")
	}
}

type classifyingDriver struct {
	Driver
	got ConnFailure
}

func (d classifyingDriver) ClassifyError(error) ConnFailure { return d.got }

func TestClassifyPrefersDriver(t *testing.T) {
	d := classifyingDriver{got: ConnNotSent}
	if got := Classify(d, io.EOF); got != ConnNotSent {
		t.Fatalf("got %v, want driver classification", got)
	}
	if got := Classify(d, nil); got != ConnOK {
		t.Fatalf("nil error: got %v", got)
	}
	var plain Driver
	if got := Classify(plain, io.EOF); got != ConnMaybeSent {
		t.Fatalf("fallback: got %v", got)
	}
}
