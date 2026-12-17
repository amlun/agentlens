package i18n

import (
	"os"
	"strings"
	"sync/atomic"
)

// Lang is a catalog language tag, for example "zh" or "en".
type Lang string

const (
	Chinese Lang = "zh"
	English Lang = "en"
)

var current atomic.Value // Lang

// Current returns the active UI language.
func Current() Lang {
	if v, ok := current.Load().(Lang); ok && v != "" {
		return v
	}
	return fallbackLanguage
}

// Set selects the UI language. A tag without a catalog falls back to English.
// Production code uses Init or UsePreferred; tests use Set to pin a language.
func Set(lang Lang) {
	load()
	if tag, ok := matchCatalog(reg, string(lang)); ok {
		current.Store(Lang(tag))
		return
	}
	current.Store(Lang(fallbackLanguage))
}

// Resolve returns the catalog language for a list of preferred languages,
// most preferred first. The first preference that has a catalog wins. If
// none has a catalog, or the list is empty, the result is English.
func Resolve(prefs []string) Lang {
	r := load()
	for _, p := range prefs {
		if tag, ok := matchCatalog(r, p); ok {
			return Lang(tag)
		}
	}
	if _, ok := r.catalogs[fallbackLanguage]; ok {
		return fallbackLanguage
	}
	return sourceLanguage
}

// UsePreferred selects the language from the user's preferred languages.
func UsePreferred(prefs []string) {
	current.Store(Resolve(prefs))
}

// Init chooses the UI language from the user's preferred languages in the
// environment. The app replaces this with the system languages MyGo reports.
func Init() {
	UsePreferred(envPrefs())
}

func envPrefs() []string {
	var prefs []string
	if v := strings.TrimSpace(os.Getenv("LANGUAGE")); v != "" {
		for _, part := range strings.Split(v, ":") {
			if part = strings.TrimSpace(part); part != "" {
				prefs = append(prefs, part)
			}
		}
	}
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			prefs = append(prefs, v)
		}
	}
	return prefs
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
