package adapter

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/amlun/agentlens/internal/correlate"
	"github.com/amlun/agentlens/internal/model"
)

// CodexParser keeps Codex state across appended JSONL lines. Pairing is applied
// when Session is read, so a partial line never changes an earlier call.
type CodexParser struct {
	position      model.SourcePosition
	hasPosition   bool
	sourceOffset  int64
	sourceRaw     []byte
	cells         map[string][]pendingScript
	completions   []scriptCompletion
	processes     map[string][]model.Event
	processCalls  map[string]*processCall
	processStarts map[string]uint64
	session       model.Session
	currentTurn   string
	boundaryTurn  string
	boundaryFor   string
	lineNo        uint64
	turns         map[string]int
	seenID        map[string]struct{}
	seenText      map[string]struct{}
	threadUsage   bool
	unknownTypes  map[string]struct{}
	cursor        *correlate.Cursor
	changed       []model.Event
}

func NewCodexParser(path string) *CodexParser {
	return &CodexParser{
		session:      model.Session{Path: path, ID: strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))},
		turns:        map[string]int{},
		seenID:       map[string]struct{}{},
		seenText:     map[string]struct{}{},
		unknownTypes: map[string]struct{}{},
	}
}

func (p *CodexParser) Feed(line []byte, lineNo uint64) ([]model.Event, error) {
	return p.feed(line, lineNo)
}

func (p *CodexParser) FeedAt(line []byte, lineNo uint64, offset, end int64) ([]model.Event, error) {
	p.sourceOffset = offset
	p.sourceRaw = bytes.TrimRight(line, "\r\n")
	p.position = model.SourcePosition{Offset: end, Line: lineNo}
	p.hasPosition = true
	defer func() { p.sourceRaw = nil; p.sourceOffset = 0 }()
	return p.feed(line, lineNo)
}

func (p *CodexParser) feed(line []byte, lineNo uint64) ([]model.Event, error) {
	if lineNo > p.lineNo {
		p.lineNo = lineNo
	}
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return nil, nil
	}
	p.session.Coverage.Records++
	var rec record
	if err := json.Unmarshal(line, &rec); err != nil || rec == nil {
		warning := fmt.Sprintf("line %d: invalid JSON object", lineNo)
		p.session.Warnings = append(p.session.Warnings, warning)
		event := p.event(lineNo, time.Time{}, p.currentTurn, model.ParseWarning, "invalid", "parse", "Invalid JSON object", nil)
		p.session.Events = append(p.session.Events, event)
		return []model.Event{event}, nil
	}

	topType := str(rec["type"])
	payload := object(rec["payload"])
	ts := parseTime(str(rec["timestamp"]))
	var closedTurn string
	if topType == "turn_context" {
		closedTurn = p.selectTurn(str(payload["turn_id"]), ts)
	} else if topType == "event_msg" && str(payload["type"]) == "task_started" {
		started := parseTime(str(payload["started_at"]))
		if started.IsZero() {
			started = ts
		}
		closedTurn = p.selectTurn(first(str(payload["turn_id"]), p.currentTurn), started)
	}
	if topType == "token_usage_record" {
		p.recordUsage(object(rec["payload"]))
	}
	if topType == "turn_context" {
		p.updateTurn(payload, "", ts)
	}
	agent, events := p.decode(rec, lineNo)
	if closedTurn != "" {
		boundary := p.event(lineNo, ts, closedTurn, model.Lifecycle, topType+"/implicit_end", "implicit_end", "task_ended", nil)
		events = append([]model.Event{boundary}, events...)
	}
	if agent != "" {
		if p.session.Agent != "" && p.session.Agent != agent {
			return nil, fmt.Errorf("mixed session formats in %s", p.session.Path)
		}
		p.session.Agent = agent
	}
	for i := range events {
		if events[i].TurnID == "" {
			events[i].TurnID = p.currentTurn
		}
		if events[i].SessionID == "" {
			events[i].SessionID = p.session.ID
		}
		if events[i].Agent == "" {
			events[i].Agent = p.session.Agent
		}
		if events[i].Context == nil {
			cwd := p.session.CWD
			if turnIndex, ok := p.turns[events[i].TurnID]; ok && p.session.Turns[turnIndex].CWD != "" {
				cwd = p.session.Turns[turnIndex].CWD
			}
			// Capture before a later turn_context can change this directory.
			events[i].Context = &model.EventContext{CWD: cwd}
		}
	}
	if topType == "event_msg" {
		switch str(payload["type"]) {
		case "task_started":
			p.updateTurn(payload, "running", ts)
		case "task_complete":
			p.updateTurn(payload, "completed", ts)
		case "turn_aborted":
			p.updateTurn(payload, "aborted", ts)
		}
	}
	p.session.Events = append(p.session.Events, events...)
	return events, nil
}

