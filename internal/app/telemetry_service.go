package app

import (
	"context"
	"log"

	"lotustab/internal/storage"
	"lotustab/internal/telemetry"
)

// TelemetryService sends the anonymous daily usage report.
// The frontend calls Report only while the user leaves the setting on.
type TelemetryService struct {
	version  string
	store    *storage.Store
	reporter *telemetry.Reporter
}

// NewTelemetryService returns a service that does nothing when reporter is nil
// (development builds).
func NewTelemetryService(version string, store *storage.Store, reporter *telemetry.Reporter) *TelemetryService {
	return &TelemetryService{version: version, store: store, reporter: reporter}
}

// Report sends today's report if it has not gone out yet. Failures are logged
// and retried on a later call; they are never shown to the user.
func (s *TelemetryService) Report(locale string) {
	if s.reporter == nil {
		return
	}
	drivers := map[string]int{}
	if profiles, err := s.store.List(); err == nil {
		for _, p := range profiles {
			drivers[p.DriverID]++
		}
	}
	report := telemetry.NewReport(s.version, locale, drivers)
	if _, err := s.reporter.Send(context.Background(), report); err != nil {
		log.Printf("telemetry: %v", err)
	}
}
