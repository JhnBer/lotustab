package telemetry

import (
	"strconv"
	"strings"
)

// parseOSRelease turns an os-release file into "<ID> <VERSION_ID>".
func parseOSRelease(text string) string {
	var id, version string
	for _, line := range strings.Split(text, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		if unq, err := strconv.Unquote(value); err == nil {
			value = unq
		} else {
			value = strings.Trim(value, `'"`)
		}
		switch key {
		case "ID":
			id = value
		case "VERSION_ID":
			version = value
		}
	}
	return strings.TrimSpace(id + " " + version)
}
