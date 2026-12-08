package adapter

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/amlun/agentlens/internal/correlate"
	"github.com/amlun/agentlens/internal/model"
)

type CursorAdapter struct{}

func (CursorAdapter) Name() string { return "cursor" }

func (CursorAdapter) Match(path string, line []byte) bool {
	path = filepath.ToSlash(path)
	if strings.Contains(path, "/agent-transcripts/") && strings.HasSuffix(strings.ToLower(path), ".jsonl") {
		return true
	}
	row := object(line)
	role := str(row["role"])
	return (role == "user" || role == "assistant") && len(object(row["message"])) > 0
}

func (CursorAdapter) NewParser(path string) StreamParser { return NewCursorParser(path) }

// CursorSessionID uses transcript identity when available, then the session
// directory Cursor writes around its JSONL transcript.
func CursorSessionID(path, sessionID string) string {
	if sessionID != "" {
		return sessionID
	}
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	parent := filepath.Base(filepath.Dir(path))
	if parent == "subagents" || parent == "agent-transcripts" || parent == "projects" {
		return base
	}
	return parent
}

// CursorPromptText removes the wrapper Cursor adds around the user-authored
// prompt. Without that wrapper, it returns the recorded text unchanged.
func CursorPromptText(text string) string {
	if start := strings.Index(text, "<user_query>"); start >= 0 {
		text = text[start+len("<user_query>"):]
		if end := strings.Index(text, "</user_query>"); end >= 0 {
			text = text[:end]
		}
		return strings.TrimSpace(text)
	}
	if start := strings.Index(text, "<timestamp>"); start >= 0 {
		if end := strings.Index(text[start:], "</timestamp>"); end >= 0 {
			text = text[:start] + text[start+end+len("</timestamp>"):]
		}
	}
	return strings.TrimSpace(text)
}

type CursorParser struct {
	session     model.Session
	cursor      *correlate.Cursor
	currentTurn string
	turns       map[string]int
	seen        map[string]bool
	unknown     map[string]bool
	sequence    uint64
	position    model.SourcePosition
	hasPosition bool
	source      model.SourceReference
	changed     []model.Event
}

func NewCursorParser(path string) *CursorParser {
	return &CursorParser{
		session: model.Session{Path: path, ID: CursorSessionID(path, ""), Agent: "cursor"},
		cursor:  correlate.NewCursor(), turns: map[string]int{}, seen: map[string]bool{}, unknown: map[string]bool{},
	}
}

func (p *CursorParser) FeedAt(line []byte, lineNo uint64, offset, end int64) ([]model.Event, error) {
	raw := bytes.TrimRight(line, "\r\n")
	sum := sha256.Sum256(raw)
	p.source = model.SourceReference{Offset: offset, Length: int64(len(raw))}
	copy(p.source.Digest[:], sum[:16])
	p.position, p.hasPosition = model.SourcePosition{Offset: end, Line: lineNo}, true
	defer func() { p.source = model.SourceReference{} }()
	return p.Feed(line, lineNo)
}

