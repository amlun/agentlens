package nativeui

import (
	"fmt"
	"github.com/amlun/agentlens/internal/i18n"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
)

type projectSessionGroup struct {
	Key      string
	Label    string
	Sessions []bindings.SessionSummary
	P0       int
	P1       int
}

func groupSessions(sessions []bindings.SessionSummary) []projectSessionGroup {
	buckets := make(map[string][]bindings.SessionSummary)
	for _, session := range sessions {
		key := strings.TrimSpace(session.CWD)
		if key == "-" || key == "." || strings.EqualFold(key, "unknown") || key == "未知项目" {
			key = ""
		}
		buckets[key] = append(buckets[key], session)
	}
	keys := make([]string, 0, len(buckets))
	for key := range buckets {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		ti, tj := latestSessionTime(buckets[keys[i]]), latestSessionTime(buckets[keys[j]])
		if !ti.Equal(tj) {
			return ti.After(tj)
		}
		// Map iteration changes between animation frames. Equal timestamps
		// need a stable tie-breaker so running glyphs cannot reorder projects.
		return keys[i] < keys[j]
	})

	labels := make(map[string]string, len(keys))
	labelCounts := make(map[string]int)
	for _, key := range keys {
		label := projectLabel(key)
		labels[key] = label
		labelCounts[label]++
	}
	for _, key := range keys {
		if labelCounts[labels[key]] > 1 && key != "" {
			parent := filepath.Base(filepath.Dir(key))
			if parent != "." && parent != string(filepath.Separator) && parent != "" {
				labels[key] = parent + " / " + labels[key]
			} else {
				labels[key] = key
			}
		}
	}

	groups := make([]projectSessionGroup, 0, len(keys))
	for _, key := range keys {
		items := buckets[key]
		sort.SliceStable(items, func(i, j int) bool {
			ti, tj := parseTime(items[i].UpdatedAt), parseTime(items[j].UpdatedAt)
			if !ti.Equal(tj) {
				return ti.After(tj)
			}
			return items[i].Path < items[j].Path
		})
		group := projectSessionGroup{Key: key, Label: labels[key], Sessions: items}
		for _, session := range items {
			switch session.RiskLevel {
			case "p0":
				group.P0++
			case "p1":
				group.P1++
			}
		}
		groups = append(groups, group)
	}
	return groups
}

func latestSessionTime(sessions []bindings.SessionSummary) time.Time {
	var latest time.Time
	for _, session := range sessions {
		if updated := parseTime(session.UpdatedAt); updated.After(latest) {
			latest = updated
		}
	}
	return latest
}

