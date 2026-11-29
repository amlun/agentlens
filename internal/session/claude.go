package session

import (
	"encoding/json"
	"strings"

	"github.com/amlun/agentlens/internal/adapter"
	"github.com/amlun/agentlens/internal/analyze"
)

// The list reads bounded head/tail regions instead of parsing every transcript
// during each refresh. Match the adapter's user/context and lifecycle rules.
type claudeRow struct {
	Type           string `json:"type"`
	Subtype        string `json:"subtype"`
	SessionID      string `json:"sessionId"`
	CWD            string `json:"cwd"`
	Version        string `json:"version"`
	Meta           bool   `json:"isMeta"`
	CompactSummary bool   `json:"isCompactSummary"`
	APIError       bool   `json:"isApiErrorMessage"`
	Message        struct {
		Content    json.RawMessage `json:"content"`
		StopReason string          `json:"stop_reason"`
	} `json:"message"`
}

func (r claudeRow) contextMessage() bool {
	text := strings.TrimSpace(contentText(r.Message.Content))
	return r.Meta || r.CompactSummary || strings.HasPrefix(text, "<local-command-") || strings.HasPrefix(text, "<command-name>") || strings.HasPrefix(text, "<command-message>")
}

func claudeMetadata(line []byte, path string) (Summary, bool) {
	var r claudeRow
	if json.Unmarshal(line, &r) != nil || r.SessionID == "" {
		return Summary{}, false
	}
	meta := Summary{ID: adapter.ClaudeSessionID(path, r.SessionID), CWD: r.CWD, Version: r.Version}
	if r.Type == "user" && !r.contextMessage() && !strings.HasPrefix(contentText(r.Message.Content), "[Request interrupted by user") {
		// contentText extracts text blocks only; tool_result is not a prompt.
		meta.Objective = analyze.ObjectiveText(contentText(r.Message.Content), objectiveLimit)
	}
	return meta, true
}

func claudeActivity(line []byte) (activity, evidence string) {
	var r claudeRow
	if json.Unmarshal(line, &r) != nil || r.SessionID == "" {
		return "", ""
	}
	switch r.Type {
	case "system":
		if r.Subtype == "turn_duration" {
			return "ended", "claude/turn_duration"
		}
	case "user":
		if r.contextMessage() {
			return "", ""
		}
		text := contentText(r.Message.Content)
		if text == "[Request interrupted by user]" || text == "[Request interrupted by user for tool use]" {
			return "aborted", "claude/interrupted"
		}
		if text != "" {
			return "started", "claude/user"
		}
		var blocks []struct {
			Type string `json:"type"`
		}
		_ = json.Unmarshal(r.Message.Content, &blocks)
		for _, b := range blocks {
			if b.Type == "image" || b.Type == "document" {
				return "started", "claude/user"
			}
		}
	case "assistant":
		if r.APIError {
			return "", ""
		}
		switch r.Message.StopReason {
		case "end_turn", "stop_sequence", "refusal":
			return "ended", "claude/" + r.Message.StopReason
		case "tool_use":
			return "started", "claude/tool_use"
		}
	}
	return "", ""
}