func (p *CursorParser) Feed(line []byte, lineNo uint64) ([]model.Event, error) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return nil, nil
	}
	p.session.Coverage.Records++
	p.source.Format, p.source.Line = "cursor", lineNo
	before := len(p.session.Events)
	row := object(line)
	if row == nil {
		p.session.Warnings = append(p.session.Warnings, fmt.Sprintf("line %d: invalid JSON object", lineNo))
		p.emit(model.ParseWarning, "Invalid JSON object", "invalid", time.Time{}, nil)
		return p.session.Events[before:], nil
	}
	if id := first(str(row["conversation_id"]), str(row["conversationId"]), str(row["session_id"]), str(row["sessionId"])); id != "" {
		p.session.ID = CursorSessionID(p.session.Path, id)
	}
	p.session.CWD = first(str(row["cwd"]), str(row["project_path"]), str(row["workspace_root"]), p.session.CWD)
	if p.session.CWD == "" {
		var roots []string
		if json.Unmarshal(row["workspace_roots"], &roots) == nil && len(roots) > 0 {
			p.session.CWD = roots[0]
		}
	}
	p.session.Version = first(str(row["cursor_version"]), p.session.Version)
	if modelName := first(str(row["model"]), str(row["model_id"])); modelName != "" && p.currentTurn != "" {
		if index, ok := p.turns[p.currentTurn]; ok && p.session.Turns[index].Model == "" {
			p.session.Turns[index].Model = modelName
		}
	}
	ts := cursorRecordTime(row)
	if id := first(str(row["id"]), str(row["bubble_id"]), str(row["bubbleId"])); id != "" {
		if p.seen[id] {
			p.session.Coverage.Ignored++
			return nil, nil
		}
		p.seen[id] = true
	}
	switch str(row["type"]) {
	case "turn_ended", "turn_end", "turn.completed":
		if message := str(row["error"]); message != "" {
			p.emit(model.SystemMessage, message, "turn_ended/error", ts, nil)
		}
		p.finishTurn(ts, str(row["status"]))
		return p.session.Events[before:], nil
	case "error":
		if message := first(str(row["error"]), str(row["message"])); message != "" {
			p.emit(model.SystemMessage, message, "error", ts, nil)
		} else {
			p.noteUnknown("error")
		}
		return p.session.Events[before:], nil
	}
	switch str(row["role"]) {
	case "user":
		p.userMessage(row, ts, lineNo)
	case "assistant":
		p.assistantMessage(row, ts, lineNo)
	case "system", "developer", "tool":
		// These records contain harness context or tool results that Cursor's
		// transcript format does not consistently retain as reviewable events.
		p.session.Coverage.Ignored++
	default:
		kind := first(str(row["type"]), str(row["role"]), "unknown")
		p.noteUnknown(kind)
	}
	return p.session.Events[before:], nil
}

func (p *CursorParser) userMessage(row record, ts time.Time, line uint64) {
	message := object(row["message"])
	text, taggedTime := cursorUserContent(message["content"])
	if ts.IsZero() {
		ts = taggedTime
	}
	if text == "" {
		p.session.Coverage.Ignored++
		return
	}
	turnID := first(str(row["generation_id"]), str(row["generationId"]), fmt.Sprintf("cursor-turn:%d", line))
	if turnID != p.currentTurn {
		p.closeUnknown(ts)
	}
	p.currentTurn = turnID
	if _, exists := p.turns[turnID]; !exists {
		p.turns[turnID] = len(p.session.Turns)
		p.session.Turns = append(p.session.Turns, model.Turn{ID: turnID, RootID: turnID, CWD: p.session.CWD, StartedAt: ts, Status: "unknown"})
	}
	p.emit(model.UserMessage, text, "user/message", ts, nil)
}

func (p *CursorParser) assistantMessage(row record, ts time.Time, line uint64) {
	message := object(row["message"])
	var blocks []json.RawMessage
	if json.Unmarshal(message["content"], &blocks) != nil {
		if text := rawString(message["content"]); text != "" {
			p.ensureTurn(row, ts, line)
			p.emit(model.AssistantMessage, text, "assistant/text", ts, nil)
			return
		}
		p.session.Coverage.Ignored++
		return
	}
	if blocks == nil {
		p.session.Coverage.Ignored++
		return
	}
	p.ensureTurn(row, ts, line)
	for index, raw := range blocks {
		block := object(raw)
		kind := str(block["type"])
		switch kind {
		case "text":
			if text := str(block["text"]); text != "" {
				p.emit(model.AssistantMessage, text, "assistant/text", ts, nil)
			}
		case "thinking", "reasoning":
			text := first(str(block["text"]), str(block["thinking"]))
			if text != "" {
				p.emit(model.ReasoningSummary, text, "assistant/"+kind, ts, nil)
			}
		case "tool_use", "tool_call":
			p.toolRequest(block, ts, line, index)
		case "image", "document":
			label := "[图片附件]"
			if kind == "document" {
				label = "[文档附件]"
			}
			p.emit(model.AssistantMessage, label, "assistant/"+kind, ts, nil)
		case "":
			p.session.Coverage.Ignored++
		default:
			p.noteUnknown("assistant/" + kind)
			p.emit(model.SystemMessage, "[未支持的 Cursor 内容块: "+kind+"]", "assistant/unknown", ts, nil)
		}
	}
}

