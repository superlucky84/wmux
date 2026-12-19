// Package i18n provides lightweight ko/en localization controlled by WMUX_LANG (defaults to ko).
package i18n

import (
	"os"
	"strings"
)

// Lang is a supported UI/CLI locale.
type Lang string

const (
	Ko Lang = "ko"
	En Lang = "en"
)

// EnvVar overrides the output language ("en" or "ko").
const EnvVar = "WMUX_LANG"

// Current returns the active locale from WMUX_LANG (defaults to Ko to preserve existing behavior).
func Current() Lang {
	return Parse(os.Getenv(EnvVar))
}

// Parse normalizes a locale string (e.g., "en", "en_US.UTF-8", "ko-KR") into En or Ko (default Ko).
func Parse(raw string) Lang {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "en" || strings.HasPrefix(v, "en_") || strings.HasPrefix(v, "en-") {
		return En
	}
	return Ko
}

// IsEnglish reports whether the active locale is English.
func IsEnglish() bool { return Current() == En }

// T selects the English string when WMUX_LANG=en, otherwise the Korean string.
func T(ko, en string) string {
	if Current() == En {
		return en
	}
	return ko
}