func (p *CodexParser) recordUsage(payload record) {
	if thread := object(payload["thread_token_usage"]); len(thread) > 0 {
		p.session.Usage = usageFrom(thread, "thread_snapshot")
		p.threadUsage = true
		return
	}
	if p.threadUsage {
		return
	}
	usage := object(payload["usage"])
	if len(usage) == 0 {
		return
	}
	p.session.Usage.Input += int64(number(usage["input_tokens"]))
	p.session.Usage.Output += int64(number(usage["output_tokens"]))
	p.session.Usage.CachedInput += int64(number(usage["cached_input_tokens"]))
	p.session.Usage.CacheWrite += int64(number(usage["cache_write_input_tokens"]))
	p.session.Usage.Reasoning += int64(number(usage["reasoning_output_tokens"]))
	p.session.Usage.Basis = "summed_usage"
}

// Selecting another Turn closes an unfinished predecessor without guessing
// its outcome. A following task_started can supply the boundary timestamp
// when the preceding turn_context did not include one.
func (p *CodexParser) selectTurn(id string, at time.Time) (closed string) {
	if id == "" {
		return ""
	}
	if id != p.currentTurn {
		p.boundaryTurn, p.boundaryFor = "", ""
		if index, ok := p.turns[p.currentTurn]; ok {
			previous := &p.session.Turns[index]
			if previous.Status == "" || previous.Status == "running" {
				previous.Status, previous.EndedAt = "unknown", at
				closed = previous.ID
				if at.IsZero() {
					p.boundaryTurn, p.boundaryFor = previous.ID, id
				}
			}
		}
		p.currentTurn = id
	}
	if p.boundaryFor == id && !at.IsZero() {
		if index, ok := p.turns[p.boundaryTurn]; ok {
			previous := &p.session.Turns[index]
			if previous.Status == "unknown" && previous.EndedAt.IsZero() {
				previous.EndedAt = at
			}
		}
		p.boundaryTurn, p.boundaryFor = "", ""
	}
	return closed
}

func (p *CodexParser) updateTurn(payload record, status string, at time.Time) {
	id := first(str(payload["turn_id"]), p.currentTurn)
	if id == "" {
		return
	}
	index, ok := p.turns[id]
	if !ok {
		p.turns[id] = len(p.session.Turns)
		p.session.Turns = append(p.session.Turns, model.Turn{ID: id})
		index = len(p.session.Turns) - 1
	}
	turn := &p.session.Turns[index]
	previousStatus := turn.Status
	turn.RootID = first(str(payload["root_turn_id"]), turn.RootID, id)
	turn.Model = first(str(payload["model"]), turn.Model)
	turn.CWD = first(str(payload["cwd"]), turn.CWD, p.session.CWD)
	if status != "" {
		turn.Status = status
	}
	if ts := parseTime(str(payload["started_at"])); !ts.IsZero() && turn.StartedAt.IsZero() {
		turn.StartedAt = ts
	} else if status == "running" && turn.StartedAt.IsZero() {
		turn.StartedAt = at
	}
	if ended := parseTime(str(payload["completed_at"])); !ended.IsZero() {
		turn.EndedAt = ended
	} else if (status == "aborted" || status == "completed") && (turn.EndedAt.IsZero() || previousStatus == "unknown") {
		ended := parseTime(str(payload["timestamp"]))
		if ended.IsZero() {
			ended = at
		}
		if !ended.IsZero() {
			turn.EndedAt = ended
		}
	}
}