func projectLabel(cwd string) string {
	if cwd == "" {
		return i18n.T("unknown_project")
	}
	label := filepath.Base(strings.TrimRight(cwd, `/\`))
	if label == "." || label == string(filepath.Separator) || label == "" {
		return cwd
	}
	return label
}

func parseTime(value string) time.Time {
	parsed, _ := time.Parse(time.RFC3339, value)
	return parsed
}

func shortSessionTitle(session bindings.SessionSummary) string {
	if objective := strings.TrimSpace(strings.Join(strings.Fields(session.Objective), " ")); objective != "" {
		return clip(objective, 64)
	}
	shortID := session.ID
	if len(shortID) > 7 {
		shortID = shortID[len(shortID)-7:]
	}
	if shortID == "" {
		shortID = filepath.Base(session.Path)
	}
	return i18n.T("session_3") + shortID
}

func relativeWrite(value string, now time.Time) string {
	updated := parseTime(value)
	if updated.IsZero() {
		return i18n.T("time_unknown")
	}
	minutes := int(now.Sub(updated).Minutes())
	if minutes < 1 {
		return i18n.T("just_written")
	}
	if minutes < 60 {
		return fmt.Sprintf(i18n.T("d_minutes_ago"), minutes)
	}
	hours := minutes / 60
	if hours < 36 {
		return fmt.Sprintf(i18n.T("d_hours_ago"), hours)
	}
	days := hours / 24
	if days == 1 {
		return i18n.T("yesterday")
	}
	return fmt.Sprintf(i18n.T("d_days_ago"), days)
}

func activityLabel(activity string) string {
	switch activity {
	case "started", "running":
		return i18n.T("in_progress_log_status")
	case "ended", "completed":
		return i18n.T("ended")
	case "failed":
		return i18n.T("failed")
	case "aborted":
		return i18n.T("aborted")
	default:
		return i18n.T("status_unknown")
	}
}

func matchesEvent(event bindings.Event, filter, query, focusedPath string, signals []bindings.Signal) bool {
	if focusedPath != "" && !eventTouchesPath(event, focusedPath) {
		return false
	}
	switch filter {
	case "dialogue":
		kind := strings.ToLower(event.Type)
		if kind != "user" && kind != "assistant" && kind != "system" && kind != "reasoning" {
			return false
		}
	case "command":
		if !isCommandEvent(event) {
			return false
		}
	case "file":
		if !isFileEvent(event) {
			return false
		}
	case "issue", "failed":
		if !isIssueEvent(event, signals) {
			return false
		}
	case "tools":
		if event.Tool == nil {
			return false
		}
	case "messages":
		kind := strings.ToLower(event.Type)
		if !strings.Contains(kind, "message") && kind != "user" && kind != "assistant" {
			return false
		}
	}
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		return true
	}
	var name, input, output, paths string
	if event.Tool != nil {
		name, input, output = event.Tool.Name, event.Tool.Input, event.Tool.Output
		for _, touch := range event.Tool.Paths {
			paths += "\n" + touch.Path + "\n" + touch.ResolvedPath
		}
	}
	text := strings.ToLower(strings.Join([]string{event.ID, event.Type, event.Text, event.Record, event.Projection, name, input, output, paths}, "\n"))
	return strings.Contains(text, needle)
}

func isCommandEvent(event bindings.Event) bool {
	if strings.Contains(strings.ToLower(event.Record), "commandexecution") {
		return true
	}
	if event.Tool == nil {
		return false
	}
	if event.Tool.Category == "verify" || event.Tool.Category == "git" || event.Tool.Category == "explore" {
		return true
	}
	name := strings.ToLower(event.Tool.Name)
	return name == "exec" || name == "shell" || strings.Contains(name, "terminal") || strings.Contains(name, "command") || name == "bash" || name == "zsh"
}

func isFileEvent(event bindings.Event) bool {
	if event.Tool == nil {
		return false
	}
	if len(event.Tool.Paths) > 0 {
		return true
	}
	if event.Tool.Category == "mutate" {
		return true
	}
	name := strings.ToLower(event.Tool.Name)
	for _, keyword := range []string{"file", "read", "write", "edit", "patch", "image", "delete"} {
		if strings.Contains(name, keyword) {
			return true
		}
	}
	return false
}

func isIssueEvent(event bindings.Event, signals []bindings.Signal) bool {
	if event.Type == "parse_warning" || (event.Tool != nil && (event.Tool.State == "failed" || (event.Tool.Outcome != nil && event.Tool.Outcome.State == "failed"))) {
		return true
	}
	for _, signal := range signals {
		for _, evidenceID := range signal.Evidence {
			if evidenceID == event.ID {
				return true
			}
		}
	}
	return false
}

func eventTouchesPath(event bindings.Event, focused string) bool {
	if event.Tool == nil {
		return false
	}
	want := strings.ToLower(strings.TrimSpace(filepath.Clean(focused)))
	leaf := strings.ToLower(filepath.Base(want))
	for _, touch := range event.Tool.Paths {
		for _, candidate := range []string{touch.Path, touch.ResolvedPath} {
			got := strings.ToLower(strings.TrimSpace(filepath.Clean(candidate)))
			if got == want || (leaf != "." && strings.Contains(strings.ReplaceAll(got, `\`, "/"), strings.ReplaceAll(leaf, `\`, "/"))) {
				return true
			}
		}
	}
	return false
}

func eventTitle(event bindings.Event) string {
	label := monitorMessagePresentation(event).Label
	if event.Tool != nil && event.Tool.Name != "" {
		return label + " · " + event.Tool.Name
	}
	return label
}

func eventExcerpt(event bindings.Event, limit int) string {
	value := event.Text
	if value == "" && event.Tool != nil {
		value = event.Tool.Input
	}
	return clip(strings.Join(strings.Fields(value), " "), limit)
}

func formatBytes(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	div, exp := int64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(bytes)/float64(div), "KMGTPE"[exp])
}
