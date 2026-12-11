package correlate

import (
	"fmt"
	"sort"
	"strings"

	"github.com/amlun/agentlens/internal/model"
)

// Apply pairs tool calls and results by explicit call ID. The input events stay
// unchanged. A result is folded into its call only when that ID identifies one
// still-unpaired call. Duplicate IDs and extra results stay on the timeline.
func Apply(in model.Session) model.Session {
	return NewCursor().Apply(in)
}

// Cursor keeps pairing state so a growing session can be correlated without
// cloning events that have already been applied.
type Cursor struct {
	interpret      ResultInterpreter
	out            model.Session
	calls          map[string]int
	ambiguous      map[string]struct{}
	resulted       map[string]struct{}
	applied        int
	seenWarn       int
	ready          bool
	pending        map[int]pendingCall
	pendingDirty   bool
	pendingOrdered []string
	// shared is set when a caller may still be reading the events slice.
	// The next update of an earlier event copies the slice first.
	shared  bool
	changes []model.Event
}

func NewCursor() *Cursor {
	return NewCursorWithInterpreter(nil)
}

// ResultInterpreter belongs to an adapter. The correlator never guesses a
// provider's result protocol from arbitrary output or business JSON.
type ResultInterpreter func(call, result model.Event) *model.ToolOutcome

func NewCursorWithInterpreter(interpret ResultInterpreter) *Cursor {
	return &Cursor{
		interpret: interpret,
		calls:     map[string]int{},
		ambiguous: map[string]struct{}{},
		resulted:  map[string]struct{}{},
		pending:   map[int]pendingCall{},
	}
}

// Apply folds events that were not present on the previous call. Session fields
// other than the correlated events and pairing warnings are taken from in.
func (c *Cursor) Apply(in model.Session) model.Session {
	if c.ready && c.applied > len(in.Events) {
		*c = *NewCursorWithInterpreter(c.interpret)
	}
	events := c.out.Events
	warnings := c.out.Warnings
	if !c.ready {
		c.out = in
		c.out.Events = make([]model.Event, 0, len(in.Events))
		c.out.Warnings = filterPairing(in.Warnings)
		c.seenWarn = len(in.Warnings)
		c.ready = true
	} else {
		c.out = in
		c.out.Events = events
		c.out.Warnings = warnings
		if c.seenWarn > len(in.Warnings) {
			c.seenWarn = 0
		}
		for _, warning := range in.Warnings[c.seenWarn:] {
			if !isPairingWarning(warning) {
				c.out.Warnings = append(c.out.Warnings, warning)
			}
		}
		c.seenWarn = len(in.Warnings)
	}
	for _, event := range in.Events[c.applied:] {
		event = clone(event)
		if isResult(event) {
			if c.patchesCall(event) {
				c.detach()
			}
			extra, index := applyResult(&c.out, c.calls, c.ambiguous, c.resulted, event, c.interpret)
			if index >= 0 {
				c.trackPending(index, c.out.Events[index])
				c.changes = append(c.changes, c.out.Events[index])
			}
			c.out.Events = append(c.out.Events, extra...)
			c.changes = append(c.changes, extra...)
			continue
		}
		if isCall(event) {
			register(&c.out, c.calls, c.ambiguous, event)
			c.trackPending(len(c.out.Events), event)
		}
		c.out.Events = append(c.out.Events, event)
		c.changes = append(c.changes, event)
	}
	c.applied = len(in.Events)
	c.syncPendingWarnings()
	c.shared = true
	return c.out
}

type pendingCall struct {
	index   int
	warning string
}

func (c *Cursor) trackPending(index int, event model.Event) {
	if c.pending == nil {
		c.pending = map[int]pendingCall{}
	}
	if !isPendingCall(event) {
		if _, ok := c.pending[index]; ok {
			delete(c.pending, index)
			c.pendingDirty = true
		}
		return
	}
	tool := event.Tool
	next := pendingCall{
		index:   index,
		warning: fmt.Sprintf("line %d: tool call %q has no result", event.Source.Line, tool.CallID),
	}
	if old, ok := c.pending[index]; ok && old.warning == next.warning {
		return
	}
	c.pending[index] = next
	c.pendingDirty = true
}

