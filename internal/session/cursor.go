package session

import (
	"encoding/json"
	"strings"

	"github.com/amlun/agentlens/internal/adapter"
	"github.com/amlun/agentlens/internal/analyze"
)

type cursorRow struct {
	Type           string   `json:"type"`
	Status         string   `json:"status"`
	Role           string   `json:"role"`
	ConversationID string   `json:"conversation_id"`
	ConversationId string   `json:"conversationId"`
	SessionID      string   `json:"session_id"`
	SessionId      string   `json:"sessionId"`
	CWD            string   `json:"cwd"`
	ProjectPath    string   `json:"project_path"`
	WorkspaceRoot  string   `json:"workspace_root"`
	CursorVersion  string   `json:"cursor_version"`
	WorkspaceRoots []string `json:"workspace_roots"`
	Message        struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

func cursorMetadata(line []byte, path string) (Summary, bool) {
	var row cursorRow
	if json.Unmarshal(line, &row) != nil || (row.Role != "user" && row.Role != "assistant") || len(row.Message.Content) == 0 {
		return Summary{}, false
	}
	id := adapter.CursorSessionID(path, firstValue(row.ConversationID, row.ConversationId, row.SessionID, row.SessionId))
	meta := Summary{
		ID: id, CWD: firstValue(row.CWD, row.ProjectPath, row.WorkspaceRoot), Version: row.CursorVersion,
	}
	if meta.CWD == "" && len(row.WorkspaceRoots) > 0 {
		meta.CWD = row.WorkspaceRoots[0]
	}
	if row.Role == "user" {
		text := adapter.CursorPromptText(contentText(row.Message.Content))
		meta.Objective = analyze.ObjectiveText(text, objectiveLimit)
	}
	return meta, true
}

func cursorActivity(line []byte) (activity, evidence string) {
	var row cursorRow
	if json.Unmarshal(line, &row) != nil {
		return "", ""
	}
	switch strings.ToLower(row.Type) {
	case "turn_ended", "turn_end", "turn.completed":
		switch strings.ToLower(strings.TrimSpace(row.Status)) {
		case "error", "failed", "failure":
			return "failed", "cursor/turn_ended/error"
		case "aborted", "cancelled", "canceled":
			return "aborted", "cursor/turn_ended/aborted"
		}
		return "ended", "cursor/turn_ended"
	default:
		return "", ""
	}
}

func firstValue(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
