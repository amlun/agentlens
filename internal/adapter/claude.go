package adapter

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/amlun/agentlens/internal/correlate"
	"github.com/amlun/agentlens/internal/model"
)

type ClaudeAdapter struct{}

func (ClaudeAdapter) Name() string { return "claude" }

func (ClaudeAdapter) Match(path string, line []byte) bool {
	if strings.Contains(filepath.ToSlash(path), "/.claude/projects/") {
		return true
	}
	r := object(line)
	// Cursor records can carry the same sessionId field as Claude while
	// using a top-level role. Let Cursor claim those records instead of
	// routing them through Claude's message-block parser.
	if str(r["role"]) != "" {
		return false
	}
	if str(r["sessionId"]) != "" {
		switch str(r["type"]) {
		case "user", "assistant", "system", "summary", "attachment", "file-history-snapshot", "queue-operation", "custom-title", "ai-title", "agent-name", "last-prompt", "permission-mode", "tag", "agent-color", "pr-link":
			return true
		}
	}
	switch str(r["type"]) {
	case "file-history-snapshot", "queue-operation", "summary", "custom-title", "ai-title", "agent-name", "last-prompt", "permission-mode":
		return true
	}
	return false
}

func (ClaudeAdapter) NewParser(path string) StreamParser { return NewClaudeParser(path) }

// ClaudeSessionID scopes subagent transcripts to their own file. Claude logs
// reuse the parent's sessionId, but UI selection and summaries need distinct
// identities for each independently reviewed transcript.
func ClaudeSessionID(path, sessionID string) string {
	if filepath.Base(filepath.Dir(path)) == "subagents" {
		return sessionID + "/" + strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	return sessionID
}

// Claude Code stores message content blocks in separate JSONL records. A
// message.id can repeat with different uuid values and cumulative usage.
// Keep transcript identity, content deduplication and token accounting separate.
type ClaudeParser struct {
	session     model.Session
	cursor      *correlate.Cursor
	changed     []model.Event
	currentTurn string
	turns       map[string]int
	seen        map[string]bool
	blocks      map[string]map[[32]byte]int
	usage       map[string]model.Usage
	calls       map[string]claudeCall
	unknown     map[string]bool
	position    model.SourcePosition
	hasPosition bool
	source      model.SourceReference
	sequence    uint64
}

type claudeCall struct {
	name       string
	background bool
}

func NewClaudeParser(path string) *ClaudeParser {
	return &ClaudeParser{
		session: model.Session{Path: path, ID: strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)), Agent: "claude"},
		cursor:  correlate.NewCursor(), turns: map[string]int{}, seen: map[string]bool{},
		blocks: map[string]map[[32]byte]int{}, usage: map[string]model.Usage{},
		calls: map[string]claudeCall{}, unknown: map[string]bool{},
	}
}

func (p *ClaudeParser) FeedAt(line []byte, lineNo uint64, offset, end int64) ([]model.Event, error) {
	raw := bytes.TrimRight(line, "\r\n")
	sum := sha256.Sum256(raw)
	p.source = model.SourceReference{Offset: offset, Length: int64(len(raw))}
	copy(p.source.Digest[:], sum[:16])
	p.position, p.hasPosition = model.SourcePosition{Offset: end, Line: lineNo}, true
	defer func() { p.source = model.SourceReference{} }()
	return p.Feed(line, lineNo)
}