func (c *Cursor) syncPendingWarnings() {
	if c.pendingDirty {
		order := make([]int, 0, len(c.pending))
		for index := range c.pending {
			order = append(order, index)
		}
		sort.Ints(order)
		ordered := make([]string, len(order))
		for i, index := range order {
			ordered[i] = c.pending[index].warning
		}
		c.pendingOrdered = ordered
		c.pendingDirty = false
	}
	if pendingSuffix(c.out.Warnings, c.pendingOrdered) {
		return
	}
	kept := make([]string, 0, len(c.out.Warnings)+len(c.pendingOrdered))
	for _, warning := range c.out.Warnings {
		if strings.Contains(warning, "has no result") {
			continue
		}
		kept = append(kept, warning)
	}
	c.out.Warnings = append(kept, c.pendingOrdered...)
}

func pendingSuffix(warnings, pending []string) bool {
	if len(pending) == 0 {
		for _, warning := range warnings {
			if strings.Contains(warning, "has no result") {
				return false
			}
		}
		return true
	}
	if len(warnings) < len(pending) {
		return false
	}
	tail := warnings[len(warnings)-len(pending):]
	for i := range pending {
		if tail[i] != pending[i] {
			return false
		}
	}
	for _, warning := range warnings[:len(warnings)-len(pending)] {
		if strings.Contains(warning, "has no result") {
			return false
		}
	}
	return true
}

func (c *Cursor) detach() {
	if !c.shared {
		return
	}
	next := make([]model.Event, len(c.out.Events))
	copy(next, c.out.Events)
	c.out.Events = next
	c.shared = false
}

// TakeChanges returns events appended or updated by Apply calls since the last
// take. The slice is not reused.
func (c *Cursor) TakeChanges() []model.Event {
	out := c.changes
	c.changes = nil
	return out
}

func (c *Cursor) patchesCall(event model.Event) bool {
	if event.Tool == nil {
		return false
	}
	id := event.Tool.CallID
	if _, ok := c.ambiguous[id]; ok {
		return false
	}
	if _, ok := c.calls[id]; !ok {
		return false
	}
	if _, done := c.resulted[id]; done {
		return false
	}
	return true
}

func isCall(event model.Event) bool {
	tool := event.Tool
	return event.Type == model.ToolEvent && tool != nil && tool.Name != "" && tool.CallID != ""
}

func isResult(event model.Event) bool {
	tool := event.Tool
	return event.Type == model.ToolEvent && tool != nil && tool.Name == "" && tool.CallID != "" && (tool.Outcome != nil || tool.StateEvidence != "")
}

func register(out *model.Session, calls map[string]int, ambiguous map[string]struct{}, event model.Event) {
	id := event.Tool.CallID
	if _, ok := ambiguous[id]; ok {
		warn(out, "line %d: duplicate tool call id %q; not correlated", event.Source.Line, id)
		return
	}
	if _, ok := calls[id]; ok {
		delete(calls, id)
		ambiguous[id] = struct{}{}
		warn(out, "line %d: duplicate tool call id %q; not correlated", event.Source.Line, id)
		return
	}
	calls[id] = len(out.Events)
}

func applyResult(out *model.Session, calls map[string]int, ambiguous map[string]struct{}, resulted map[string]struct{}, event model.Event, interpret ResultInterpreter) ([]model.Event, int) {
	id := event.Tool.CallID
	if _, ok := ambiguous[id]; ok {
		warn(out, "line %d: tool result for ambiguous call id %q left unpaired", event.Source.Line, id)
		return []model.Event{event}, -1
	}
	index, ok := calls[id]
	if !ok {
		return []model.Event{event}, -1
	}
	if _, done := resulted[id]; done {
		warn(out, "line %d: duplicate tool result for call %q; not applied", event.Source.Line, id)
		event.Tool.StateEvidence = "duplicate tool result; not applied"
		return []model.Event{event}, -1
	}
	call := out.Events[index]
	if call.Tool == nil {
		tool := model.ToolOperation{}
		call.Tool = &tool
	}
	tool := *call.Tool
	tool.Output = event.Tool.Output
	tool.ResultLine = event.Source.Line
	tool.ResultSource = event.Source
	outcome := event.Tool.Outcome
	if outcome == nil && interpret != nil {
		outcome = interpret(call, event)
	}
	if outcome != nil {
		tool.Outcome = outcome.Clone()
		state := outcome.OperationState()
		if state != model.Unknown || tool.State != model.Failed {
			tool.State, tool.StateEvidence = state, outcome.Evidence
		}
	} else if event.Tool.State == model.Failed || event.Tool.State == model.Succeeded {
		tool.State = event.Tool.State
		tool.StateEvidence = event.Tool.StateEvidence
	} else if tool.State == model.Pending || tool.State == model.Unknown {
		tool.State = model.Unknown
		tool.StateEvidence = event.Tool.StateEvidence
	}
	call.Tool = &tool
	out.Events[index] = call
	resulted[id] = struct{}{}
	return nil, index
}