func (p *CodexParser) Session() (model.Session, error) {
	if p.hasPosition {
		position := p.position
		p.session.Position = &position
	}
	if p.cursor == nil {
		p.cursor = correlate.NewCursorWithInterpreter(p.interpretOutcome)
	}
	input := p.session
	// turn_context mutates earlier turns in place. Published snapshots must
	// retain the old metadata so input-change checks can invalidate analysis.
	input.Turns = append([]model.Turn(nil), p.session.Turns...)
	input.Coverage.UnknownTypes = append([]string(nil), p.session.Coverage.UnknownTypes...)
	view := p.cursor.Apply(input)
	p.refineProcessCalls()
	if len(p.completions) > 0 {
		for _, completion := range p.completions {
			p.cursor.RefineCall(completion.callID, completion.outcome, completion.output, completion.line, completion.source)
		}
		p.completions = nil
		view = p.cursor.Apply(input)
	}
	p.changed = p.cursor.TakeChanges()
	if view.Agent == "" {
		return view, fmt.Errorf("unrecognized session format: %s", p.session.Path)
	}
	return view, nil
}

// TakeChanges returns events appended or updated since the previous take.
func (p *CodexParser) TakeChanges() []model.Event {
	out := p.changed
	p.changed = nil
	return out
}

func (p *CodexParser) decode(rec record, line uint64) (string, []model.Event) {
	topType := str(rec["type"])
	ts := parseTime(str(rec["timestamp"]))
	switch topType {
	case "session_meta":
		payload := object(rec["payload"])
		p.session.Agent = "codex"
		p.session.ID = first(str(payload["session_id"]), str(payload["id"]), p.session.ID)
		p.session.CWD = str(payload["cwd"])
		p.session.Version = str(payload["cli_version"])
		return "codex", nil
	case "turn_context", "world_state":
		if topType == "turn_context" {
			p.session.CWD = first(str(object(rec["payload"])["cwd"]), p.session.CWD)
		} else {
			p.session.Coverage.Ignored++
		}
		return "codex", nil
	case "token_usage_record":
		return "codex", nil
	case "compacted":
		payload := object(rec["payload"])
		event := p.event(line, ts, str(payload["turn_id"]), model.Lifecycle, "compacted", "compacted", "compacted", nil)
		return "codex", []model.Event{event}
	case "response_item":
		return "codex", p.decodeResponseItem(object(rec["payload"]), line, ts)
	case "event_msg":
		return "codex", p.decodeEventMsg(object(rec["payload"]), line, ts)
	default:
		if topType == "" {
			topType = "unknown"
		}
		p.noteUnknown(topType)
		return "", nil
	}
}

func (p *CodexParser) decodeEventMsg(payload record, line uint64, ts time.Time) []model.Event {
	switch str(payload["type"]) {
	case "task_started", "task_complete", "turn_aborted":
		event := p.event(line, ts, str(payload["turn_id"]), model.Lifecycle, "event_msg/"+str(payload["type"]), str(payload["type"]), str(payload["type"]), nil)
		return []model.Event{event}
	case "token_count", "thread_settings_applied":
		// token_count repeats thread_token_usage. thread_settings_applied carries
		// configuration, not a timeline action. Both were observed in Codex 0.164.0.
		p.session.Coverage.Ignored++
		return nil
	case "item_completed":
		return p.decodeCompletedItem(payload, line, ts)
	default:
		name := str(payload["type"])
		if name == "" {
			name = "event_msg"
		}
		p.noteUnknown("event_msg/" + name)
		return nil
	}
}