func (p *ClaudeParser) Feed(line []byte, lineNo uint64) ([]model.Event, error) {
	if len(bytes.TrimSpace(line)) == 0 {
		return nil, nil
	}
	p.session.Coverage.Records++
	p.source.Format, p.source.Line = "claude", lineNo
	before := len(p.session.Events)
	var r record
	if json.Unmarshal(line, &r) != nil || r == nil {
		p.session.Warnings = append(p.session.Warnings, fmt.Sprintf("line %d: invalid JSON object", lineNo))
		p.emit(model.ParseWarning, "Invalid JSON object", "invalid", time.Time{}, nil)
		return p.session.Events[before:], nil
	}
	if id := str(r["sessionId"]); id != "" {
		p.session.ID = ClaudeSessionID(p.session.Path, id)
	}
	p.session.CWD = first(str(r["cwd"]), p.session.CWD)
	p.session.Version = first(str(r["version"]), p.session.Version)
	typ, ts := str(r["type"]), parseTime(str(r["timestamp"]))
	msg := object(r["message"])
	apiError := claudeBool(r["isApiErrorMessage"])
	if typ == "assistant" && !apiError {
		p.recordUsage(msg, r, lineNo)
	}
	if id := str(r["uuid"]); id != "" {
		if p.seen[id] {
			p.session.Coverage.Ignored++
			return nil, nil
		}
		p.seen[id] = true
	}
	switch typ {
	case "user", "assistant":
		p.message(r, msg, ts, apiError)
	case "system":
		subtype := str(r["subtype"])
		switch subtype {
		case "turn_duration":
			if i, ok := p.turns[p.currentTurn]; !ok || p.session.Turns[i].Status != "aborted" {
				p.finish("completed", ts)
			}
		case "compact_boundary", "microcompact_boundary":
			p.emit(model.Lifecycle, "compacted", "system/"+subtype, ts, nil)
		default:
			text := claudeContent(r["content"])
			if text == "" {
				text = subtype
			}
			if text != "" {
				p.emit(model.SystemMessage, text, "system/"+subtype, ts, nil)
			} else {
				p.session.Coverage.Ignored++
			}
		}
	case "summary":
		p.emit(model.SystemMessage, str(r["summary"]), "summary", ts, nil)
	case "attachment":
		// Attachments are harness context, not a new user request. Do not
		// display base64 bodies or treat embedded paths as tool operations.
		attachment := object(r["attachment"])
		text := first(str(attachment["text"]), str(attachment["content"]))
		if text == "" {
			text = "[附件: " + first(str(attachment["type"]), "unknown") + "]"
		}
		p.emit(model.SystemMessage, text, "attachment", ts, nil)
	case "file-history-snapshot", "queue-operation", "custom-title", "ai-title", "agent-name", "last-prompt", "permission-mode", "tag", "agent-color", "pr-link":
		p.session.Coverage.Ignored++
	default:
		p.noteUnknown(first(typ, "unknown"))
	}
	return p.session.Events[before:], nil
}

func (p *ClaudeParser) message(r, msg record, ts time.Time, apiError bool) {
	typ := str(r["type"])
	content := msg["content"]
	text := claudeContent(content)
	if typ == "user" && claudeInterrupted(text) {
		p.emit(model.SystemMessage, text, "user/interrupted", ts, nil)
		p.finish("aborted", ts)
		return
	}
	system := claudeBool(r["isMeta"]) || claudeBool(r["isCompactSummary"]) || apiError || claudeLocalCommand(text)
	var blocks []json.RawMessage
	if json.Unmarshal(content, &blocks) != nil {
		if text == "" {
			p.session.Coverage.Ignored++
			return
		}
		if system {
			p.emit(model.SystemMessage, text, typ+"/context", ts, nil)
			return
		}
		if typ == "user" {
			p.start(r, ts)
		} else {
			p.ensureTurn(r, ts)
		}
		kind := model.UserMessage
		if typ == "assistant" {
			kind = model.AssistantMessage
		}
		p.emit(kind, text, typ+"/text", ts, nil)
	} else {
		if typ == "user" && !system && claudeHasRequest(blocks) {
			p.start(r, ts)
		}
		if typ == "assistant" && !system {
			p.ensureTurn(r, ts)
		}
		key := first(str(msg["id"]), str(r["uuid"]), fmt.Sprintf("line:%d", p.source.Line))
		if p.blocks[key] == nil {
			p.blocks[key] = map[[32]byte]int{}
		}
		occurrences := map[[32]byte]int{}
		for _, raw := range blocks {
			hash := sha256.Sum256(raw)
			occurrences[hash]++
			if p.blocks[key][hash] >= occurrences[hash] {
				continue
			}
			p.blocks[key][hash] = occurrences[hash]
			b := object(raw)
			bt := str(b["type"])
			if system {
				p.emit(model.SystemMessage, claudeContent(raw), typ+"/context", ts, nil)
				continue
			}
			switch bt {
			case "text", "image", "document", "thinking", "redacted_thinking":
				kind := model.UserMessage
				if typ == "assistant" {
					kind = model.AssistantMessage
				}
				if bt == "thinking" || bt == "redacted_thinking" {
					kind = model.ReasoningSummary
				}
				p.emit(kind, claudeContent(raw), typ+"/"+bt, ts, nil)
			case "tool_use":
				input := object(b["input"])
				id, name := str(b["id"]), str(b["name"])
				p.calls[id] = claudeCall{name: name, background: claudeBool(input["run_in_background"])}
				tool := &model.ToolOperation{CallID: id, Name: name, Input: rawString(b["input"]), State: model.Pending, Paths: claudePaths(name, input)}
				p.emit(model.ToolEvent, "", typ+"/tool_use", ts, tool)
			case "tool_result":
				id := str(b["tool_use_id"])
				// toolUseResult describes a single result; never apply one
				// envelope to several results in the same source record.
				var meta record
				if claudeResultCount(blocks) == 1 {
					meta = object(r["toolUseResult"])
				}
				outcome := claudeOutcome(p.calls[id], b, meta)
				tool := &model.ToolOperation{CallID: id, Output: claudeContent(b["content"]), State: outcome.OperationState(), StateEvidence: outcome.Evidence, Outcome: outcome}
				p.emit(model.ToolEvent, "", typ+"/tool_result", ts, tool)
			default:
				p.noteUnknown(typ + "/" + first(bt, "unknown"))
				p.emit(model.SystemMessage, "[未支持的内容块: "+first(bt, "unknown")+"]", typ+"/unknown", ts, nil)
			}
		}
	}
	if typ == "assistant" && !system {
		if index, ok := p.turns[p.currentTurn]; ok {
			p.session.Turns[index].Model = first(str(msg["model"]), p.session.Turns[index].Model)
		}
		switch str(msg["stop_reason"]) {
		case "end_turn", "stop_sequence", "refusal":
			p.finish("completed", ts)
		}
	}
}