func isPendingCall(event model.Event) bool {
	tool := event.Tool
	return event.Type == model.ToolEvent && tool != nil && tool.Name != "" && tool.State == model.Pending
}

// CompleteCall applies an adapter-proven continuation to an already paired,
// running tool. The adapter supplies the explicit identity link and evidence.
func (c *Cursor) CompleteCall(callID string, outcome *model.ToolOutcome, output string, resultLine uint64, sources ...model.SourceReference) bool {
	return c.completeCall(callID, outcome, output, resultLine, false, sources...)
}

// RefineCall, unlike CompleteCall, also updates paired calls that have already finished.
// Only an adapter with an explicit protocol identity should use this method.
func (c *Cursor) RefineCall(callID string, outcome *model.ToolOutcome, output string, resultLine uint64, sources ...model.SourceReference) bool {
	return c.completeCall(callID, outcome, output, resultLine, true, sources...)
}

func (c *Cursor) completeCall(callID string, outcome *model.ToolOutcome, output string, resultLine uint64, refine bool, sources ...model.SourceReference) bool {
	index, ok := c.calls[callID]
	if !ok || outcome == nil || outcome.Phase != model.PhaseFinished {
		return false
	}
	if _, ambiguous := c.ambiguous[callID]; ambiguous {
		return false
	}
	event := clone(c.out.Events[index])
	if event.Tool == nil || event.Tool.Outcome == nil || (!refine && event.Tool.Outcome.Phase != model.PhaseRunning) {
		return false
	}
	event.Tool.Outcome = outcome.Clone()
	event.Tool.State = outcome.OperationState()
	event.Tool.StateEvidence = outcome.Evidence
	event.Tool.Output = output
	event.Tool.ResultLine = resultLine
	if len(sources) > 0 {
		event.Tool.ResultSource = sources[0]
	}
	c.detach()
	c.out.Events[index] = event
	c.trackPending(index, event)
	c.changes = append(c.changes, event)
	return true
}

func warn(out *model.Session, format string, args ...any) {
	out.Warnings = append(out.Warnings, fmt.Sprintf(format, args...))
}

func filterPairing(warnings []string) []string {
	kept := make([]string, 0, len(warnings))
	for _, warning := range warnings {
		if isPairingWarning(warning) {
			continue
		}
		kept = append(kept, warning)
	}
	return kept
}

func isPairingWarning(warning string) bool {
	return strings.Contains(warning, "has no result") ||
		strings.Contains(warning, "duplicate tool result") ||
		strings.Contains(warning, "duplicate tool call id") ||
		strings.Contains(warning, "left unpaired")
}

func clone(event model.Event) model.Event {
	if event.Tool != nil {
		tool := *event.Tool
		if tool.Outcome != nil {
			tool.Outcome = tool.Outcome.Clone()
		}
		if len(tool.Paths) > 0 {
			tool.Paths = append([]model.PathTouch(nil), tool.Paths...)
		}
		event.Tool = &tool
	}
	if len(event.Source.Raw) > 0 {
		event.Source.Raw = append([]byte(nil), event.Source.Raw...)
	}
	if len(event.Warnings) > 0 {
		event.Warnings = append([]string(nil), event.Warnings...)
	}
	return event
}
