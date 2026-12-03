package model

import (
	"time"
)

type EventType string

const (
	UserMessage      EventType = "user"
	AssistantMessage EventType = "assistant"
	SystemMessage    EventType = "system"
	ReasoningSummary EventType = "reasoning"
	ToolEvent        EventType = "tool"
	Lifecycle        EventType = "lifecycle"
	ParseWarning     EventType = "parse_warning"
)

type OperationState string

const (
	Pending   OperationState = "pending"
	Succeeded OperationState = "succeeded"
	Failed    OperationState = "failed"
	Unknown   OperationState = "unknown"
)

type PathDirection string

const (
	PathRead    PathDirection = "read"
	PathWrite   PathDirection = "write"
	PathDelete  PathDirection = "delete"
	PathUnknown PathDirection = "unknown"
)

const (
	LevelInfo    = "info"
	LevelWarning = "warning"
)

// Event is the canonical record rendered to a user. Format-specific fields stay
// on Source; tool details stay on Tool.
type Event struct {
	// Context is an immutable snapshot at the source record, not the final
	// turn state. A non-nil empty snapshot means the cwd was unknown then.
	Context        *EventContext
	ProjectionKind ProjectionKind
	ID             string
	SessionID      string
	TurnID         string
	Agent          string
	Type           EventType
	Time           time.Time
	Sequence       uint64
	Text           string
	Tool           *ToolOperation
	Source         SourceReference
	Warnings       []string
}

type EventContext struct {
	CWD string
}

type ToolOperation struct {
	ResultSource  SourceReference
	Outcome       *ToolOutcome
	CallID        string
	Name          string
	Input         string
	Output        string
	State         OperationState
	StateEvidence string
	Paths         []PathTouch
	// ResultLine is the source line of the output record paired onto this call.
	ResultLine uint64
}

type PathTouch struct {
	Path      string
	Direction PathDirection
}

type SourceReference struct {
	// Nonzero Length marks a validated on-disk record location. Digest binds
	// it to the exact bytes, so stale offsets never show another record.
	Offset int64
	Length int64
	Digest [16]byte
	Format string
	Record string
	Line   uint64
	Raw    []byte
}

type Usage struct {
	Input       int64
	Output      int64
	CachedInput int64
	CacheWrite  int64
	Reasoning   int64
	// Basis records which source counters produced the totals. Claude input
	// is normalized to include cache reads and cache creation.
	Basis string
}

type Signal struct {
	ID        string
	Kind      string
	Level     string
	Rule      string
	Message   string
	Evidence  []string
	Count     int
	StartedAt time.Time
	EndedAt   time.Time
}

type Turn struct {
	ID        string
	RootID    string
	Model     string
	CWD       string
	StartedAt time.Time
	EndedAt   time.Time
	Status    string // running, completed, failed, aborted, unknown
}

// Coverage counts how the adapter classified source records. Ignored
// projections were recognized but not turned into a second timeline event.
type Coverage struct {
	Records      int
	Ignored      int
	Unknown      int
	UnknownTypes []string
}

type Session struct {
	SignalsReady bool
	Position     *SourcePosition
	ID           string
	Agent        string
	Path         string
	CWD          string
	Version      string
	Events       []Event
	Warnings     []string
	Usage        Usage
	Signals      []Signal
	Turns        []Turn
	Coverage     Coverage
}

type SourcePosition struct {
	Offset int64
	Line   uint64
}

func (e Event) ToolOrZero() ToolOperation {
	if e.Tool == nil {
		return ToolOperation{}
	}
	return *e.Tool
}

type ProjectionKind string

const (
	ProjectionRequest ProjectionKind = "request"
	ProjectionRuntime ProjectionKind = "runtime"
)

// Projection is canonical semantics supplied by an adapter, never inferred
// from a provider-specific source record name in the domain model.
func (e Event) Projection() string {
	if e.Type != ToolEvent {
		return ""
	}
	return string(e.ProjectionKind)
}
