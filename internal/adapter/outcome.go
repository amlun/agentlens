package adapter

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/amlun/agentlens/internal/model"
)

func unknownOutcome(kind model.OutcomeKind) *model.ToolOutcome {
	return &model.ToolOutcome{Kind: kind, Phase: model.PhaseUnknown, State: model.Unknown, EvidenceKind: model.EvidenceToolResult, Evidence: "tool output record"}
}

// Codex-specific protocols stay here. A new provider supplies its own decoder;
// an unknown tool never inherits process or approval semantics from its JSON.
func codexResultOutcome(call, result model.Event) *model.ToolOutcome {
	name := codexToolName(call.Tool.Name)
	output := strings.TrimSpace(result.Tool.Output)
	if name == "request_user_input" || name == "request_user_input_async" {
		var value struct {
			Accepted *bool `json:"accepted"`
		}
		if json.Unmarshal([]byte(output), &value) == nil && value.Accepted != nil {
			state, evidence := model.Succeeded, "accepted"
			if !*value.Accepted {
				state, evidence = model.Failed, "用户已拒绝"
			}
			return &model.ToolOutcome{Kind: model.OutcomeInteraction, Phase: model.PhaseFinished, State: state, Complete: true, EvidenceKind: model.EvidenceToolResult, Evidence: evidence}
		}
		return unknownOutcome(model.OutcomeInteraction)
	}
	switch name {
	case "exec", "wait":
		return codexScriptOutcome(output, permissionRequested(call.Tool.Input))
	case "apply_patch":
		return patchOutcome(output)
	case "exec_command", "write_stdin", "shell", "shell_command", "local_shell", "bash", "zsh", "sh", "run_command", "run_terminal_cmd":
	default:
		return unknownOutcome(model.OutcomeTool)
	}
	if permissionRequested(call.Tool.Input) {
		var accepted struct {
			Accepted *bool `json:"accepted"`
		}
		if json.Unmarshal([]byte(output), &accepted) == nil && accepted.Accepted != nil {
			outcome := unknownOutcome(model.OutcomeAuthorization)
			outcome.EvidenceKind = model.EvidenceApproval
			if *accepted.Accepted {
				outcome.Phase = model.PhaseAccepted
				outcome.Evidence = "用户已允许"
			} else {
				outcome.Phase = model.PhaseFinished
				outcome.State = model.Failed
				outcome.Complete = true
				outcome.Evidence = "用户已拒绝"
			}
			return outcome
		}
		if rejectedApprovalLine(output) {
			return &model.ToolOutcome{Kind: model.OutcomeAuthorization, Phase: model.PhaseFinished, State: model.Failed, Complete: true, EvidenceKind: model.EvidenceApproval, Evidence: "用户已拒绝"}
		}
	}
	return codexExecutionOutcome(output, permissionRequested(call.Tool.Input))
}

