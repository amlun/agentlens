package i18n

import (
	_ "embed"
	"encoding/json"
	"strings"
	"sync"
)

//go:embed en.json
var enJSON []byte

var (
	loadOnce sync.Once
	enExact  map[string]string
)

func loadCatalog() {
	loadOnce.Do(func() {
		enExact = map[string]string{}
		if err := json.Unmarshal(enJSON, &enExact); err != nil {
			enExact = map[string]string{}
		}
	})
}

// SyncFromLocale updates the UI language from a BCP 47 tag such as mygo's
// App.Locale / Context.Locale. English tags select English; everything else
// keeps Chinese so the existing Chinese experience stays the default.
func SyncFromLocale(tag string) {
	loadCatalog()
	tag = strings.TrimSpace(strings.ToLower(strings.ReplaceAll(tag, "_", "-")))
	if tag == "" {
		return
	}
	if strings.HasPrefix(tag, "en") {
		Set(English)
		return
	}
	Set(Chinese)
}
