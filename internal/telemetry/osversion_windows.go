package telemetry

import (
	"fmt"

	"golang.org/x/sys/windows"
)

// osVersion returns major.minor.build, for example "10.0.26100".
// Windows 11 reports 10.0 too; its build number is 22000 or higher.
func osVersion() string {
	v := windows.RtlGetVersion()
	if v == nil {
		return ""
	}
	return fmt.Sprintf("%d.%d.%d", v.MajorVersion, v.MinorVersion, v.BuildNumber)
}
