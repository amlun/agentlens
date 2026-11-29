package adapter

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/amlun/agentlens/internal/model"
)

// Interpret only the Claude Code tool_result envelope and toolUseResult.
// Command stdout and arbitrary MCP result JSON never supply process status.
func claudeOutcome(call claudeCall, block, meta record) *model.ToolOutcome {
	out := toolResult(model.Succeeded, "Claude Code tool_result")
	if call.name == "AskUserQuestion" {
		out.Kind = model.OutcomeInteraction
	}
	if claudeBool(block["is_error"]) {
		out.State, out.Evidence = model.Failed, "Claude Code tool_result is_error=true"
	}
	if call.name != "Bash" {
		if value, ok := meta["success"]; ok && string(value) == "false" {
			out.State, out.Evidence = model.Failed, "Claude Code toolUseResult success=false"
		}
		return out
	}
	out.Kind = model.OutcomeExecution
	if out.State == model.Failed {
		return out
	}
	if claudeBool(meta["interrupted"]) {
		out.State, out.Evidence = model.Failed, "Claude Code Bash interrupted"
		return out
	}
	for _, key := range []string{"exitCode", "exit_code"} {
		var code int64
		if raw, ok := meta[key]; ok && string(raw) != "null" && json.Unmarshal(raw, &code) == nil {
			out.ExitCode = &code
			out.EvidenceKind, out.Evidence = model.EvidenceExitCode, fmt.Sprintf("exit_code %d", code)
			if code != 0 {
				out.State = model.Failed
			}
			return out
		}
	}
	if call.background || meta["backgroundTaskId"] != nil || meta["shellId"] != nil || str(meta["status"]) == "running" || str(meta["status"]) == "in_progress" {
		out.State, out.Phase, out.Complete, out.Evidence = model.Unknown, model.PhaseRunning, false, "Claude Code Bash running in background"
		return out
	}
	// Foreground Bash emits an explicit boolean is_error. A generic result
	// without that marker is not sufficient proof of successful execution.
	if !bytes.Equal(bytes.TrimSpace(block["is_error"]), []byte("false")) {
		return unknownOutcome(model.OutcomeExecution)
	}
	out.Evidence = "Claude Code Bash tool_result is_error=false"
	return out
}