func (p *ClaudeParser) start(r record, ts time.Time) {
	p.closeUnknown(ts)
	id := first(str(r["uuid"]), fmt.Sprintf("claude-turn:%d", p.source.Line))
	p.currentTurn = id
	p.turns[id] = len(p.session.Turns)
	p.session.Turns = append(p.session.Turns, model.Turn{ID: id, RootID: id, CWD: p.session.CWD, StartedAt: ts, Status: "running"})
	p.emit(model.Lifecycle, "task_started", "user/turn_start", ts, nil)
}

// A new Claude user request establishes the next Turn boundary, but it does
// not prove how the prior Turn ended. Close a still-open Turn as unknown so
// it cannot remain falsely active or be reported as completed.
func (p *ClaudeParser) closeUnknown(ts time.Time) {
	i, ok := p.turns[p.currentTurn]
	if !ok || p.session.Turns[i].Status != "running" {
		return
	}
	p.session.Turns[i].Status = "unknown"
	p.session.Turns[i].EndedAt = ts
}

func (p *ClaudeParser) ensureTurn(r record, ts time.Time) {
	if p.currentTurn == "" {
		p.start(r, ts)
	}
}

func (p *ClaudeParser) finish(status string, ts time.Time) {
	i, ok := p.turns[p.currentTurn]
	if !ok {
		p.session.Coverage.Ignored++
		return
	}
	turn := &p.session.Turns[i]
	if turn.Status == status {
		return
	}
	turn.Status, turn.EndedAt = status, ts
	text := "task_complete"
	if status == "aborted" {
		text = "turn_aborted"
	}
	p.emit(model.Lifecycle, text, "system/"+text, ts, nil)
}

func (p *ClaudeParser) emit(kind model.EventType, text, record string, ts time.Time, tool *model.ToolOperation) {
	p.sequence++
	source := p.source
	source.Record = record
	e := model.Event{ID: fmt.Sprintf("%d:claude-%d", source.Line, p.sequence), SessionID: p.session.ID, Agent: "claude", TurnID: p.currentTurn,
		Sequence: p.sequence, Type: kind, Text: text, Time: ts, Tool: tool, Context: &model.EventContext{CWD: p.session.CWD}, Source: source}
	if kind == model.ToolEvent {
		e.ProjectionKind = model.ProjectionRequest
	}
	p.session.Events = append(p.session.Events, e)
}

