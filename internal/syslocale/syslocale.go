// Package syslocale reads the user's preferred UI languages from the operating system.
package syslocale

import "strings"

// Preferred returns the user's UI languages as BCP 47 tags, most preferred first.
// Script and region subtags are kept (zh-Hans-CN, es-419). The list is empty when
// the system reports nothing usable.
func Preferred() []string {
	return normalizeAll(preferred())
}

func normalizeAll(raw []string) []string {
	out := make([]string, 0, len(raw))
	seen := make(map[string]bool, len(raw))
	for _, item := range raw {
		tag := normalize(item)
		if tag == "" || seen[tag] {
			continue
		}
		seen[tag] = true
		out = append(out, tag)
	}
	return out
}

// normalize turns a POSIX locale (es_ES.UTF-8@euro) or a BCP 47 tag into a
// canonical-case BCP 47 tag. It returns "" for C, POSIX and malformed input.
func normalize(raw string) string {
	s := strings.TrimSpace(raw)
	if i := strings.IndexAny(s, ".@"); i >= 0 {
		s = s[:i]
	}
	if s == "" || s == "C" || s == "POSIX" {
		return ""
	}
	parts := strings.Split(strings.ReplaceAll(s, "_", "-"), "-")
	lang := strings.ToLower(parts[0])
	if len(lang) < 2 || len(lang) > 3 || !letters(lang) {
		return ""
	}
	out := []string{lang}
	for _, part := range parts[1:] {
		switch {
		case part == "" || !alnum(part):
			return ""
		case len(part) == 4 && letters(part):
			out = append(out, strings.ToUpper(part[:1])+strings.ToLower(part[1:]))
		case len(part) == 2 && letters(part):
			out = append(out, strings.ToUpper(part))
		default:
			out = append(out, strings.ToLower(part))
		}
	}
	return strings.Join(out, "-")
}

func letters(s string) bool {
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') {
			return false
		}
	}
	return true
}

func alnum(s string) bool {
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') {
			return false
		}
	}
	return true
}

// fromEnv follows GNU gettext: the locale for messages is the first non-empty
// of LC_ALL, LC_MESSAGES, LANG. LANGUAGE is a colon-separated priority list
// that gettext honors only when that locale is not C/POSIX.
func fromEnv(getenv func(string) string) []string {
	locale := ""
	for _, name := range [...]string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := strings.TrimSpace(getenv(name)); v != "" {
			locale = v
			break
		}
	}
	if normalize(locale) == "" {
		return nil
	}
	var out []string
	for _, item := range strings.Split(getenv("LANGUAGE"), ":") {
		if strings.TrimSpace(item) != "" {
			out = append(out, item)
		}
	}
	return append(out, locale)
}