func (p *CodexParser) decodeCompletedItem(payload record, line uint64, ts time.Time) []model.Event {
	item := object(payload["item"])
	kind := str(item["type"])
	id := str(item["id"])
	turn := str(payload["turn_id"])
	switch kind {
	case "Reasoning":
		// Codex 0.164.0 emits this before response_item/reasoning with the same id.
		// The response item carries the display summary. raw_content is never read.
		p.session.Coverage.Ignored++
		return nil
	case "UserMessage":
		if p.duplicateID(id) {
			p.session.Coverage.Ignored++
			return nil
		}
		text := contentText(item["content"])
		if p.textSeen(text) {
			p.session.Coverage.Ignored++
			return nil
		}
		p.markText(text)
		return []model.Event{p.message("user", text, line, ts, "item_completed/UserMessage", turn)}
	case "AgentMessage":
		// Plain agent messages are followed by response_item assistant messages
		// that carry phase. Only the question records have no twin.
		if len(bytes.TrimSpace(item["questions"])) == 0 || bytes.Equal(bytes.TrimSpace(item["questions"]), []byte("null")) {
			p.session.Coverage.Ignored++
			return nil
		}
		text := contentText(item["content"])
		if strings.TrimSpace(text) == "" {
			text = "agent questions"
		}
		return []model.Event{p.message("assistant", text, line, ts, "item_completed/AgentMessage:questions", turn)}
	case "CommandExecution":
		return []model.Event{p.commandEvent(item, line, ts, turn)}
	case "FileChange":
		return []model.Event{p.fileChangeEvent(item, line, ts, turn)}
	case "ImageView":
		path := str(item["path"])
		tool := &model.ToolOperation{Name: "image_view", State: model.Unknown, StateEvidence: "image view record"}
		if path != "" {
			tool.Paths = []model.PathTouch{{Path: path, Direction: model.PathRead}}
			tool.Input = path
		}
		event := p.event(line, ts, turn, model.ToolEvent, "item_completed/ImageView", "image", "", tool)
		return []model.Event{event}
	case "SubAgentActivity":
		event := p.event(line, ts, turn, model.Lifecycle, "item_completed/SubAgentActivity", "subagent", "subagent activity", nil)
		return []model.Event{event}
	case "CollabAgentToolCall":
		tool := &model.ToolOperation{Name: first(str(item["tool"]), "collab"), State: model.Unknown, StateEvidence: str(item["status"])}
		event := p.event(line, ts, turn, model.ToolEvent, "item_completed/CollabAgentToolCall", "collab", "", tool)
		return []model.Event{event}
	case "ContextCompaction":
		event := p.event(line, ts, turn, model.Lifecycle, "item_completed/ContextCompaction", "compacted", "compacted", nil)
		return []model.Event{event}
	case "Extension":
		return []model.Event{p.extensionEvent(item, line, ts, turn)}
	default:
		if kind == "" {
			kind = "item"
		}
		p.noteUnknown("item_completed/" + kind)
		return nil
	}
}

func (p *CodexParser) extensionEvent(item record, line uint64, ts time.Time, turn string) model.Event {
	name := first(str(item["kind"]), "extension")
	state, evidence := model.Unknown, "extension result does not include an execution status"
	if len(item["failure"]) > 0 && !bytes.Equal(bytes.TrimSpace(item["failure"]), []byte("null")) {
		state, evidence = model.Failed, "extension record includes a failure"
	}
	switch strings.ToLower(str(item["status"])) {
	case "failed", "error":
		state, evidence = model.Failed, "extension status "+str(item["status"])
	case "succeeded", "success":
		state, evidence = model.Succeeded, "extension status "+str(item["status"])
	case "completed":
		evidence = "extension status completed; outcome unknown"
	}
	tool := &model.ToolOperation{
		CallID: str(item["id"]), Name: name, Input: extensionInput(item), Output: extensionOutput(item),
		State: state, StateEvidence: evidence,
	}
	return p.event(line, ts, turn, model.ToolEvent, "item_completed/Extension", "extension", "", tool)
}

