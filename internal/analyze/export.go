package analyze

import "github.com/amlun/agentlens/internal/model"

// The helpers below expose the command and path parsing that already drives the
// digest and signals, so packages such as guardrails judge a tool call with the
// exact same tokenizer instead of a second, drifting implementation.

// CommandOf returns the shell command of a tool call with any `bash -lc`
// wrapper removed, or "" when the tool is not a shell tool or is unparseable.
func CommandOf(tool *model.ToolOperation) string { return commandOf(tool) }

// IsShellTool reports whether name is one of the recognized shell tool names.
func IsShellTool(name string) bool { return isShellName(name) }

// CommandSegments splits a shell line into simple commands (on && || ; | & and
// newlines, honouring quotes) and strips env assignments and transparent
// wrappers such as sudo or npx from the front of each. Empty segments are
// dropped.
func CommandSegments(command string) [][]string {
	var out [][]string
	for _, seg := range splitCommand(command) {
		if tokens := head(seg.tokens); len(tokens) > 0 {
			out = append(out, tokens)
		}
	}
	return out
}

// TouchesOf returns the deduplicated path touches of one tool call: parsed
// touches first, structured JSON path keys only when none were parsed.
func TouchesOf(tool *model.ToolOperation) []model.PathTouch {
	if tool == nil {
		return nil
	}
	return touchesOf(tool)
}

// EventPaths returns every structured path argument and shell path token of a
// tool event. It never reads free-form content bodies, so a file whose text
// merely mentions "secret" does not match.
func EventPaths(event model.Event) []string {
	if event.Tool == nil {
		return nil
	}
	return allPaths(event)
}

// RecoveryKey is the normalized identity of a tool call used to decide that two
// calls are "the same command". It is "" for an unparseable call.
func RecoveryKey(tool *model.ToolOperation) string {
	if tool == nil {
		return ""
	}
	return recoveryKey(tool)
}

// DisplayCommand is the human-readable command of a tool call.
func DisplayCommand(tool *model.ToolOperation) string {
	if tool == nil {
		return ""
	}
	return displayCommand(tool)
}
