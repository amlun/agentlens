package analyze

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/amlun/agentlens/internal/model"
)

const (
	ruleSensitive = "sensitive_path.v1"
	ruleRepeat    = "repeated_operation.v1"
	ruleImpact    = "high_impact_command.v1"
	repeatWindow  = 10 * time.Minute
)

var sensitive = regexp.MustCompile(`(?i)(^|[/\\])(?:\.env(?:\.|$)|\.ssh(?:[/\\]|$)|\.aws(?:[/\\]|$)|\.kube(?:[/\\]|$)|id_rsa(?:\.|$))`)

// IsSensitivePath reports whether path names a credential-like file or
// directory. The same rule drives the sensitive_path signal and file impact.
func IsSensitivePath(path string) bool {
	return sensitive.MatchString(path) || sensitive.MatchString("/"+path)
}

func Session(s model.Session) model.Session {
	s.Signals = Signals(s.Events)
	s.SignalsReady = true
	return s
}

func Signals(events []model.Event) []model.Signal {
	var out []model.Signal
	seen := map[string]*model.Signal{}
	repeats := map[string][]repeatHit{}
	for _, event := range events {
		if event.Type != model.ToolEvent || event.Tool == nil {
			continue
		}
		touched := map[string]struct{}{}
		for _, path := range allPaths(event) {
			if _, ok := touched[path]; ok {
				continue
			}
			touched[path] = struct{}{}
			if !IsSensitivePath(path) {
				continue
			}
			id := "sensitive:" + path
			if seen[id] == nil {
				seen[id] = &model.Signal{
					ID: id, Kind: "sensitive_path", Level: model.LevelWarning, Rule: ruleSensitive,
					Message: fmt.Sprintf("工具参数涉及敏感路径 %q", path),
				}
			}
			seen[id].Count++
			seen[id].Evidence = append(seen[id].Evidence, event.ID)
			touchTime(seen[id], event.Time)
		}
		if fragment := highImpactFragment(event.Tool.Input); fragment != "" {
			id := "impact:" + event.ID
			out = append(out, model.Signal{
				ID: id, Kind: "high_impact_command", Level: model.LevelWarning, Rule: ruleImpact,
				Message:  fmt.Sprintf("命令参数包含递归删除片段 %q", fragment),
				Evidence: []string{event.ID}, Count: 1, StartedAt: event.Time, EndedAt: event.Time,
			})
		}
		if key := fingerprint(event); key != "" {
			repeats[key] = append(repeats[key], repeatHit{id: event.ID, at: event.Time})
		}
	}
	for key, hits := range repeats {
		for _, group := range cluster(hits) {
			if len(group) < 2 {
				continue
			}
			ids := make([]string, len(group))
			var start, end time.Time
			for i, hit := range group {
				ids[i] = hit.id
				start, end = span(start, end, hit.at)
			}
			out = append(out, model.Signal{
				ID: "repeat:" + key + ":" + ids[0], Kind: "repeated_operation", Level: model.LevelInfo, Rule: ruleRepeat,
				Message: fmt.Sprintf("相同工具操作出现 %d 次", len(ids)), Evidence: ids, Count: len(ids),
				StartedAt: start, EndedAt: end,
			})
		}
	}
	for _, signal := range seen {
		out = append(out, *signal)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

type repeatHit struct {
	id string
	at time.Time
}

func cluster(hits []repeatHit) [][]repeatHit {
	if len(hits) == 0 {
		return nil
	}
	for _, hit := range hits {
		if hit.at.IsZero() {
			return [][]repeatHit{hits}
		}
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].at.Before(hits[j].at) })
	var groups [][]repeatHit
	current := []repeatHit{hits[0]}
	for _, hit := range hits[1:] {
		if hit.at.Sub(current[0].at) <= repeatWindow {
			current = append(current, hit)
			continue
		}
		groups = append(groups, current)
		current = []repeatHit{hit}
	}
	groups = append(groups, current)
	return groups
}

func allPaths(event model.Event) []string {
	var out []string
	for _, touch := range event.Tool.Paths {
		if touch.Path != "" {
			out = append(out, touch.Path)
		}
	}
	return append(out, paths(event)...)
}