func (p *CursorParser) toolRequest(block record, ts time.Time, line uint64, index int) {
	name := first(str(block["name"]), str(block["tool_name"]), str(block["toolName"]), "unknown")
	input := block["input"]
	if len(input) == 0 {
		input = block["arguments"]
	}
	callID := first(str(block["id"]), str(block["tool_use_id"]), str(block["tool_call_id"]))
	if callID == "" {
		callID = fmt.Sprintf("cursor:%s:%d:%d", p.session.ID, line, index)
	}
	tool := &model.ToolOperation{
		CallID: callID, Name: name, Input: rawString(input), State: model.Unknown,
		StateEvidence: "Cursor transcript records the request only",
		Paths:         cursorPaths(name, object(input)),
	}
	p.emit(model.ToolEvent, "", "assistant/tool_use", ts, tool)
}

func (p *CursorParser) closeUnknown(ts time.Time) {
	i, ok := p.turns[p.currentTurn]
	if !ok || p.session.Turns[i].Status != "unknown" {
		return
	}
	p.session.Turns[i].EndedAt = ts
}

func (p *CursorParser) ensureTurn(row record, ts time.Time, line uint64) {
	if p.currentTurn != "" {
		return
	}
	id := first(str(row["generation_id"]), str(row["generationId"]), fmt.Sprintf("cursor-turn:%d", line))
	p.currentTurn = id
	p.turns[id] = len(p.session.Turns)
	p.session.Turns = append(p.session.Turns, model.Turn{ID: id, RootID: id, CWD: p.session.CWD, StartedAt: ts, Status: "unknown"})
}

func (p *CursorParser) finishTurn(ts time.Time, recordedStatus string) {
	index, ok := p.turns[p.currentTurn]
	if !ok {
		p.session.Coverage.Ignored++
		return
	}
	turn := &p.session.Turns[index]
	status, lifecycle := cursorTurnStatus(recordedStatus)
	turn.Status, turn.EndedAt = status, ts
	p.emit(model.Lifecycle, lifecycle, "turn_ended", ts, nil)
	p.currentTurn = ""
}

func cursorTurnStatus(recorded string) (status, lifecycle string) {
	switch strings.ToLower(strings.TrimSpace(recorded)) {
	case "error", "failed", "failure":
		return "failed", "task_failed"
	case "aborted", "cancelled", "canceled":
		return "aborted", "turn_aborted"
	case "success", "completed", "complete":
		return "completed", "task_complete"
	case "":
		// turn_ended confirms the task stopped, but without an explicit status
		// it does not establish whether the task succeeded or failed.
		return "unknown", "task_ended"
	default:
		// An unfamiliar status is not enough evidence to claim success or failure.
		return "unknown", "task_ended"
	}
}

func (p *CursorParser) emit(kind model.EventType, text, record string, ts time.Time, tool *model.ToolOperation) {
	p.sequence++
	source := p.source
	source.Record = record
	event := model.Event{
		ID: fmt.Sprintf("%d:cursor-%d", source.Line, p.sequence), SessionID: p.session.ID, Agent: "cursor",
		TurnID: p.currentTurn, Sequence: p.sequence, Type: kind, Text: text, Time: ts, Tool: tool,
		Context: &model.EventContext{CWD: p.session.CWD}, Source: source,
	}
	if kind == model.ToolEvent {
		event.ProjectionKind = model.ProjectionRequest
	}
	p.session.Events = append(p.session.Events, event)
}

func (p *CursorParser) noteUnknown(kind string) {
	p.session.Coverage.Unknown++
	if !p.unknown[kind] {
		p.unknown[kind] = true
		p.session.Coverage.UnknownTypes = append(p.session.Coverage.UnknownTypes, kind)
		sort.Strings(p.session.Coverage.UnknownTypes)
	}
}

