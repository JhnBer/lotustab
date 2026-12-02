package app

import (
	"context"
	"errors"

	"lotustab/internal/core/driver"
)

// retryPolicy says when withTrackedConn may reconnect and run fn again.
type retryPolicy int

const (
	// retryReads is for idempotent operations (metadata, browse, counts):
	// reconnect and retry on any lost connection.
	retryReads retryPolicy = iota + 1
	// retryUnsent is for operations that may change data or run user SQL:
	// reconnect and retry only if the request never reached the server.
	retryUnsent
)

// maybeExecutedError reports a lost connection after the statement may have
// reached the server. It is not retried.
type maybeExecutedError struct{ err error }

func (e *maybeExecutedError) Error() string {
	return "connection lost; the statement may have been executed on the server: " + e.err.Error()
}

func (e *maybeExecutedError) Unwrap() error { return e.err }

// noRetryError forbids withTrackedConn from retrying, whatever the
// classification says. Used when part of the work already ran (scripts).
type noRetryError struct{ err error }

func (e *noRetryError) Error() string { return e.err.Error() }
func (e *noRetryError) Unwrap() error { return e.err }

// classifyErr maps err onto driver.ConnFailure using the profile's driver.
// Unknown profiles or drivers fall back to driver.ClassifyGeneric.
func (s *ConnectionsService) classifyErr(profileID string, err error) driver.ConnFailure {
	var d driver.Driver
	if p, perr := s.store.Get(profileID); perr == nil {
		d, _ = s.registry.Get(p.DriverID)
	}
	return driver.Classify(d, err)
}

// withTrackedConn runs fn on the profile's live connection. If fn fails
// because the connection was lost, it reconnects and runs fn once more when
// policy allows it. A lost connection that is not retried is reported as
// maybeExecutedError.
func withTrackedConn[T any](connections *ConnectionsService, ctx context.Context, profileID string, policy retryPolicy, fn func(context.Context, driver.Conn) (T, error)) (T, error) {
	var zero T
	ctx, done := connections.Track(ctx, profileID)
	defer done()
	conn, err := connections.ensureOpen(ctx, profileID)
	if err != nil {
		return zero, err
	}
	out, err := fn(ctx, conn)
	if err == nil || ctx.Err() != nil {
		return out, err
	}
	var nr *noRetryError
	if errors.As(err, &nr) {
		return out, nr.err
	}
	switch connections.classifyErr(profileID, err) {
	case driver.ConnOK:
		return out, err
	case driver.ConnMaybeSent:
		if policy != retryReads {
			return out, &maybeExecutedError{err: err}
		}
	}
	conn, err = connections.reconnect(ctx, profileID)
	if err != nil {
		return zero, err
	}
	return fn(ctx, conn)
}