func paths(event model.Event) []string {
	input := event.Tool.Input
	var value any
	if json.Unmarshal([]byte(input), &value) == nil {
		switch typed := value.(type) {
		case string:
			if isShell(event.Tool.Name) {
				return commandTokens(typed)
			}
			return nil
		case []any:
			if isShell(event.Tool.Name) {
				parts := make([]string, 0, len(typed))
				for _, item := range typed {
					if text, ok := item.(string); ok {
						parts = append(parts, text)
					}
				}
				return commandTokens(strings.Join(parts, " "))
			}
		}
		var out []string
		collectStrings(value, "", &out)
		return out
	}
	if !isShell(event.Tool.Name) {
		return nil
	}
	return commandTokens(input)
}

func highImpactFragment(input string) string {
	tokens := commandTokens(input)
	for i := 0; i < len(tokens); i++ {
		if baseName(tokens[i]) != "rm" {
			continue
		}
		end := i + 1
		recursive := false
		force := false
		for end < len(tokens) && end < i+8 {
			token := tokens[end]
			if token == "--" || (!strings.HasPrefix(token, "-") && token != "rm") {
				break
			}
			recursive = recursive || isRecursiveFlag(token)
			force = force || isForceFlag(token)
			end++
			if recursive && force {
				return strings.Join(tokens[i:end], " ")
			}
		}
	}
	return ""
}

func baseName(token string) string {
	token = strings.Trim(token, `"'`)
	if slash := strings.LastIndexAny(token, `/\`); slash >= 0 {
		token = token[slash+1:]
	}
	return strings.ToLower(token)
}

func isRecursiveFlag(token string) bool {
	if token == "--recursive" {
		return true
	}
	if strings.HasPrefix(token, "--") || !strings.HasPrefix(token, "-") {
		return false
	}
	return strings.ContainsRune(token, 'r') || strings.ContainsRune(token, 'R')
}

func isForceFlag(token string) bool {
	if token == "--force" {
		return true
	}
	if strings.HasPrefix(token, "--") || !strings.HasPrefix(token, "-") {
		return false
	}
	return strings.ContainsRune(token, 'f')
}

func isShell(name string) bool {
	return strings.EqualFold(name, "bash") || strings.EqualFold(name, "exec") || strings.EqualFold(name, "shell")
}

func commandTokens(text string) []string {
	return strings.FieldsFunc(text, func(r rune) bool {
		return r == ' ' || r == '\n' || r == '\t' || r == ';' || r == '|'
	})
}

func collectStrings(value any, key string, out *[]string) {
	switch typed := value.(type) {
	case string:
		if isCommandKey(key) {
			*out = append(*out, commandTokens(typed)...)
			return
		}
		if isPathKey(key) {
			*out = append(*out, typed)
		}
	case []any:
		for _, item := range typed {
			collectStrings(item, key, out)
		}
	case map[string]any:
		for childKey, item := range typed {
			collectStrings(item, childKey, out)
		}
	}
}

func isPathKey(key string) bool {
	switch strings.ToLower(key) {
	case "path", "file_path", "filepath", "filename", "directory", "cwd", "target":
		return true
	default:
		return false
	}
}

func isCommandKey(key string) bool {
	switch strings.ToLower(key) {
	case "command", "cmd", "script":
		return true
	default:
		return false
	}
}

func fingerprint(event model.Event) string {
	input := strings.Join(strings.Fields(event.Tool.Input), " ")
	if input == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(event.Tool.Name + "\x00" + input))
	return hex.EncodeToString(sum[:])[:16]
}

func touchTime(signal *model.Signal, at time.Time) {
	signal.StartedAt, signal.EndedAt = span(signal.StartedAt, signal.EndedAt, at)
}

func span(start, end, at time.Time) (time.Time, time.Time) {
	if at.IsZero() {
		return start, end
	}
	if start.IsZero() || at.Before(start) {
		start = at
	}
	if at.After(end) {
		end = at
	}
	return start, end
}
