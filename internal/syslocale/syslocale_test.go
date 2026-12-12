package syslocale

import (
	"reflect"
	"testing"
)

func TestNormalize(t *testing.T) {
	cases := map[string]string{
		"es_ES.UTF-8":       "es-ES",
		"es_ES.UTF-8@euro":  "es-ES",
		"de_DE@euro":        "de-DE",
		"ja_JP.eucJP":       "ja-JP",
		"zh_CN.GB18030":     "zh-CN",
		"zh-Hans-CN":        "zh-Hans-CN",
		"zh-hant-tw":        "zh-Hant-TW",
		"zh_Hant_HK":        "zh-Hant-HK",
		"es-419":            "es-419",
		"EN-us":             "en-US",
		"en":                "en",
		"fil-PH":            "fil-PH",
		"sr-Latn-RS":        "sr-Latn-RS",
		"  pt_BR  ":         "pt-BR",
		"C":                 "",
		"C.UTF-8":           "",
		"POSIX":             "",
		"":                  "",
		"e":                 "",
		"english":           "",
		"es--ES":            "",
		"es-ES/x":           "",
		"1a":                "",
	}
	for in, want := range cases {
		if got := normalize(in); got != want {
			t.Errorf("normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalizeAllKeepsOrderAndDropsDuplicates(t *testing.T) {
	got := normalizeAll([]string{"es_ES.UTF-8", "C", "es-ES", "ja", "zh_CN"})
	want := []string{"es-ES", "ja", "zh-CN"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestFromEnv(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		want []string
	}{
		{"lang only", map[string]string{"LANG": "es_ES.UTF-8"}, []string{"es_ES.UTF-8"}},
		{"language list first", map[string]string{"LANGUAGE": "uk:es", "LANG": "en_US.UTF-8"}, []string{"uk", "es", "en_US.UTF-8"}},
		{"lc_all wins over lang", map[string]string{"LC_ALL": "ja_JP.UTF-8", "LANG": "en_US.UTF-8"}, []string{"ja_JP.UTF-8"}},
		{"lc_messages wins over lang", map[string]string{"LC_MESSAGES": "es_MX.UTF-8", "LANG": "en_US.UTF-8"}, []string{"es_MX.UTF-8"}},
		{"C ignores LANGUAGE", map[string]string{"LANGUAGE": "es", "LC_ALL": "C"}, nil},
		{"C.UTF-8 ignores LANGUAGE", map[string]string{"LANGUAGE": "es", "LANG": "C.UTF-8"}, nil},
		{"unset locale ignores LANGUAGE", map[string]string{"LANGUAGE": "es"}, nil},
		{"empty LANGUAGE entries", map[string]string{"LANGUAGE": ":es::", "LANG": "en_US.UTF-8"}, []string{"es", "en_US.UTF-8"}},
		{"nothing set", map[string]string{}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := fromEnv(func(name string) string { return tc.env[name] })
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

// Smoke test on the host OS: the call must not fail or return junk.
func TestPreferredReturnsNormalizedTags(t *testing.T) {
	for _, tag := range Preferred() {
		if normalize(tag) != tag {
			t.Errorf("tag %q is not normalized", tag)
		}
	}
	t.Logf("host languages: %v", Preferred())
}