func (p *ClaudeParser) recordUsage(msg, row record, line uint64) {
	raw := object(msg["usage"])
	if len(raw) == 0 {
		return
	}
	id := first(str(msg["id"]), str(row["uuid"]), fmt.Sprintf("line:%d", line))
	u := model.Usage{Output: int64(number(raw["output_tokens"])), CachedInput: int64(number(raw["cache_read_input_tokens"])), CacheWrite: int64(number(raw["cache_creation_input_tokens"]))}
	u.Input = int64(number(raw["input_tokens"])) + u.CachedInput + u.CacheWrite
	old := p.usage[id]
	// Per-message snapshots repeat across text/thinking/tool_use records.
	// Keep the largest observed counters, not the sum of those snapshots.
	next := model.Usage{Input: max(old.Input, u.Input), Output: max(old.Output, u.Output), CachedInput: max(old.CachedInput, u.CachedInput), CacheWrite: max(old.CacheWrite, u.CacheWrite)}
	p.session.Usage.Input += next.Input - old.Input
	p.session.Usage.Output += next.Output - old.Output
	p.session.Usage.CachedInput += next.CachedInput - old.CachedInput
	p.session.Usage.CacheWrite += next.CacheWrite - old.CacheWrite
	p.session.Usage.Basis = "claude_message_usage"
	p.usage[id] = next
}

func (p *ClaudeParser) noteUnknown(kind string) {
	p.session.Coverage.Unknown++
	if !p.unknown[kind] {
		p.unknown[kind] = true
		p.session.Coverage.UnknownTypes = append(p.session.Coverage.UnknownTypes, kind)
		sort.Strings(p.session.Coverage.UnknownTypes)
	}
}

func (p *ClaudeParser) Session() (model.Session, error) {
	s := p.session
	s.Turns = append([]model.Turn(nil), s.Turns...)
	s.Coverage.UnknownTypes = append([]string(nil), s.Coverage.UnknownTypes...)
	if p.hasPosition {
		pos := p.position
		s.Position = &pos
	}
	view := p.cursor.Apply(s)
	p.changed = p.cursor.TakeChanges()
	return view, nil
}

func (p *ClaudeParser) TakeChanges() []model.Event {
	changed := p.changed
	p.changed = nil
	return changed
}

func claudeBool(raw json.RawMessage) bool { return bytes.Equal(bytes.TrimSpace(raw), []byte("true")) }

func claudeInterrupted(text string) bool {
	return text == "[Request interrupted by user]" || text == "[Request interrupted by user for tool use]"
}

func claudeLocalCommand(text string) bool {
	for _, prefix := range []string{"<local-command-", "<command-name>", "<command-message>"} {
		if strings.HasPrefix(strings.TrimSpace(text), prefix) {
			return true
		}
	}
	return false
}

func claudeHasRequest(blocks []json.RawMessage) bool {
	for _, raw := range blocks {
		switch str(object(raw)["type"]) {
		case "text", "image", "document":
			return true
		}
	}
	return false
}

func claudeResultCount(blocks []json.RawMessage) int {
	n := 0
	for _, raw := range blocks {
		if str(object(raw)["type"]) == "tool_result" {
			n++
		}
	}
	return n
}

// Render structured content without leaking binary payloads into the timeline.
func claudeContent(raw json.RawMessage) string {
	if s := str(raw); s != "" {
		return s
	}
	var blocks []json.RawMessage
	if json.Unmarshal(raw, &blocks) == nil && blocks != nil {
		parts := make([]string, 0, len(blocks))
		for _, b := range blocks {
			if s := claudeContent(b); s != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, "\n")
	}
	b := object(raw)
	switch str(b["type"]) {
	case "text":
		return str(b["text"])
	case "thinking":
		return str(b["thinking"])
	case "redacted_thinking":
		return "[已隐藏的思考内容]"
	case "image":
		return "[图片: " + first(str(object(b["source"])["media_type"]), "image") + "]"
	case "document":
		return "[文档: " + first(str(b["title"]), str(object(b["source"])["media_type"]), "document") + "]"
	case "tool_reference":
		return "[工具: " + str(b["tool_name"]) + "]"
	}
	return ""
}

func claudePaths(name string, input record) []model.PathTouch {
	direction, key := model.PathUnknown, "file_path"
	switch name {
	case "Read":
		direction = model.PathRead
	case "Write", "Edit", "MultiEdit":
		direction = model.PathWrite
	case "NotebookEdit":
		direction, key = model.PathWrite, "notebook_path"
	case "Grep", "Glob":
		direction, key = model.PathRead, "path"
	default:
		return nil
	}
	if path := str(input[key]); path != "" {
		return []model.PathTouch{{Path: path, Direction: direction}}
	}
	return nil
}
