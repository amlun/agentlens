package adapter

import (
	"encoding/json"
	"strings"

	"github.com/amlun/agentlens/internal/model"
)

type pendingScript struct {
	callID   string
	result   model.OutcomeEvidence
	output   string
	outcome  *model.ToolOutcome
	approval bool
}
type scriptCompletion struct {
	callID  string
	outcome *model.ToolOutcome
	output  string
	line    uint64
	source  model.SourceReference
}

func scriptCell(output string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(output), "\n")
	const prefix = "Script running with cell ID "
	if strings.HasPrefix(first, prefix) {
		return strings.TrimSpace(strings.TrimPrefix(first, prefix))
	}
	return ""
}

func (p *CodexParser) interpretOutcome(call, result model.Event) *model.ToolOutcome {
	outcome := p.processOutcome(call, result)
	name := codexToolName(call.Tool.Name)
	if name != "exec" && name != "wait" {
		return outcome
	}
	if cell := scriptCell(result.Tool.Output); cell != "" {
		if p.cells == nil {
			p.cells = map[string][]pendingScript{}
		}
		p.cells[cell] = append(p.cells[cell], pendingScript{callID: call.Tool.CallID, result: model.EvidenceFor(result), output: result.Tool.Output, outcome: outcome.Clone(), approval: permissionRequested(call.Tool.Input)})
	}
	if name == "wait" && outcome.Kind == model.OutcomeTool && outcome.Phase == model.PhaseFinished {
		var args struct {
			CellID json.RawMessage `json:"cell_id"`
		}
		if json.Unmarshal([]byte(call.Tool.Input), &args) != nil {
			return outcome
		}
		var cell string
		if json.Unmarshal(args.CellID, &cell) != nil {
			var n json.Number
			if json.Unmarshal(args.CellID, &n) == nil {
				cell = string(n)
			}
		}
		pendingCalls := p.cells[cell]
		if len(pendingCalls) > 0 {
			parts := make([]string, 0, len(pendingCalls)+1)
			var refs []model.OutcomeEvidence
			approval := false
			for _, pending := range pendingCalls {
				parts = append(parts, scriptBody(pending.output))
				refs = append(refs, pending.result)
				approval = approval || pending.approval
			}
			parts = append(parts, scriptBody(result.Tool.Output))
			combined := "Script completed\n" + strings.Join(parts, "\n")
			completed := codexScriptOutcome(combined, approval)
			// Resolve the combined process aggregate with the original sighting
			// bounds, so a wait completion cannot discard a runtime exit.
			for _, pending := range pendingCalls {
				if tracked := p.processCalls[pending.callID]; tracked != nil {
					tool := *tracked.result.Tool
					tool.Output = combined
					tracked.result.Tool = &tool
					completed = p.correlatedOutcome(tracked)
					tracked.last = completed.Clone()
				}
			}
			// Parsing a later opaque chunk cannot erase a previously observed failure.
			preserveFailure := func(previous *model.ToolOutcome) {
				if previous.State == model.Failed {
					completed.State = model.Failed
					completed.Evidence = previous.Evidence
					if previous.Execution != nil && previous.Execution.State == model.Failed {
						completed.Execution = previous.Execution.Clone()
					}
				}
			}
			for _, pending := range pendingCalls {
				preserveFailure(pending.outcome)
			}
			preserveFailure(outcome)
			completed.EvidenceRefs = append(refs, model.EvidenceFor(call), model.EvidenceFor(result))
			for _, pending := range pendingCalls {
				p.completions = append(p.completions, scriptCompletion{callID: pending.callID, outcome: completed, output: combined, line: result.Source.Line, source: result.Source})
			}
		}
		delete(p.cells, cell)
	}
	return outcome
}

func scriptBody(output string) string {
	_, body, _ := strings.Cut(strings.TrimSpace(output), "\n")
	for {
		body = strings.TrimSpace(body)
		line, rest, _ := strings.Cut(body, "\n")
		line = strings.TrimSpace(line)
		if line == "Output:" || (strings.HasPrefix(line, "Wall time ") && strings.HasSuffix(line, " seconds")) {
			body = rest
			continue
		}
		return body
	}
}