func (p *CursorParser) Session() (model.Session, error) {
	session := p.session
	session.Turns = append([]model.Turn(nil), p.session.Turns...)
	session.Coverage.UnknownTypes = append([]string(nil), p.session.Coverage.UnknownTypes...)
	if p.hasPosition {
		position := p.position
		session.Position = &position
	}
	view := p.cursor.Apply(session)
	p.changed = p.cursor.TakeChanges()
	return view, nil
}

func (p *CursorParser) TakeChanges() []model.Event {
	changed := p.changed
	p.changed = nil
	return changed
}

func cursorUserContent(raw json.RawMessage) (string, time.Time) {
	if text := str(raw); text != "" {
		return CursorPromptText(text), cursorTimestamp(text)
	}
	var blocks []map[string]json.RawMessage
	if json.Unmarshal(raw, &blocks) != nil {
		return "", time.Time{}
	}
	var parts []string
	var at time.Time
	for _, block := range blocks {
		switch str(block["type"]) {
		case "text":
			text := str(block["text"])
			if at.IsZero() {
				at = cursorTimestamp(text)
			}
			if text = CursorPromptText(text); text != "" {
				parts = append(parts, text)
			}
		case "image":
			parts = append(parts, "[图片附件]")
		case "document":
			parts = append(parts, "[文档附件]")
		}
	}
	return strings.Join(parts, "\n"), at
}

var cursorTimezone = regexp.MustCompile(`\s*\(UTC([+-])(\d{1,2})(?::?(\d{2}))?\)\s*$`)

func cursorTimestamp(text string) time.Time {
	start := strings.Index(text, "<timestamp>")
	if start < 0 {
		return time.Time{}
	}
	text = text[start+len("<timestamp>"):]
	end := strings.Index(text, "</timestamp>")
	if end < 0 {
		return time.Time{}
	}
	value := strings.TrimSpace(text[:end])
	offsetSeconds := 0
	if match := cursorTimezone.FindStringSubmatch(value); match != nil {
		hours := atoi(match[2])
		minutes := atoi(match[3])
		offsetSeconds = (hours*60 + minutes) * 60
		if match[1] == "-" {
			offsetSeconds = -offsetSeconds
		}
		value = strings.TrimSpace(cursorTimezone.ReplaceAllString(value, ""))
	}
	parsed, err := time.Parse("Monday, Jan 2, 2006, 3:04 PM", value)
	if err != nil {
		return time.Time{}
	}
	return time.Date(parsed.Year(), parsed.Month(), parsed.Day(), parsed.Hour(), parsed.Minute(), parsed.Second(), 0, time.FixedZone("Cursor local", offsetSeconds))
}

func cursorRecordTime(row record) time.Time {
	if timestamp := parseTime(str(row["timestamp"])); !timestamp.IsZero() {
		return timestamp
	}
	for _, key := range []string{"createdAt", "created_at", "timestamp"} {
		if value := number(row[key]); value > 0 {
			return time.UnixMilli(int64(value))
		}
	}
	return time.Time{}
}

func cursorPaths(name string, input record) []model.PathTouch {
	name = strings.ToLower(strings.ReplaceAll(name, "_", ""))
	direction := model.PathUnknown
	switch name {
	case "read", "readfile", "grep", "glob", "listdir", "search":
		direction = model.PathRead
	case "write", "writefile", "edit", "strreplace", "applypatch", "multiedit":
		direction = model.PathWrite
	case "delete", "deletefile":
		direction = model.PathDelete
	default:
		return nil
	}
	path := first(str(input["path"]), str(input["file_path"]), str(input["filePath"]), str(input["target_file"]), str(input["targetFile"]), str(input["notebook_path"]), str(input["notebookPath"]))
	if path == "" && direction == model.PathRead {
		path = first(str(input["directory"]), str(input["search_dir"]), str(input["searchDir"]))
	}
	if path == "" {
		return nil
	}
	return []model.PathTouch{{Path: path, Direction: direction}}
}

func atoi(value string) int {
	n := 0
	for _, digit := range value {
		if digit < '0' || digit > '9' {
			return 0
		}
		n = n*10 + int(digit-'0')
	}
	return n
}
