package text

import (
	"fmt"
	"io"
	"strings"

	"github.com/amlun/agentlens/internal/model"
)

func Render(w io.Writer, s model.Session, maxText int) error {
	fmt.Fprintf(w, "Session %s (%s)\n", s.ID, s.Agent)
	if s.Path != "" {
		fmt.Fprintf(w, "Source: %s\n", s.Path)
	}
	if s.CWD != "" {
		fmt.Fprintf(w, "CWD: %s\n", s.CWD)
	}
	if s.Usage.Input+s.Usage.Output+s.Usage.CachedInput+s.Usage.CacheWrite+s.Usage.Reasoning > 0 {
		basis := s.Usage.Basis
		if basis == "" {
			basis = "unspecified"
		}
		fmt.Fprintf(w, "Tokens (%s): input %d, output %d, cached %d, cache-write %d, reasoning %d\n", basis, s.Usage.Input, s.Usage.Output, s.Usage.CachedInput, s.Usage.CacheWrite, s.Usage.Reasoning)
	}
	if s.Coverage.Records > 0 {
		fmt.Fprintf(w, "Coverage: %d records, %d ignored projections, %d unknown\n", s.Coverage.Records, s.Coverage.Ignored, s.Coverage.Unknown)
		if len(s.Coverage.UnknownTypes) > 0 {
			fmt.Fprintf(w, "Unknown records: %s\n", strings.Join(s.Coverage.UnknownTypes, ", "))
		}
	}
	if len(s.Turns) > 0 {
		fmt.Fprintf(w, "Turns: %d\n", len(s.Turns))
		for _, turn := range s.Turns {
			renderTurn(w, s, turn)
		}
	}
	fmt.Fprintf(w, "Events: %d\n", len(s.Events))
	for _, warning := range s.Warnings {
		fmt.Fprintf(w, "Warning: %s\n", warning)
	}
	for _, e := range s.Events {
		renderEvent(w, e, maxText)
	}
	for _, signal := range s.Signals {
		fmt.Fprintf(w, "Signal: %s [%s %s] — %s (%d evidence events: %s)\n", signal.Kind, signal.Level, signal.Rule, signal.Message, len(signal.Evidence), strings.Join(signal.Evidence, ", "))
	}
	return nil
}

func RenderTurn(w io.Writer, s model.Session, turnID string, maxText int) error {
	for _, turn := range s.Turns {
		if turn.ID != turnID {
			continue
		}
		renderTurn(w, s, turn)
		for _, event := range s.Events {
			if event.TurnID == turnID {
				renderEvent(w, event, maxText)
			}
		}
		return nil
	}
	return fmt.Errorf("turn not found: %s", turnID)
}

func RenderTool(w io.Writer, s model.Session, callID string, maxText int) error {
	for _, event := range s.Events {
		if event.Type != model.ToolEvent || event.ToolOrZero().CallID != callID || event.ToolOrZero().Name == "" {
			continue
		}
		tool := event.ToolOrZero()
		fmt.Fprintf(w, "Tool call %s (%s)\n", tool.CallID, tool.State)
		fmt.Fprintf(w, "Name: %s\nTurn: %s\nSource: line %d\n", tool.Name, event.TurnID, event.Source.Line)
		if tool.ResultLine != 0 {
			fmt.Fprintf(w, "Result: line %d\n", tool.ResultLine)
		}
		if tool.StateEvidence != "" {
			fmt.Fprintf(w, "Evidence: %s\n", tool.StateEvidence)
		}
		if tool.Input != "" {
			fmt.Fprintf(w, "Input: %s\n", compact(tool.Input, maxText))
		}
		if tool.Output != "" {
			fmt.Fprintf(w, "Output: %s\n", compact(tool.Output, maxText))
		}
		for _, touch := range tool.Paths {
			fmt.Fprintf(w, "Path: %s (%s)\n", touch.Path, touch.Direction)
		}
		return nil
	}
	return fmt.Errorf("tool call not found: %s", callID)
}

func renderTurn(w io.Writer, s model.Session, turn model.Turn) {
	tools, messages, failed := 0, 0, 0
	for _, event := range s.Events {
		if event.TurnID != turn.ID {
			continue
		}
		tool := event.ToolOrZero()
		if event.Type == model.ToolEvent && tool.Name != "" {
			tools++
			if tool.State == model.Failed {
				failed++
			}
		}
		if event.Type == model.UserMessage || event.Type == model.AssistantMessage {
			messages++
		}
	}
	status := turn.Status
	if status == "" {
		status = "unknown"
	}
	fmt.Fprintf(w, "  Turn %s [%s] model=%s events=%d tools=%d failures=%d", turn.ID, status, turn.Model, messages+tools, tools, failed)
	if turn.CWD != "" {
		fmt.Fprintf(w, " cwd=%s", turn.CWD)
	}
	fmt.Fprintln(w)
}

func RenderNewEvents(w io.Writer, s model.Session, afterSequence uint64, maxText int) error {
	for _, e := range s.Events {
		if e.Sequence > afterSequence {
			renderEvent(w, e, maxText)
		}
	}
	return nil
}

func RenderEvents(w io.Writer, events []model.Event, maxText int) error {
	for _, e := range events {
		renderEvent(w, e, maxText)
	}
	return nil
}

func renderEvent(w io.Writer, e model.Event, maxText int) {
	tool := e.ToolOrZero()
	label := string(e.Type)
	if e.Type == model.ToolEvent {
		name := tool.Name
		if name == "" {
			name = "result"
		}
		label = fmt.Sprintf("tool %s [%s%s]", name, tool.State, projectionSuffix(e))
		if tool.CallID != "" {
			label += " " + tool.CallID
		}
	}
	var parts []string
	if e.Type == model.ToolEvent {
		if tool.Input != "" {
			parts = append(parts, "in "+compact(tool.Input, maxText))
		}
		if tool.Output != "" {
			parts = append(parts, "out "+compact(tool.Output, maxText))
		}
		if summary := pathSummary(tool.Paths); summary != "" {
			parts = append(parts, compact(summary, maxText))
		}
	} else if e.Text != "" {
		parts = append(parts, compact(e.Text, maxText))
	}
	text := ""
	if len(parts) > 0 {
		text = " — " + strings.Join(parts, " | ")
	}
	loc := fmt.Sprintf("#%d L%d", e.Sequence, e.Source.Line)
	if tool.ResultLine != 0 {
		loc += fmt.Sprintf("->L%d", tool.ResultLine)
	}
	fmt.Fprintf(w, "  %-16s %-24s%s\n", loc, label, text)
}

func projectionSuffix(event model.Event) string {
	if role := event.Projection(); role != "" {
		return " " + role
	}
	return ""
}

func pathSummary(paths []model.PathTouch) string {
	items := make([]string, 0, len(paths))
	for _, touch := range paths {
		if touch.Path == "" {
			continue
		}
		items = append(items, string(touch.Direction)+":"+touch.Path)
	}
	return strings.Join(items, ", ")
}

func compact(value string, max int) string {
	value = strings.Join(strings.Fields(value), " ")
	runes := []rune(value)
	if max > 0 && len(runes) > max {
		return string(runes[:max]) + "…"
	}
	return value
}
