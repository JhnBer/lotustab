package app

import "lotustab/internal/syslocale"

// SystemService exposes facts about the user's operating system to the frontend.
type SystemService struct{}

// NewSystemService returns a SystemService.
func NewSystemService() *SystemService {
	return &SystemService{}
}

// PreferredLocales returns the OS UI languages as BCP 47 tags, most preferred first.
func (s *SystemService) PreferredLocales() []string {
	return syslocale.Preferred()
}
