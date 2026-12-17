package i18n

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// T returns the text for a stable message key in the current language.
// Lookup order: current language, English, the source language, then the key.
func T(key string) string {
	r := load()
	return lookup(r, string(Current()), key)
}

// Tf is fmt.Sprintf of the translated format for a message key.
func Tf(key string, args ...any) string {
	return fmt.Sprintf(T(key), args...)
}

func lookup(r *registry, lang, key string) string {
	for _, l := range []string{lang, fallbackLanguage, sourceLanguage} {
		if c := r.catalogs[l]; c != nil {
			if s, ok := c.messages[key]; ok && s != "" {
				return s
			}
		}
	}
	return key
}

// Text translates canonical source-language text at display time. Text that
// is not produced from a known message, such as a name the user typed or a
// log excerpt, is returned unchanged.
func Text(s string) string {
	if s == "" {
		return s
	}
	r := load()
	lang := string(Current())
	if lang == sourceLanguage {
		return s
	}
	if out, ok := translate(r, lang, s, 0); ok {
		return out
	}
	return s
}

const maxDepth = 6

func translate(r *registry, lang, s string, depth int) (string, bool) {
	if key, ok := r.reverse[s]; ok {
		return lookup(r, lang, key), true
	}
	if out, ok := matchFormat(r, lang, s, depth); ok {
		return out, true
	}
	if depth >= maxDepth {
		return "", false
	}
	// Notifications retain the agent name and Chinese body in storage.
	for _, agent := range []string{"Codex", "Claude Code", "Cursor"} {
		prefix := agent + " · "
		if strings.HasPrefix(s, prefix) {
			if body, ok := translate(r, lang, strings.TrimPrefix(s, prefix), depth+1); ok {
				return prefix + body, true
			}
		}
	}
	for _, p := range r.prefixes {
		if len(s) > len(p.source) && strings.HasPrefix(s, p.source) {
			rest := s[len(p.source):]
			if out, ok := translate(r, lang, rest, depth+1); ok {
				return lookup(r, lang, p.key) + out, true
			}
			if out, ok := translateMoreSuffix(r, lang, rest, depth+1); ok {
				return lookup(r, lang, p.key) + out, true
			}
			if out, ok := translateList(r, lang, rest, depth+1); ok {
				return lookup(r, lang, p.key) + out, true
			}
			// The remainder is user or log content: keep it as written.
			return lookup(r, lang, p.key) + rest, true
		}
	}
	for _, j := range r.joiners {
		if strings.Contains(s, j.source) {
			parts := strings.Split(s, j.source)
			out := make([]string, len(parts))
			matched := false
			for i, part := range parts {
				if tr, ok := translate(r, lang, part, depth+1); ok {
					out[i] = tr
					matched = true
				} else {
					out[i] = part
				}
			}
			if matched {
				return strings.Join(out, lookup(r, lang, j.key)), true
			}
		}
	}
	// Sentences joined end to end, e.g. two catalog sentences.
	if i := strings.Index(s, "。"); i >= 0 && i+len("。") < len(s) {
		head, tail := s[:i+len("。")], s[i+len("。"):]
		h, ok := translate(r, lang, head, depth+1)
		if !ok {
			if hh, ok2 := translate(r, lang, strings.TrimSuffix(head, "。"), depth+1); ok2 {
				h, ok = hh+"。", true
			}
		}
		if ok {
			if t, ok := translate(r, lang, tail, depth+1); ok {
				return h + " " + t, true
			}
			if t, ok := translate(r, lang, "。"+tail, depth+1); ok {
				return h[:len(h)-len("。")] + t, true
			}
		}
	}
	// Adapter placeholders such as "[附件: name]".
	for _, suf := range r.suffixes {
		if strings.HasSuffix(s, suf.source) {
			body := s[:len(s)-len(suf.source)]
			for _, p := range r.prefixes {
				if strings.HasPrefix(body, p.source) && strings.HasPrefix(p.source, "[") {
					inner := body[len(p.source):]
					if tr, ok := translate(r, lang, inner, depth+1); ok {
						inner = tr
					}
					return lookup(r, lang, p.key) + inner + lookup(r, lang, suf.key), true
				}
			}
		}
	}
	return "", false
}