func extensionInput(item record) string {
	if query := str(item["query"]); query != "" {
		return query
	}
	if action := item["action"]; len(action) > 0 && !bytes.Equal(bytes.TrimSpace(action), []byte("null")) {
		return rawString(action)
	}
	input := record{}
	for _, key := range []string{"revisedPrompt", "transparentBackground"} {
		if value := item[key]; len(value) > 0 {
			input[key] = value
		}
	}
	if len(input) == 0 {
		return ""
	}
	encoded, _ := json.Marshal(input)
	return string(encoded)
}

func extensionOutput(item record) string {
	output := record{}
	for _, key := range []string{"results", "result", "failure"} {
		if value := item[key]; len(value) > 0 && !bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			output[key] = value
		}
	}
	if len(output) == 0 {
		return ""
	}
	encoded, _ := json.Marshal(output)
	return string(encoded)
}

func (p *CodexParser) commandEvent(item record, line uint64, ts time.Time, turn string) model.Event {
	argv := stringList(item["command"])
	code, hasCode := integer(item["exit_code"])
	status := str(item["status"])
	state := model.Unknown
	switch {
	case status == "failed" || (hasCode && code != 0):
		state = model.Failed
	case status == "completed" && hasCode && code == 0:
		state = model.Succeeded
	}
	evidence := "command execution record"
	if hasCode {
		evidence = fmt.Sprintf("exit_code %d; status %s", code, status)
	} else if status != "" {
		evidence = "status " + status
	}
	tool := &model.ToolOperation{
		Name:          "shell",
		Input:         strings.Join(argv, " "),
		Output:        contentText(item["aggregated_output"]),
		State:         state,
		StateEvidence: evidence,
		Paths:         parsedPaths(item["parsed_cmd"]),
	}
	tool.Outcome = unknownOutcome(model.OutcomeExecution)
	tool.Outcome.State, tool.Outcome.Evidence = state, evidence
	if hasCode {
		n := int64(code)
		tool.Outcome.ExitCode = &n
		tool.Outcome.EvidenceKind = model.EvidenceExitCode
	}
	if status == "running" || status == "in_progress" {
		tool.Outcome.Phase = model.PhaseRunning
	} else if state != model.Unknown {
		tool.Outcome.Phase, tool.Outcome.Complete = model.PhaseFinished, true
		if !hasCode {
			tool.Outcome.EvidenceKind = model.EvidenceProtocolError
		}
	}
	event := p.event(line, ts, turn, model.ToolEvent, "item_completed/CommandExecution", "command", "", tool)
	pid := str(item["process_id"])
	if pid == "" {
		if n, ok := integer(item["process_id"]); ok {
			pid = fmt.Sprint(n)
		}
	}
	if pid != "" {
		if p.processes == nil {
			p.processes = map[string][]model.Event{}
		}
		p.processes[pid] = append(p.processes[pid], event)
	}
	return event
}

func (p *CodexParser) fileChangeEvent(item record, line uint64, ts time.Time, turn string) model.Event {
	var changes map[string]map[string]json.RawMessage
	_ = json.Unmarshal(item["changes"], &changes)
	paths := make([]model.PathTouch, 0, len(changes))
	for path, meta := range changes {
		direction := model.PathUnknown
		switch str(meta["type"]) {
		case "add", "update":
			direction = model.PathWrite
		case "delete":
			direction = model.PathDelete
		}
		paths = append(paths, model.PathTouch{Path: path, Direction: direction})
	}
	sort.Slice(paths, func(i, j int) bool { return paths[i].Path < paths[j].Path })
	status := str(item["status"])
	state := model.Unknown
	evidence := "file change record; status is not a success signal"
	switch status {
	case "completed":
		state = model.Succeeded
		evidence = "status completed"
	case "failed", "error":
		state = model.Failed
		evidence = "status " + status
	}
	tool := &model.ToolOperation{
		Name:          "file_change",
		State:         state,
		StateEvidence: evidence,
		Paths:         paths,
	}
	tool.Outcome = unknownOutcome(model.OutcomeTool)
	tool.Outcome.State, tool.Outcome.Evidence = state, evidence
	if state != model.Unknown {
		tool.Outcome.Phase, tool.Outcome.Complete = model.PhaseFinished, true
	}
	return p.event(line, ts, turn, model.ToolEvent, "item_completed/FileChange", "file_change", "", tool)
}

