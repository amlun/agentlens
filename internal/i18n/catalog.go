package i18n

import (
	"embed"
	"encoding/json"
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// Language catalogs live in locales/<tag>.json. Each catalog maps stable
// message keys to the text shown in that language. The file name is the
// language tag, so adding a language means adding one file with the same keys.
//
//go:embed locales/*.json
var localeFS embed.FS

// sourceLanguage is the language of the canonical text that analysis,
// guardrails and notifications produce and store. That text is translated
// only when it is displayed, by matching it against the source catalog.
const sourceLanguage = "zh"

// fallbackLanguage is used when none of the user's languages has a catalog.
const fallbackLanguage = "en"

type catalogFile struct {
	Language string            `json:"language"`
	Messages map[string]string `json:"messages"`
	// Prefixes lists message keys whose text is glued in front of other
	// text (for example "推断 · "). They let Text translate composed strings.
	Prefixes []string `json:"prefixes"`
	// Separators lists keys of list separators used to join items.
	Separators []string `json:"separators"`
	// Suffixes lists keys of suffixes such as a closing bracket.
	Suffixes []string `json:"suffixes"`
}

type catalog struct {
	tag      string
	messages map[string]string
}

type joinerRule struct {
	source string // separator as written in source-language text, e.g. "、"
	key    string // key of the same separator in the catalogs
}

type prefixRule struct {
	source string
	key    string
}

type formatRule struct {
	key  string
	re   *regexp.Regexp
	lit  int // literal characters in the source template, for specificity
	conv []byte
}

type registry struct {
	catalogs map[string]*catalog
	tags     []string
	reverse  map[string]string // exact source-language text -> key
	formats  []formatRule
	prefixes []prefixRule
	joiners  []joinerRule
	suffixes []prefixRule // source suffix -> key, used for adapter placeholders
}

var (
	loadOnce sync.Once
	reg      *registry
)

func load() *registry {
	loadOnce.Do(func() { reg = buildRegistry() })
	return reg
}

func buildRegistry() *registry {
	r := &registry{catalogs: map[string]*catalog{}, reverse: map[string]string{}}
	entries, _ := fs.ReadDir(localeFS, "locales")
	var prefixKeys, separatorKeys, suffixKeys []string
	for _, e := range entries {
		if e.IsDir() || path.Ext(e.Name()) != ".json" {
			continue
		}
		data, err := fs.ReadFile(localeFS, "locales/"+e.Name())
		if err != nil {
			continue
		}
		var file catalogFile
		if err := json.Unmarshal(data, &file); err != nil {
			panic("i18n: invalid catalog " + e.Name() + ": " + err.Error())
		}
		tag := normalizeTag(strings.TrimSuffix(e.Name(), ".json"))
		if file.Language != "" {
			tag = normalizeTag(file.Language)
		}
		r.catalogs[tag] = &catalog{tag: tag, messages: file.Messages}
		r.tags = append(r.tags, tag)
		if tag == sourceLanguage {
			prefixKeys = file.Prefixes
			separatorKeys = file.Separators
			suffixKeys = file.Suffixes
		}
	}
	sort.Strings(r.tags)
	src := r.catalogs[sourceLanguage]
	if src == nil {
		return r
	}
	keys := make([]string, 0, len(src.messages))
	for k := range src.messages {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		text := src.messages[k]
		if text == "" {
			continue
		}
		if hasVerb(text) {
			if rule, ok := compileFormat(k, text); ok {
				r.formats = append(r.formats, rule)
			}
			continue
		}
		if _, exists := r.reverse[text]; !exists {
			r.reverse[text] = k
		}
	}
	sort.SliceStable(r.formats, func(i, j int) bool { return r.formats[i].lit > r.formats[j].lit })
	for _, k := range prefixKeys {
		if text := src.messages[k]; text != "" {
			r.prefixes = append(r.prefixes, prefixRule{source: text, key: k})
		}
	}
	sort.SliceStable(r.prefixes, func(i, j int) bool { return len(r.prefixes[i].source) > len(r.prefixes[j].source) })
	for _, k := range separatorKeys {
		if text := src.messages[k]; text != "" {
			r.joiners = append(r.joiners, joinerRule{source: text, key: k})
		}
	}
	for _, k := range suffixKeys {
		if text := src.messages[k]; text != "" {
			r.suffixes = append(r.suffixes, prefixRule{source: text, key: k})
		}
	}
	return r
}

var verbRE = regexp.MustCompile(`%(?:\[(\d+)\])?[-+ #0]*\d*(?:\.\d+)?(?:\[\d+\])?[a-zA-Z%]`)

func hasVerb(s string) bool {
	for _, m := range verbRE.FindAllString(s, -1) {
		if !strings.HasSuffix(m, "%") || strings.Count(m, "%") > 2 {
			return true
		}
	}
	return false
}

func compileFormat(key, tmpl string) (formatRule, bool) {
	var b strings.Builder
	b.WriteString("^")
	lit := 0
	var conv []byte
	last := 0
	for _, loc := range verbRE.FindAllStringIndex(tmpl, -1) {
		literal := tmpl[last:loc[0]]
		b.WriteString(regexp.QuoteMeta(literal))
		lit += len([]rune(literal))
		verb := tmpl[loc[0]:loc[1]]
		c := verb[len(verb)-1]
		if c == '%' && strings.Count(verb, "%") == 2 {
			b.WriteString("%")
		} else {
			b.WriteString("(.+?)")
			conv = append(conv, c)
		}
		last = loc[1]
	}
	tail := tmpl[last:]
	b.WriteString(regexp.QuoteMeta(tail))
	lit += len([]rune(tail))
	b.WriteString("$")
	if lit == 0 {
		return formatRule{}, false
	}
	re, err := regexp.Compile("(?s)" + b.String())
	if err != nil {
		return formatRule{}, false
	}
	return formatRule{key: key, re: re, lit: lit, conv: conv}, true
}

// Available returns the language tags that have a catalog, sorted.
func Available() []string {
	return append([]string(nil), load().tags...)
}

// Supported reports whether tag, or a language it falls back to, has a catalog.
func Supported(tag string) bool {
	_, ok := matchCatalog(load(), tag)
	return ok
}

// matchCatalog finds the catalog for a BCP 47 tag: exact match first, then
// the same language with another script or region (zh-Hans-CN -> zh,
// en-GB -> en, pt-BR -> pt).
func matchCatalog(r *registry, tag string) (string, bool) {
	t := normalizeTag(tag)
	if t == "" || t == "c" || t == "posix" {
		return "", false
	}
	if _, ok := r.catalogs[t]; ok {
		return t, true
	}
	parts := strings.Split(t, "_")
	for n := len(parts) - 1; n >= 1; n-- {
		cand := strings.Join(parts[:n], "_")
		if _, ok := r.catalogs[cand]; ok {
			return cand, true
		}
	}
	// Same base language with a different script: zh-Hant -> zh.
	for _, cand := range r.tags {
		if strings.Split(cand, "_")[0] == parts[0] {
			return cand, true
		}
	}
	return "", false
}
