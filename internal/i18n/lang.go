package i18n

import (
	"os"
	"strings"
	"sync/atomic"
)

// Lang is the UI language for user-visible text.
type Lang string

const (
	Chinese Lang = "zh"
	English Lang = "en"
)

var current atomic.Value // Lang

func init() {
	current.Store(Chinese)
}

// Current returns the active UI language.
func Current() Lang {
	if v, ok := current.Load().(Lang); ok {
		return v
	}
	return Chinese
}

// Set forces the UI language. Tests use this; production calls Init.
func Set(lang Lang) {
	if lang != English {
		lang = Chinese
	}
	current.Store(lang)
}

// Init chooses the UI language from the process environment.
// English is used only when the preferred language is English; otherwise Chinese
// stays the default so the existing Chinese experience is unchanged.
func Init() {
	Set(detect(envPrefs()))
}

func envPrefs() []string {
	var prefs []string
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			prefs = append(prefs, v)
		}
	}
	if v := strings.TrimSpace(os.Getenv("LANGUAGE")); v != "" {
		for _, part := range strings.Split(v, ":") {
			if part = strings.TrimSpace(part); part != "" {
				prefs = append(prefs, part)
			}
		}
	}
	return prefs
}

func detect(prefs []string) Lang {
	for _, raw := range prefs {
		tag := normalizeTag(raw)
		if tag == "" || tag == "c" || tag == "posix" {
			continue
		}
		if strings.HasPrefix(tag, "en") {
			return English
		}
		if strings.HasPrefix(tag, "zh") {
			return Chinese
		}
	}
	return Chinese
}

func normalizeTag(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	if i := strings.IndexAny(v, ".@"); i >= 0 {
		v = v[:i]
	}
	v = strings.ReplaceAll(v, "-", "_")
	return strings.ToLower(v)
}