func (p *CodexParser) decodeResponseItem(payload record, line uint64, ts time.Time) []model.Event {
	if p.duplicateID(str(payload["id"])) {
		p.session.Coverage.Ignored++
		return nil
	}
	switch str(payload["type"]) {
	case "message":
		role := str(payload["role"])
		recordName := "message"
		if phase := str(payload["phase"]); phase != "" {
			recordName = "message:" + phase
		}
		text := contentText(payload["content"])
		switch role {
		case "user":
			p.markText(text)
			return []model.Event{p.message("user", text, line, ts, recordName, "")}
		case "assistant":
			return []model.Event{p.message("assistant", text, line, ts, recordName, "")}
		case "developer":
			return []model.Event{p.message("developer", text, line, ts, recordName, "")}
		default:
			if role == "" {
				p.session.Coverage.Ignored++
				return nil
			}
			p.noteUnknown("response_item/message/" + role)
			return nil
		}
	case "reasoning":
		var summaries []map[string]json.RawMessage
		_ = json.Unmarshal(payload["summary"], &summaries)
		parts := []string{}
		for _, summary := range summaries {
			if text := str(summary["text"]); text != "" {
				parts = append(parts, text)
			}
		}
		if len(parts) == 0 {
			p.session.Coverage.Ignored++
			return nil
		}
		event := p.event(line, ts, "", model.ReasoningSummary, "response_item/reasoning", "reasoning", strings.Join(parts, " / "), nil)
		return []model.Event{event}
	case "custom_tool_call", "function_call":
		id := first(str(payload["call_id"]), str(payload["id"]))
		state := model.Pending
		status := str(payload["status"])
		// Codex 0.164.0 records function and custom calls as status=completed
		// when the call itself is emitted. That is not a result.
		if status == "failed" || status == "error" {
			state = model.Failed
		}
		tool := &model.ToolOperation{
			CallID:        id,
			Name:          str(payload["name"]),
			Input:         first(rawString(payload["input"]), rawString(payload["arguments"])),
			State:         state,
			StateEvidence: status,
		}
		event := p.event(line, ts, "", model.ToolEvent, "response_item/"+str(payload["type"]), "tool", "", tool)
		return []model.Event{event}
	case "custom_tool_call_output", "function_call_output":
		tool := &model.ToolOperation{
			CallID:        str(payload["call_id"]),
			Output:        contentText(payload["output"]),
			State:         model.Unknown,
			StateEvidence: "tool output record",
		}
		event := p.event(line, ts, "", model.ToolEvent, "response_item/"+str(payload["type"]), "tool_result", "", tool)
		return []model.Event{event}
	case "agent_message":
		return []model.Event{p.message("assistant", contentText(payload["content"]), line, ts, "response_item/agent_message", "")}
	case "additional_tools":
		p.session.Coverage.Ignored++
		return nil
	default:
		name := str(payload["type"])
		if name == "" {
			name = "response_item"
		}
		p.noteUnknown("response_item/" + name)
		return nil
	}
}

func (p *CodexParser) message(role, text string, line uint64, ts time.Time, recordName, turn string) model.Event {
	kind := model.UserMessage
	switch role {
	case "assistant":
		kind = model.AssistantMessage
	case "developer":
		kind = model.SystemMessage
	}
	event := p.event(line, ts, turn, kind, recordName, role+"-0", text, nil)
	return event
}

