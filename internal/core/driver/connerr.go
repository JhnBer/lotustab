package driver

import (
	"errors"
	"io"
	"net"
	"syscall"
)

// ConnFailure says whether an error means the connection was lost and, if so,
// whether the request could have reached the server.
type ConnFailure int

const (
	// ConnOK means the error is not a lost connection (SQL error, constraint
	// violation, cancellation, ...). The connection is still usable.
	ConnOK ConnFailure = iota
	// ConnNotSent means the connection is unusable and the request never
	// reached the server. Reconnecting and retrying is always safe.
	ConnNotSent
	// ConnMaybeSent means the connection was lost after the request may have
	// been sent. The server may have executed it; only idempotent operations
	// may be retried.
	ConnMaybeSent
)

func (f ConnFailure) String() string {
	switch f {
	case ConnOK:
		return "ok"
	case ConnNotSent:
		return "not-sent"
	case ConnMaybeSent:
		return "maybe-sent"
	default:
		return "unknown"
	}
}

// ErrorClassifier is an optional Driver capability: it maps errors returned
// by the driver's Conn onto ConnFailure. Every registered driver is expected
// to implement it (enforced by a test in internal/drivers); callers fall back
// to ClassifyGeneric when a driver does not.
type ErrorClassifier interface {
	ClassifyError(err error) ConnFailure
}

// Classify uses d's ErrorClassifier when present, otherwise ClassifyGeneric.
func Classify(d Driver, err error) ConnFailure {
	if err == nil {
		return ConnOK
	}
	if c, ok := d.(ErrorClassifier); ok {
		return c.ClassifyError(err)
	}
	return ClassifyGeneric(err)
}

// ClassifyGeneric is the conservative engine-agnostic classification: errors
// marked with NotSent are ConnNotSent, network errors are ConnMaybeSent,
// everything else is ConnOK. Drivers call it after their own checks.
func ClassifyGeneric(err error) ConnFailure {
	switch {
	case err == nil:
		return ConnOK
	case IsNotSent(err):
		return ConnNotSent
	case IsNetworkError(err):
		return ConnMaybeSent
	default:
		return ConnOK
	}
}

type notSentError struct{ err error }

func (e *notSentError) Error() string { return e.err.Error() }
func (e *notSentError) Unwrap() error { return e.err }

// NotSent marks err as having happened before anything was sent to the server,
// e.g. while acquiring a connection from the pool or dialing. nil stays nil.
func NotSent(err error) error {
	if err == nil {
		return nil
	}
	return &notSentError{err: err}
}

// IsNotSent reports whether err (or anything it wraps) was marked with NotSent.
func IsNotSent(err error) bool {
	var ns *notSentError
	return errors.As(err, &ns)
}

// IsNetworkError reports whether err comes from the transport (socket closed,
// reset, EOF). It inspects error values only, never message text.
func IsNetworkError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, io.EOF) ||
		errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, net.ErrClosed) ||
		errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, syscall.ECONNABORTED) ||
		errors.Is(err, syscall.EPIPE) {
		return true
	}
	var opErr *net.OpError
	return errors.As(err, &opErr)
}
