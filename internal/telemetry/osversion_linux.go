package telemetry

import "os"

// osVersion returns the distribution and its version, for example "ubuntu 24.04".
func osVersion() string {
	raw, err := os.ReadFile("/etc/os-release")
	if err != nil {
		raw, err = os.ReadFile("/usr/lib/os-release")
		if err != nil {
			return ""
		}
	}
	return parseOSRelease(string(raw))
}