func (p *CodexParser) event(line uint64, ts time.Time, turn string, kind model.EventType, recordName, suffix, text string, tool *model.ToolOperation) model.Event {
	source := model.SourceReference{Format: "codex", Record: recordName, Line: line}
	if p.sourceRaw != nil {
		source.Offset = p.sourceOffset
		source.Length = int64(len(p.sourceRaw))
		sum := sha256.Sum256(p.sourceRaw)
		copy(source.Digest[:], sum[:16])
	}
	var projection model.ProjectionKind
	if kind == model.ToolEvent {
		if strings.HasPrefix(recordName, "item_completed/") {
			projection = model.ProjectionRuntime
		}
		if strings.HasPrefix(recordName, "response_item/") {
			projection = model.ProjectionRequest
		}
	}
	return model.Event{
		ProjectionKind: projection,
		ID:             eventID(line, suffix),
		SessionID:      p.session.ID,
		TurnID:         turn,
		Agent:          "codex",
		Type:           kind,
		Time:           ts,
		Sequence:       line,
		Text:           text,
		Tool:           tool,
		Source:         source,
	}
}

func (p *CodexParser) duplicateID(id string) bool {
	if id == "" {
		return false
	}
	if _, ok := p.seenID[id]; ok {
		return true
	}
	p.seenID[id] = struct{}{}
	return false
}

func (p *CodexParser) markText(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	p.seenText[textKey(text)] = struct{}{}
}

func (p *CodexParser) textSeen(text string) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}
	_, ok := p.seenText[textKey(text)]
	return ok
}

func textKey(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:8])
}

func (p *CodexParser) noteUnknown(name string) {
	p.session.Coverage.Unknown++
	if _, ok := p.unknownTypes[name]; ok {
		return
	}
	p.unknownTypes[name] = struct{}{}
	p.session.Coverage.UnknownTypes = append(p.session.Coverage.UnknownTypes, name)
	sort.Strings(p.session.Coverage.UnknownTypes)
}

func parsedPaths(raw json.RawMessage) []model.PathTouch {
	var parts []map[string]json.RawMessage
	if json.Unmarshal(raw, &parts) != nil {
		return nil
	}
	var paths []model.PathTouch
	for _, part := range parts {
		path := str(part["path"])
		if path == "" {
			continue
		}
		direction := model.PathUnknown
		switch str(part["type"]) {
		case "read", "search", "list_files":
			direction = model.PathRead
		}
		paths = append(paths, model.PathTouch{Path: path, Direction: direction})
	}
	return paths
}

func contentText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var blocks []map[string]json.RawMessage
	if json.Unmarshal(raw, &blocks) == nil {
		parts := []string{}
		for _, block := range blocks {
			if text := str(block["text"]); text != "" {
				parts = append(parts, text)
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, "\n")
		}
	}
	return string(raw)
}

func integer(raw json.RawMessage) (int, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return 0, false
	}
	var n float64
	if json.Unmarshal(trimmed, &n) != nil {
		return 0, false
	}
	return int(n), true
}

func usageFrom(raw record, basis string) model.Usage {
	return model.Usage{
		Input:       int64(number(raw["input_tokens"])),
		Output:      int64(number(raw["output_tokens"])),
		CachedInput: int64(number(raw["cached_input_tokens"])),
		CacheWrite:  int64(number(raw["cache_write_input_tokens"])),
		Reasoning:   int64(number(raw["reasoning_output_tokens"])),
		Basis:       basis,
	}
}

func stringList(raw json.RawMessage) []string {
	var out []string
	if json.Unmarshal(raw, &out) == nil {
		return out
	}
	if text := str(raw); text != "" {
		return []string{text}
	}
	return nil
}

func eventID(line uint64, suffix string) string { return fmt.Sprintf("%d:%s", line, suffix) }

// Parser is retained as a source-compatible alias for the historical Codex parser name.
type Parser = CodexParser

// NewParser is retained for callers that used the original Codex-only constructor.
func NewParser(path string) *CodexParser { return NewCodexParser(path) }
