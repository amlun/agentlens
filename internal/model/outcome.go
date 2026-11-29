package model

type OutcomeKind string
type OutcomePhase string
type EvidenceKind string

const (
	OutcomeExecution      OutcomeKind  = "execution"
	OutcomeTool           OutcomeKind  = "tool"
	OutcomeInteraction    OutcomeKind  = "interaction"
	OutcomeAuthorization  OutcomeKind  = "authorization"
	PhaseUnknown          OutcomePhase = "unknown"
	PhaseAccepted         OutcomePhase = "accepted"
	PhaseRunning          OutcomePhase = "running"
	PhaseFinished         OutcomePhase = "finished"
	EvidenceExitCode      EvidenceKind = "exit_code"
	EvidenceToolResult    EvidenceKind = "tool_result"
	EvidenceApproval      EvidenceKind = "approval"
	EvidenceProtocolError EvidenceKind = "protocol_error"
)

// ToolOutcome is normalized by the source adapter. Complete covers the whole
// observed result, not just a successful child or a resolved transport promise.
type ToolOutcome struct {
	// Execution is the separately observed process aggregate of a script tool.
	// A completed script can have a running child without losing tool success.
	Execution    *ToolOutcome      `json:"execution,omitempty"`
	EvidenceRefs []OutcomeEvidence `json:"evidenceRefs,omitempty"`
	Kind         OutcomeKind       `json:"kind"`
	Phase        OutcomePhase      `json:"phase"`
	State        OperationState    `json:"state"`
	Complete     bool              `json:"complete"`
	EvidenceKind EvidenceKind      `json:"evidenceKind"`
	Evidence     string            `json:"evidence"`
	ExitCode     *int64            `json:"exitCode,omitempty"`
}

type OutcomeEvidence struct {
	Offset  int64    `json:"-"`
	Length  int64    `json:"-"`
	Digest  [16]byte `json:"-"`
	EventID string   `json:"eventId"`
	Line    uint64   `json:"line"`
}

func EvidenceFor(event Event) OutcomeEvidence {
	return OutcomeEvidence{EventID: event.ID, Line: event.Source.Line, Offset: event.Source.Offset, Length: event.Source.Length, Digest: event.Source.Digest}
}

func (o *ToolOutcome) Clone() *ToolOutcome {
	if o == nil {
		return nil
	}
	copy := *o
	if o.ExitCode != nil {
		code := *o.ExitCode
		copy.ExitCode = &code
	}
	copy.Execution = o.Execution.Clone()
	copy.EvidenceRefs = append([]OutcomeEvidence(nil), o.EvidenceRefs...)
	return &copy
}

func (o ToolOutcome) OperationState() OperationState {
	if o.State == Failed || (o.ExitCode != nil && *o.ExitCode != 0) {
		return Failed
	}
	if o.State == Succeeded && o.Phase == PhaseFinished && o.Complete {
		return Succeeded
	}
	return Unknown
}

// SuccessfulExecution cannot be established by approval or interaction success.
func (o ToolOutcome) SuccessfulExecution() bool {
	return o.Kind == OutcomeExecution && o.OperationState() == Succeeded && (o.EvidenceKind == EvidenceExitCode || o.EvidenceKind == EvidenceToolResult)
}
