//go:build windows

package syslocale

import "golang.org/x/sys/windows"

// preferred uses the display-language list (Settings → Time & language →
// Language), not GetUserDefaultLocaleName, which is the regional format.
func preferred() []string {
	langs, err := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	if err != nil {
		return nil
	}
	return langs
}
