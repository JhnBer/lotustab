package app

import (
	"encoding/json"
	"errors"

	"lotustab/internal/tunnel"
)

// MarshalError sends errors the frontend must act on as structured causes.
// nil falls back to the Wails default.
func MarshalError(err error) []byte {
	var hostKey *tunnel.HostKeyError
	if !errors.As(err, &hostKey) {
		return nil
	}
	out, jsonErr := json.Marshal(hostKey)
	if jsonErr != nil {
		return nil
	}
	return out
}