func rejectedApprovalLine(line string) bool {
	line = strings.ToLower(strings.TrimSpace(line))
	line = strings.TrimPrefix(line, "error: ")
	for _, prefix := range []string{"aborted by user", "request denied", "rejected by user", "user denied", "user rejected", "reject command", "denied the approval"} {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}

// Only documented envelope fields are interpreted. In particular, output,
// stdout, stderr, arbitrary data, and an allSettled promise's fulfilled status
// never prove execution success.
type executionSummary struct {
	codeSeen    bool
	processSeen bool
	incomplete  bool
	running     bool
	failure     string
	failureCode *int64
	pending     map[string]bool
	finished    map[string]bool
	resolve     func(string) *model.ToolOutcome
	refs        []model.OutcomeEvidence
}

func (s *executionSummary) fail(evidence string) {
	if s.failure == "" {
		s.failure = evidence
	}
}

func (s *executionSummary) inspect(value any) {
	switch v := value.(type) {
	case []any:
		// Catalogs and other metadata arrays are not execution aggregates.
		// Once an array contains execution records, inspect every child so
		// unknown nonempty siblings still prevent aggregate success.
		if !hasExecutionRecord(v) {
			return
		}
		for _, child := range v {
			s.inspect(child)
		}
	case map[string]any:
		if len(v) == 0 {
			return
		}
		if id := sessionID(v); id != "" && s.resolve != nil {
			runtime := s.resolve(id)
			if _, ok := v["exit_code"]; !ok || v["exit_code"] == nil {
				if runtime != nil {
					s.refs = append(s.refs, runtime.EvidenceRefs...)
					if runtime.Complete {
						v["status"] = "completed"
						if runtime.State == model.Failed {
							v["status"] = "failed"
						}
					}
					if runtime.ExitCode != nil {
						v["exit_code"] = json.Number(strconv.FormatInt(*runtime.ExitCode, 10))
					} else if runtime.State == model.Failed {
						v["status"] = "failed"
					}
				}
			}
		}
		status, _ := v["status"].(string)
		status = strings.ToLower(status)
		switch status {
		case "rejected", "failed", "error", "cancelled", "canceled":
			s.fail("result " + status)
		}
		if ok, isBool := v["ok"].(bool); isBool && !ok {
			s.fail("result ok=false")
		}
		unfinished := status == "running" || status == "in_progress" || status == "pending"
		if unfinished {
			if id := sessionID(v); id != "" {
				s.pending[id] = true
			} else {
				s.running = true
			}
		}
		if code, present := v["exit_code"]; present {
			s.processSeen = true
			if code == nil {
				if id := sessionID(v); id != "" {
					s.pending[id] = true
				} else {
					s.running = true
				}
				return
			}
			n, ok := code.(json.Number)
			if !ok {
				s.incomplete = true
				return
			}
			number, err := n.Int64()
			if err != nil {
				s.incomplete = true
				return
			}
			s.codeSeen = true
			if number != 0 {
				s.fail("exit_code " + strconv.FormatInt(number, 10))
				if s.failureCode == nil {
					s.failureCode = &number
				}
			}
			if id := sessionID(v); id != "" && !unfinished {
				delete(s.pending, id)
				s.finished[id] = true
			}
			return // command output and other business fields stay opaque
		}
		if status == "fulfilled" {
			if child, ok := v["value"]; ok {
				s.inspect(child)
			} else {
				s.incomplete = true
			}
			return
		}
		if status == "rejected" || status == "failed" || status == "error" || status == "cancelled" || status == "canceled" {
			return
		}
		if ok, isBool := v["ok"].(bool); isBool && !ok {
			return
		}
		// The indexed wrapper emitted around Promise.allSettled results.
		if _, indexed := v["i"]; indexed {
			if child, ok := v["result"]; ok {
				s.inspect(child)
				return
			}
		}
		if id := sessionID(v); id != "" {
			s.processSeen = true
			if !s.finished[id] {
				s.pending[id] = true
			}
			return
		}
		s.incomplete = true // Nonempty unknown shapes carry no terminal evidence.
	default:
		s.incomplete = true
	}
}

func hasExecutionRecord(value any) bool {
	switch v := value.(type) {
	case []any:
		for _, child := range v {
			if hasExecutionRecord(child) {
				return true
			}
		}
	case map[string]any:
		for _, key := range []string{"exit_code", "session_id", "process_id", "status", "ok"} {
			if _, present := v[key]; present {
				return true
			}
		}
		if _, indexed := v["i"]; indexed {
			return hasExecutionRecord(v["result"])
		}
	}
	return false
}

func sessionID(v map[string]any) string {
	switch id := v["session_id"].(type) {
	case json.Number:
		return string(id)
	case string:
		return id
	default:
		return ""
	}
}

func codexExecutionOutcome(output string, approvalRequested bool) *model.ToolOutcome {
	out, _ := decodeCodexExecution(output, approvalRequested)
	return out
}

func decodeCodexExecution(output string, approvalRequested bool) (*model.ToolOutcome, bool) {
	return decodeCodexExecutionWithRuntime(output, approvalRequested, nil)
}

func decodeCodexExecutionWithRuntime(output string, approvalRequested bool, resolve func(string) *model.ToolOutcome) (*model.ToolOutcome, bool) {
	out := unknownOutcome(model.OutcomeExecution)
	output = strings.TrimSpace(output)
	if strings.HasPrefix(output, "Script error:") || scriptFailed(output) {
		out.State = model.Failed
		out.Phase = model.PhaseFinished
		out.Complete = true
		out.EvidenceKind = model.EvidenceProtocolError
		out.Evidence = "script error"
		if scriptFailed(output) {
			out.Evidence = "script failed"
		}
		return out, false
	}
	first, body, _ := strings.Cut(output, "\n")
	first = strings.TrimSuffix(first, "\r")
	running := strings.HasPrefix(first, "Script running with cell ID ")
	completed := first == "Script completed"
	if !running && !completed {
		if native := nativeExecutionOutcome(output); native != nil {
			return native, native.EvidenceKind == model.EvidenceExitCode || native.Phase == model.PhaseRunning
		}
		return out, false // bare business JSON is not an execution envelope
	}
	// These headers are metadata, not arbitrary text to scan for embedded JSON.
	for {
		body = strings.TrimSpace(body)
		line, rest, hasLine := strings.Cut(body, "\n")
		line = strings.TrimSpace(line)
		if line == "Output:" || (strings.HasPrefix(line, "Wall time ") && strings.HasSuffix(line, " seconds")) {
			body = rest
			if !hasLine {
				break
			}
			continue
		}
		break
	}
	summary := executionSummary{pending: map[string]bool{}, finished: map[string]bool{}, resolve: resolve}
	if strings.TrimSpace(body) == "" {
		summary.incomplete = true
	}
	for strings.TrimSpace(body) != "" {
		body = strings.TrimSpace(body)
		if approvalRequested && rejectedApprovalLine(body) {
			summary.fail("用户已拒绝")
			break
		}
		decoder := json.NewDecoder(strings.NewReader(body))
		decoder.UseNumber()
		var value any
		if err := decoder.Decode(&value); err != nil {
			summary.incomplete = true
			break
		}
		summary.inspect(value)
		body = body[decoder.InputOffset():]
	}
	out.Complete = (summary.processSeen || summary.failure != "") && !running && !summary.running && !summary.incomplete && len(summary.pending) == 0
	if running || summary.running || len(summary.pending) > 0 {
		out.Phase = model.PhaseRunning
	} else if out.Complete {
		out.Phase = model.PhaseFinished
	}
	if summary.failure != "" {
		out.State = model.Failed
		out.Evidence = summary.failure
		out.EvidenceKind = model.EvidenceProtocolError
		if summary.failureCode != nil {
			out.EvidenceKind = model.EvidenceExitCode
			out.ExitCode = summary.failureCode
			out.Evidence = "exit_code " + strconv.FormatInt(*summary.failureCode, 10)
		}
	} else if summary.codeSeen && out.Complete {
		zero := int64(0)
		out.ExitCode = &zero
		out.State = model.Succeeded
		out.EvidenceKind = model.EvidenceExitCode
		out.Evidence = "exit_code 0"
	}
	if completed && len(summary.pending) > 0 && !summary.running && resolve != nil {
		out.Phase, out.Complete = model.PhaseFinished, true
		if out.State == model.Unknown {
			out.Evidence = "missing process-exit evidence"
		}
	}
	out.EvidenceRefs = append(out.EvidenceRefs, summary.refs...)
	return out, summary.processSeen
}

// Older native shell records put an explicit process exit before Final output.
// Everything in that final output is opaque, including fake Script/JSON text.
func nativeExecutionOutcome(output string) *model.ToolOutcome {
	out := unknownOutcome(model.OutcomeExecution)
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "Final output:" {
			return out
		}
		if strings.HasPrefix(line, "Process running with session ID ") {
			out.Phase = model.PhaseRunning
			return out
		}
		if strings.HasPrefix(line, "Process exited with code ") {
			code, err := strconv.ParseInt(strings.TrimPrefix(line, "Process exited with code "), 10, 64)
			if err != nil {
				return out
			}
			out.ExitCode = &code
			out.Complete = true
			out.Phase = model.PhaseFinished
			out.EvidenceKind = model.EvidenceExitCode
			out.Evidence = "exit_code " + strconv.FormatInt(code, 10)
			out.State = model.Succeeded
			if code != 0 {
				out.State = model.Failed
			}
			return out
		}
		if strings.HasPrefix(line, "Chunk ID:") || strings.HasPrefix(line, "Wall time:") {
			continue
		}
		// Arbitrary leading output isn't a native execution header.
		return nil
	}
	return nil
}

func scriptFailed(output string) bool {
	first, _, _ := strings.Cut(strings.TrimSpace(output), "\n")
	return strings.TrimSpace(first) == "Script failed"
}