func matchFormat(r *registry, lang, s string, depth int) (string, bool) {
	for _, f := range r.formats {
		m := f.re.FindStringSubmatch(s)
		if m == nil {
			continue
		}
		args := make([]any, 0, len(m)-1)
		valid := true
		for i, cap := range m[1:] {
			v := cap
			if depth < maxDepth {
				if tr, ok := translate(r, lang, v, depth+1); ok {
					v = tr
				} else if tr, ok := translateList(r, lang, v, depth+1); ok {
					v = tr
				}
			}
			switch f.conv[i] {
			case 'q':
				if u, err := strconv.Unquote(v); err == nil {
					v = u
					if tr, ok := translate(r, lang, v, depth+1); ok {
						v = tr
					}
				}
			case 'd', 'b', 'o', 'x', 'X':
				n, err := strconv.Atoi(v)
				if err != nil {
					valid = false
				}
				args = append(args, n)
				continue
			case 'f', 'F', 'g', 'G', 'e', 'E':
				x, err := strconv.ParseFloat(v, 64)
				if err != nil {
					valid = false
				}
				args = append(args, x)
				continue
			}
			args = append(args, v)
		}
		if !valid {
			continue
		}
		tmpl := lookup(r, lang, f.key)
		out, err := sprintfSafe(tmpl, args)
		if err != nil {
			continue
		}
		return out, true
	}
	return "", false
}

// translateList translates list items inside a captured argument.
func translateList(r *registry, lang, v string, depth int) (string, bool) {
	for _, j := range r.joiners {
		if strings.Contains(v, j.source) {
			parts := strings.Split(v, j.source)
			out := make([]string, len(parts))
			matched := j.source == "、"
			for i, part := range parts {
				if tr, ok := translate(r, lang, part, depth); ok {
					out[i] = tr
					matched = true
				} else {
					out[i] = part
				}
			}
			if matched {
				return strings.Join(out, lookup(r, lang, j.key)), true
			}
		}
	}
	return "", false
}

func sprintfSafe(tmpl string, args []any) (out string, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("format: %v", p)
		}
	}()
	return fmt.Sprintf(tmpl, args...), nil
}

// translateMoreSuffix translates "a、b 等 3 项": a list followed by the
// source-language "and N more" suffix.
func translateMoreSuffix(r *registry, lang, s string, depth int) (string, bool) {
	src, ok := r.catalogs[sourceLanguage]
	if !ok {
		return "", false
	}
	tmpl, ok := src.messages["and_d_more"]
	if !ok {
		return "", false
	}
	var rule *formatRule
	for i := range r.formats {
		if r.formats[i].key == "and_d_more" {
			rule = &r.formats[i]
		}
	}
	if rule == nil || tmpl == "" {
		return "", false
	}
	idx := strings.LastIndex(s, " 等 ")
	if idx < 0 || !strings.HasSuffix(s, " 项") {
		return "", false
	}
	suffix := s[idx:]
	m := rule.re.FindStringSubmatch(suffix)
	if m == nil {
		return "", false
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return "", false
	}
	list := s[:idx]
	parts := strings.Split(list, "、")
	sep := "、"
	for _, j := range r.joiners {
		if j.source == "、" {
			sep = lookup(r, lang, j.key)
		}
	}
	for i, part := range parts {
		if tr, ok := translate(r, lang, part, depth+1); ok {
			parts[i] = tr
		}
	}
	return strings.Join(parts, sep) + fmt.Sprintf(lookup(r, lang, "and_d_more"), n), true
}

var placeholderRE = regexp.MustCompile(`\[[^\[\]\r\n]*\]`)

// MessageText translates only known adapter placeholders embedded in messages.
// Surrounding user/log prose, whitespace, and unknown bracketed text stay intact.
func MessageText(s string) string {
	return placeholderRE.ReplaceAllStringFunc(s, func(part string) string {
		return Text(part)
	})
}
