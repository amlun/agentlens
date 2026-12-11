package adapter

import (
	"encoding/json"
	"strconv"
	"strings"
	"unicode"

	"github.com/amlun/agentlens/internal/model"
)

// Only namespaces that Codex actually uses for these built-ins are aliases.
func codexToolName(name string) string {
	name = strings.ToLower(name)
	for _, prefix := range []string{"functions.", "tools."} {
		if strings.HasPrefix(name, prefix) {
			return strings.TrimPrefix(name, prefix)
		}
	}
	return name
}

// Scan argument syntax, skipping strings and comments. A command that prints
// "require_escalated" is not an authorization request. This is not JS execution.
func permissionRequested(input string) bool {
	for i := 0; i < len(input); {
		if strings.HasPrefix(input[i:], "//") {
			if n := strings.IndexByte(input[i:], '\n'); n >= 0 {
				i += n + 1
				continue
			}
			break
		}
		if strings.HasPrefix(input[i:], "/*") {
			if n := strings.Index(input[i+2:], "*/"); n >= 0 {
				i += n + 4
				continue
			}
			break
		}
		start := i
		var key string
		if input[i] == '"' || input[i] == '\'' || input[i] == '`' {
			key, i = quotedToken(input, i)
		} else if unicode.IsLetter(rune(input[i])) || input[i] == '_' {
			i++
			for i < len(input) && (unicode.IsLetter(rune(input[i])) || unicode.IsDigit(rune(input[i])) || input[i] == '_') {
				i++
			}
			key = input[start:i]
		} else {
			i++
			continue
		}
		if key != "sandbox_permissions" {
			continue
		}
		j := i
		for j < len(input) && unicode.IsSpace(rune(input[j])) {
			j++
		}
		if j >= len(input) || input[j] != ':' {
			continue
		}
		j++
		for j < len(input) && unicode.IsSpace(rune(input[j])) {
			j++
		}
		if j < len(input) && (input[j] == '"' || input[j] == '\'') {
			value, _ := quotedToken(input, j)
			if value == "require_escalated" {
				return true
			}
		}
	}
	return false
}

func quotedToken(input string, start int) (string, int) {
	quote := input[start]
	i := start + 1
	for i < len(input) {
		if input[i] == '\\' {
			i += 2
			continue
		}
		if input[i] == quote {
			raw := input[start+1 : i]
			if quote == '"' {
				if value, err := strconv.Unquote(input[start : i+1]); err == nil {
					return value, i + 1
				}
			}
			return raw, i + 1
		}
		i++
	}
	return "", len(input)
}

func patchOutcome(output string) *model.ToolOutcome {
	var value map[string]any
	if json.Unmarshal([]byte(output), &value) == nil && value != nil {
		if explicitToolFailure(value) {
			return toolResult(model.Failed, "patch rejected")
		}
		if len(value) == 0 || value["ok"] == true || value["result"] == "success" {
			return toolResult(model.Succeeded, "patch completed")
		}
	}
	if strings.HasPrefix(output, "Success. Updated the following files:") {
		return toolResult(model.Succeeded, "patch completed")
	}
	return unknownOutcome(model.OutcomeTool)
}

func toolResult(state model.OperationState, evidence string) *model.ToolOutcome {
	return &model.ToolOutcome{Kind: model.OutcomeTool, Phase: model.PhaseFinished, State: state, Complete: true, EvidenceKind: model.EvidenceToolResult, Evidence: evidence}
}

// Script completion is a tool-level fact. Its child process aggregate remains
// separate, so an empty apply_patch result or a side-channel chunk cannot turn
// into a passed command or erase a known process failure.
func codexScriptOutcome(output string, approval bool) *model.ToolOutcome {
	first, _, _ := strings.Cut(strings.TrimSpace(output), "\n")
	first = strings.TrimSuffix(strings.TrimSpace(first), "\r")
	execution, observed := decodeCodexExecution(output, approval)
	if first == "Script completed" {
		out := toolResult(model.Succeeded, "script completed")
		if observed {
			out.Execution = execution
			if execution.SuccessfulExecution() {
				out.Evidence = execution.Evidence
			}
		}
		if execution.State == model.Failed {
			out.State = model.Failed
			out.Evidence = execution.Evidence
		}
		return out
	}
	if strings.HasPrefix(first, "Script running with cell ID ") {
		out := unknownOutcome(model.OutcomeTool)
		out.Phase = model.PhaseRunning
		out.Evidence = "script running"
		if observed {
			out.Execution = execution
		}
		if execution.State == model.Failed {
			out.State = model.Failed
			out.Evidence = execution.Evidence
		}
		return out
	}
	if strings.HasPrefix(first, "Script error:") || scriptFailed(output) {
		out := toolResult(model.Failed, "script error")
		if scriptFailed(output) {
			out.Evidence = "script failed"
		}
		out.EvidenceKind = model.EvidenceProtocolError
		return out
	}
	if approval && rejectedApprovalLine(output) {
		return &model.ToolOutcome{Kind: model.OutcomeAuthorization, Phase: model.PhaseFinished, State: model.Failed, Complete: true, EvidenceKind: model.EvidenceApproval, Evidence: "用户已拒绝"}
	}
	// A documented tool result, not a process exit status.
	var value map[string]any
	if json.Unmarshal([]byte(output), &value) == nil && value != nil {
		if explicitToolFailure(value) {
			return toolResult(model.Failed, "tool result failed")
		}
		if value["ok"] == true && value["result"] == "success" {
			return toolResult(model.Succeeded, "tool result success")
		}
	}
	if observed {
		return execution
	}
	return unknownOutcome(model.OutcomeTool)
}

func explicitToolFailure(value map[string]any) bool {
	if ok, isBool := value["ok"].(bool); isBool && !ok {
		return true
	}
	if status, ok := value["status"].(string); ok {
		switch strings.ToLower(status) {
		case "failed", "error", "rejected", "cancelled", "canceled":
			return true
		}
	}
	if err, present := value["error"]; present && err != nil && err != "" {
		return true
	}
	return false
}
