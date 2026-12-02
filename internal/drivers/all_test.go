package drivers

import (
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

func TestDriverIDsUnique(t *testing.T) {
	reg := driver.NewRegistry()
	for _, d := range All() {
		if err := reg.Register(d); err != nil {
			t.Fatal(err)
		}
	}
}
