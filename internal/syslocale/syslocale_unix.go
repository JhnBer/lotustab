//go:build !darwin && !windows

package syslocale

import "os"

func preferred() []string {
	return fromEnv(os.Getenv)
}
