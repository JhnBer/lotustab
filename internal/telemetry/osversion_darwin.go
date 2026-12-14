package telemetry

import "golang.org/x/sys/unix"

// osVersion returns the macOS product version, for example "15.2".
func osVersion() string {
	v, err := unix.Sysctl("kern.osproductversion")
	if err != nil {
		return ""
	}
	return v
}
