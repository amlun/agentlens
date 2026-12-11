package adapter

import (
	"encoding/json"
	"reflect"
	"strings"

	"github.com/amlun/agentlens/internal/model"
)

// A sighting belongs to the first subsequent runtime record, never a completed
// earlier reuse of the same PID. Overlapping runtime records are ambiguous.
type processCall struct {
	call, result model.Event
	starts       map[string]uint64
	last         *model.ToolOutcome
}

func (p *CodexParser) processOutcome(call, result model.Event) *model.ToolOutcome {
	base := codexResultOutcome(call, result)
	switch codexToolName(call.Tool.Name) {
	case "exec", "wait", "exec_command", "write_stdin", "shell", "shell_command", "local_shell", "bash", "zsh", "sh", "run_command", "run_terminal_cmd":
	default:
		return base
	}
	if p.processCalls == nil {
		p.processCalls = map[string]*processCall{}
		p.processStarts = map[string]uint64{}
	}
	tracked := &processCall{call: call, result: result, starts: map[string]uint64{}}
	remember := func(id string) *model.ToolOutcome {
		start := p.processStarts[id]
		// A new sighting after a completed runtime record starts a new PID lifetime.
		for _, runtime := range p.processes[id] {
			if runtime.Source.Line >= start && runtime.Source.Line < call.Source.Line && runtime.Tool.Outcome.Complete {
				start = 0
			}
		}
		if codexToolName(call.Tool.Name) == "write_stdin" && p.processStarts[id] != 0 {
			start = p.processStarts[id]
		}
		if start == 0 {
			start = call.Source.Line
			p.processStarts[id] = start
		}
		tracked.starts[id] = start
		return nil
	}
	// Walk only documented execution envelopes; command output remains opaque.
	decodeCodexExecutionWithRuntime(result.Tool.Output, false, remember)
	output := strings.TrimSpace(result.Tool.Output)
	if strings.HasPrefix(output, "Process running with session ID ") {
		id, _, _ := strings.Cut(strings.TrimPrefix(output, "Process running with session ID "), "\n")
		remember(strings.TrimSpace(id))
	}
	if codexToolName(call.Tool.Name) == "write_stdin" {
		var args map[string]any
		d := json.NewDecoder(strings.NewReader(call.Tool.Input))
		d.UseNumber()
		if d.Decode(&args) == nil {
			if id := sessionID(args); id != "" {
				remember(id)
			}
		}
	}
	if len(tracked.starts) == 0 {
		return base
	}
	p.processCalls[call.Tool.CallID] = tracked
	out := p.correlatedOutcome(tracked)
	tracked.last = out.Clone()
	return out
}

func (p *CodexParser) correlatedOutcome(c *processCall) *model.ToolOutcome {
	base := codexResultOutcome(c.call, c.result)
	resolve := func(id string) *model.ToolOutcome {
		var match *model.ToolOutcome
		for _, runtime := range p.processes[id] {
			if runtime.Source.Line < c.starts[id] {
				continue
			}
			// Bound this lifetime by the next output sighting after its completion.
			end := uint64(0)
			for _, other := range p.processCalls {
				if next := other.starts[id]; next > c.starts[id] && (end == 0 || next < end) {
					end = next
				}
			}
			if end != 0 && runtime.Source.Line >= end {
				continue
			}
			if match != nil {
				return nil
			}
			match = runtime.Tool.Outcome.Clone()
			match.EvidenceRefs = append(match.EvidenceRefs, model.EvidenceFor(runtime))
		}
		return match
	}
	execution, observed := decodeCodexExecutionWithRuntime(c.result.Tool.Output, permissionRequested(c.call.Tool.Input), resolve)
	// Polls and truncated/text-only results may carry the identity only in input.
	if len(c.starts) == 1 && (!observed || strings.HasPrefix(strings.TrimSpace(c.result.Tool.Output), "Process running with session ID ")) && execution.ExitCode == nil && !scriptFailed(c.result.Tool.Output) && !strings.HasPrefix(strings.TrimSpace(c.result.Tool.Output), "Script error:") {
		for id := range c.starts {
			if runtime := resolve(id); runtime != nil && runtime.Complete {
				if !observed || execution.State != model.Failed {
					execution = runtime.Clone()
					observed = true
				}
			}
		}
	}
	// A poll error describes this invocation, not the lifetime of its process.
	pollText := strings.TrimSpace(c.result.Tool.Output)
	if strings.HasPrefix(pollText, "Script completed\n") {
		pollText = scriptBody(pollText)
	}
	pollText = strings.TrimPrefix(pollText, "Error: ")
	pollText = strings.TrimPrefix(pollText, "error: ")
	if strings.HasPrefix(pollText, "Unknown process id") {
		failed := toolResult(model.Failed, "Unknown process id")
		failed.EvidenceKind = model.EvidenceProtocolError
		return failed
	}
	if base.Kind == model.OutcomeAuthorization {
		return base
	}
	if base.Kind != model.OutcomeTool {
		return execution
	}
	if observed {
		base.Execution = execution
		if execution.State == model.Failed {
			base.State = model.Failed
			base.Evidence = execution.Evidence
		}
	}
	return base
}

func (p *CodexParser) refineProcessCalls() {
	for _, c := range p.processCalls {
		outcome := p.correlatedOutcome(c)
		if reflect.DeepEqual(c.last, outcome) {
			continue
		}
		c.last = outcome.Clone()
		if outcome.Phase != model.PhaseFinished {
			continue
		}
		p.completions = append(p.completions, scriptCompletion{callID: c.call.Tool.CallID, outcome: outcome, output: c.result.Tool.Output, line: c.result.Source.Line, source: c.result.Source})
	}
}
