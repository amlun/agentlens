package bindings

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/amlun/agentlens/internal/analyze"
	"github.com/amlun/agentlens/internal/guardrails"
	"github.com/amlun/agentlens/internal/model"
	"github.com/amlun/agentlens/internal/store"
)

const (
	previewLimit    = 200
	defaultPageSize = 120
	maxPageSize     = 300
	maxRawLineRunes = 65536
	// summaryObjectiveLimit matches the objective clipping used by the list.
	summaryObjectiveLimit = 90
	// commandLimit clips failed commands in the digest.
	commandLimit      = 160
	maxDigestFiles    = 80
	maxDigestFailures = 100
)

// SessionList is the desktop session list, including empty-state notes.
type SessionList struct {
	Sessions []SessionSummary `json:"sessions"`
	Notes    []string         `json:"notes"`
}

// SessionSummary is one row. Freshness is file modification time, not proof
// that an agent process is running. Activity is a lifecycle record.
type SessionSummary struct {
	IndexStatus string `json:"indexStatus,omitempty"`
	IndexError  string `json:"indexError,omitempty"`
	ID          string `json:"id"`
	Agent       string `json:"agent"`
	Path        string `json:"path"`
	CWD         string `json:"cwd"`
	Version     string `json:"version"`
	Size        int64  `json:"size"`
	UpdatedAt   string `json:"updatedAt"`
	Freshness   string `json:"freshness"`
	Activity    string `json:"activity"`
	Evidence    string `json:"evidence"`
	// Objective is the first user request, never a developer or system prompt.
	Objective string `json:"objective,omitempty"`
	// RiskLevel is "p0", "p1", "p2" or "none"; FindingCount and
	// EstimatedCostUSD come from the SQLite index or the live evaluation.
	RiskLevel        string  `json:"riskLevel,omitempty"`
	FindingCount     int     `json:"findingCount,omitempty"`
	EstimatedCostUSD float64 `json:"estimatedCostUsd,omitempty"`
}

type Usage struct {
	Input       int64  `json:"input"`
	Output      int64  `json:"output"`
	CachedInput int64  `json:"cachedInput"`
	CacheWrite  int64  `json:"cacheWrite"`
	Reasoning   int64  `json:"reasoning"`
	Basis       string `json:"basis"`
}

type Coverage struct {
	Records      int      `json:"records"`
	Ignored      int      `json:"ignored"`
	Unknown      int      `json:"unknown"`
	UnknownTypes []string `json:"unknownTypes"`
}

type Turn struct {
	ID       string        `json:"id"`
	Model    string        `json:"model"`
	CWD      string        `json:"cwd"`
	Status   string        `json:"status"`
	Tools    int           `json:"tools"`
	Failed   int           `json:"failed"`
	Paths    int           `json:"paths"`
	Touches  []PathTouch   `json:"touches,omitempty"`
	Failures []TurnFailure `json:"failures,omitempty"`
	// Objective is the first user request of this turn.
	Objective string      `json:"objective,omitempty"`
	Phases    PhaseCounts `json:"phases"`
	StartedAt string      `json:"startedAt,omitempty"`
	EndedAt   string      `json:"endedAt,omitempty"`
	// FirstEventID is the first timeline event of this turn, used to jump to
	// a turn that is not in the loaded window.
	FirstEventID string     `json:"firstEventId,omitempty"`
	Review       TurnReview `json:"review"`
}

// TurnReview is the evidence-backed review for exactly one task turn.
type TurnReview struct {
	MessageCount      int                      `json:"messageCount"`
	Status            string                   `json:"status"`
	Summary           string                   `json:"summary"`
	Checks            []TurnReviewCheck        `json:"checks"`
	FileCount         int                      `json:"fileCount"`
	Files             []TurnReviewFile         `json:"files,omitempty"`
	VerificationCount int                      `json:"verificationCount"`
	Verifications     []TurnReviewVerification `json:"verifications,omitempty"`
	OperationCount    int                      `json:"operationCount"`
	Operations        []TurnReviewOperation    `json:"operations,omitempty"`
}

type TurnReviewCheck struct {
	ID            string               `json:"id"`
	Status        string               `json:"status"`
	Title         string               `json:"title"`
	Detail        string               `json:"detail"`
	EvidenceCount int                  `json:"evidenceCount"`
	Evidence      []TurnReviewEvidence `json:"evidence,omitempty"`
}

type TurnReviewEvidence struct {
	EventID string `json:"eventId"`
	Line    uint64 `json:"line"`
}

// TurnFailure is a failed tool in the current turn. It points at the event
// that carries the status evidence.
type TurnFailure struct {
	EventID  string `json:"eventId"`
	Name     string `json:"name"`
	Evidence string `json:"evidence"`
	Line     uint64 `json:"line"`
}

type Signal struct {
	ID       string   `json:"id"`
	Kind     string   `json:"kind"`
	Level    string   `json:"level"`
	Rule     string   `json:"rule"`
	Message  string   `json:"message"`
	Evidence []string `json:"evidence"`
	Count    int      `json:"count"`
}

type PathTouch struct {
	ResourceKey  string `json:"resourceKey,omitempty"`
	ResolvedPath string `json:"resolvedPath,omitempty"`
	Path         string `json:"path"`
	Direction    string `json:"direction"`
}

type Tool struct {
	Outcome       *ToolOutcome `json:"outcome,omitempty"`
	CallID        string       `json:"callId,omitempty"`
	Name          string       `json:"name"`
	Input         string       `json:"input,omitempty"`
	Output        string       `json:"output,omitempty"`
	State         string       `json:"state"`
	StateEvidence string       `json:"stateEvidence,omitempty"`
	Paths         []PathTouch  `json:"paths,omitempty"`
	ResultLine    uint64       `json:"resultLine,omitempty"`
	// Category is explore, mutate, verify, git or other, derived from the
	// command text and tool name only.
	Category string `json:"category,omitempty"`
}

type ToolOutcome struct {
	Execution    *ToolOutcome            `json:"execution,omitempty"`
	EvidenceRefs []model.OutcomeEvidence `json:"evidenceRefs,omitempty"`
	State        string                  `json:"state"`
	Kind         string                  `json:"kind"`
	Phase        string                  `json:"phase"`
	Complete     bool                    `json:"complete"`
	EvidenceKind string                  `json:"evidenceKind"`
	ExitCode     *int64                  `json:"exitCode,omitempty"`
}

func outcomeDTO(out *model.ToolOutcome) *ToolOutcome {
	if out == nil {
		return nil
	}
	dto := &ToolOutcome{Kind: string(out.Kind), Phase: string(out.Phase), State: string(out.State), Complete: out.Complete, EvidenceKind: string(out.EvidenceKind), Execution: outcomeDTO(out.Execution), EvidenceRefs: append([]model.OutcomeEvidence(nil), out.EvidenceRefs...)}
	if out.ExitCode != nil {
		code := *out.ExitCode
		dto.ExitCode = &code
	}
	return dto
}

type PhaseCounts struct {
	Explore int `json:"explore"`
	Mutate  int `json:"mutate"`
	Verify  int `json:"verify"`
	Git     int `json:"git"`
	Other   int `json:"other"`
}

// Add counts one classified tool; empty categories are ignored.
func (p *PhaseCounts) Add(category string) {
	switch category {
	case analyze.CategoryExplore:
		p.Explore++
	case analyze.CategoryMutate:
		p.Mutate++
	case analyze.CategoryVerify:
		p.Verify++
	case analyze.CategoryGit:
		p.Git++
	case analyze.CategoryOther:
		p.Other++
	}
}

// FileImpact is one path touched in the whole session. Counts are logged
// operations, not a check of what is on disk.
type FileImpact struct {
	ResourceKey  string `json:"resourceKey,omitempty"`
	ResolvedPath string `json:"resolvedPath,omitempty"`
	Path         string `json:"path"`
	Reads        int    `json:"reads"`
	Writes       int    `json:"writes"`
	Deletes      int    `json:"deletes"`
	Unknowns     int    `json:"unknowns"`
	Turns        []int  `json:"turns,omitempty"` // 1-based turn numbers
	Sensitive    bool   `json:"sensitive,omitempty"`
	LastEventID  string `json:"lastEventId"`
	LastLine     uint64 `json:"lastLine"`
}

// FailureDiagnostic is a failed tool and whether a later same-command or
// same-runner execution exited successfully.
type FailureDiagnostic struct {
	EventID           string `json:"eventId"`
	TurnID            string `json:"turnId,omitempty"`
	TurnIndex         int    `json:"turnIndex,omitempty"`
	ToolName          string `json:"toolName"`
	Command           string `json:"command,omitempty"`
	Category          string `json:"category,omitempty"`
	Evidence          string `json:"evidence,omitempty"`
	Line              uint64 `json:"line"`
	Resolved          bool   `json:"resolved"`
	ResolvedByEventID string `json:"resolvedByEventId,omitempty"`
	ResolvedLine      uint64 `json:"resolvedLine,omitempty"`
}

// SessionDigest aggregates the full session, not just the loaded window.
type SessionDigest struct {
	FilesTruncated     bool                `json:"filesTruncated,omitempty"`
	FailuresTruncated  bool                `json:"failuresTruncated,omitempty"`
	Objective          string              `json:"objective,omitempty"`
	TotalTools         int                 `json:"totalTools"`
	Phases             PhaseCounts         `json:"phases"`
	FilesModified      int                 `json:"filesModified"`
	FilesRead          int                 `json:"filesRead"`
	VerifyRuns         int                 `json:"verifyRuns"`
	VerifyPassed       int                 `json:"verifyPassed"`
	UnresolvedFailures int                 `json:"unresolvedFailures"`
	ResolvedFailures   int                 `json:"resolvedFailures"`
	MutatedAfterVerify bool                `json:"mutatedAfterVerify,omitempty"`
	Files              []FileImpact        `json:"files,omitempty"`
	Failures           []FailureDiagnostic `json:"failures,omitempty"`
}

type Event struct {
	EvidenceRawLines []RawEvidenceLine `json:"evidenceRawLines,omitempty"`
	ID               string            `json:"id"`
	Agent            string            `json:"agent,omitempty"`
	TurnID           string            `json:"turnId,omitempty"`
	Type             string            `json:"type"`
	Time             string            `json:"time,omitempty"`
	Sequence         uint64            `json:"sequence"`
	Line             uint64            `json:"line"`
	Text             string            `json:"text,omitempty"`
	Record           string            `json:"record,omitempty"`
	Projection       string            `json:"projection,omitempty"`
	Tool             *Tool             `json:"tool,omitempty"`
	Truncated        bool              `json:"truncated"`
	RawLine          string            `json:"rawLine,omitempty"`
	ResultRawLine    string            `json:"resultRawLine,omitempty"`
	// RawLineTruncated and ResultRawLineTruncated mark raw JSONL lines clipped
	// to maxRawLineRunes.
	RawLineTruncated       bool `json:"rawLineTruncated,omitempty"`
	ResultRawLineTruncated bool `json:"resultRawLineTruncated,omitempty"`
}

type RawEvidenceLine struct {
	Line      uint64 `json:"line"`
	RawLine   string `json:"rawLine"`
	Truncated bool   `json:"truncated"`
}

type SessionView struct {
	Summary  SessionSummary `json:"summary"`
	Usage    Usage          `json:"usage"`
	Coverage Coverage       `json:"coverage"`
	Warnings []string       `json:"warnings"`
	Turns    []Turn         `json:"turns"`
	Signals  []Signal       `json:"signals"`
	Current  string         `json:"currentTurnId"`
	Digest   SessionDigest  `json:"digest"`
	// Risk is the guardrail evaluation: findings, forecasts, risk score and
	// estimated cost. Paths in its text are home-abbreviated.
	Risk guardrails.Evaluation `json:"risk"`
}

// TimelinePage is one window of the timeline. Before zero means the latest
// window. Older pages are loaded with the previous page's oldest sequence.
type TimelinePage struct {
	SessionID string  `json:"sessionId"`
	Events    []Event `json:"events"`
	HasOlder  bool    `json:"hasOlder"`
	Oldest    uint64  `json:"oldest"`
	// HasNewer is true when the window does not reach the latest event.
	HasNewer bool `json:"hasNewer,omitempty"`
	// Session is the view computed while opening the log. Callers can paint
	// the first screen without a second GetSession round trip.
	Session *SessionView `json:"session,omitempty"`
	// Watch is the watcher generation that produced this page.
	Watch uint64 `json:"watch,omitempty"`
}

// TimelinePush is the incremental payload. Sequence is the watch cursor.
// A gap or Reset asks the desktop UI to reload the timeline.
type TimelinePush struct {
	Path      string       `json:"path,omitempty"`
	Watch     uint64       `json:"watch,omitempty"`
	SessionID string       `json:"sessionId"`
	Sequence  uint64       `json:"sequence"`
	Reset     bool         `json:"reset"`
	Events    []Event      `json:"events"`
	HasOlder  bool         `json:"hasOlder"`
	Oldest    uint64       `json:"oldest"`
	Session   *SessionView `json:"session,omitempty"`
}

func summaryDTO(in sessionSummarySource) SessionSummary {
	updated := ""
	if !in.UpdatedAt.IsZero() {
		updated = in.UpdatedAt.Format(time.RFC3339)
	}
	return SessionSummary{
		ID: in.ID, Agent: in.Agent, Path: in.Path, CWD: abbreviate(in.CWD), Version: in.Version,
		Size: in.Size, UpdatedAt: updated, Freshness: in.Freshness, Activity: in.Activity, Evidence: in.Evidence,
		Objective: in.Objective,
	}
}

type sessionSummarySource struct {
	ID, Agent, Path, CWD, Version, Freshness, Activity, Evidence, Objective string
	Size                                                                    int64
	UpdatedAt                                                               time.Time
}

type turnFacts struct {
	tools    int
	failed   int
	touches  []PathTouch
	seen     map[string]struct{}
	failures []TurnFailure
	phases   PhaseCounts
}

func sessionView(s model.Session, summary SessionSummary) SessionView {
	view, _, _ := sessionViewWithRules(s, summary, guardrails.DefaultRules())
	return view
}

// sessionViewWithRules builds the full session view and evaluates rules once.
// The returned digest and evaluation are the raw values; the view carries the
// abbreviated copies used by the UI.
func sessionViewWithRules(s model.Session, summary SessionSummary, rules []guardrails.Rule) (SessionView, analyze.Digest, guardrails.Evaluation) {
	view := SessionView{
		Summary: summary,
		Usage: Usage{
			Input: s.Usage.Input, Output: s.Usage.Output, CachedInput: s.Usage.CachedInput,
			CacheWrite: s.Usage.CacheWrite, Reasoning: s.Usage.Reasoning, Basis: s.Usage.Basis,
		},
		Coverage: Coverage{
			Records: s.Coverage.Records, Ignored: s.Coverage.Ignored, Unknown: s.Coverage.Unknown,
			UnknownTypes: append([]string(nil), s.Coverage.UnknownTypes...),
		},
		Warnings: append([]string(nil), s.Warnings...),
	}
	if view.Summary.ID == "" {
		view.Summary.ID = s.ID
	}
	if view.Summary.CWD == "" {
		view.Summary.CWD = abbreviate(s.CWD)
	}
	if view.Summary.Version == "" {
		view.Summary.Version = s.Version
	}
	if view.Summary.Agent == "" {
		view.Summary.Agent = s.Agent
	}
	if view.Summary.Path == "" {
		view.Summary.Path = s.Path
	}
	counts := map[string]*turnFacts{}
	reviews := make(map[string]analyze.TurnReview, len(s.Turns))
	for _, review := range analyze.ComputeTurnReviews(s) {
		reviews[review.TurnID] = review
	}
	resolver := model.NewPathResolver(s)
	firstEvent := map[string]string{}
	objectives := map[string]string{}
	for _, event := range s.Events {
		if event.TurnID != "" {
			if _, ok := firstEvent[event.TurnID]; !ok {
				firstEvent[event.TurnID] = event.ID
			}
			if event.Type == model.UserMessage && objectives[event.TurnID] == "" {
				objectives[event.TurnID] = analyze.ObjectiveText(event.Text, analyze.ObjectiveSessionLimit)
			}
		}
		if event.TurnID == "" || event.Type != model.ToolEvent || event.Tool == nil || event.Tool.Name == "" {
			continue
		}
		facts := counts[event.TurnID]
		if facts == nil {
			facts = &turnFacts{seen: map[string]struct{}{}}
			counts[event.TurnID] = facts
		}
		facts.tools++
		facts.phases.Add(analyze.ClassifyTool(event.Tool))
		if event.Tool.State == model.Failed {
			facts.failed++
			facts.failures = append(facts.failures, TurnFailure{
				EventID: event.ID, Name: event.Tool.Name, Evidence: event.Tool.StateEvidence, Line: event.Source.Line,
			})
		}
		for _, touch := range analyze.TouchesOf(event.Tool) {
			ref := resolver.Resolve(event, touch)
			key := string(touch.Direction) + "\x00" + ref.Key
			if _, ok := facts.seen[key]; ok {
				continue
			}
			facts.seen[key] = struct{}{}
			facts.touches = append(facts.touches, PathTouch{Path: abbreviate(touch.Path), Direction: string(touch.Direction), ResourceKey: ref.Key, ResolvedPath: abbreviate(ref.ResolvedPath)})
		}
	}
	for _, turn := range s.Turns {
		status := turn.Status
		if status == "" {
			status = "unknown"
		}
		facts := counts[turn.ID]
		if facts == nil {
			facts = &turnFacts{}
		}
		failures := facts.failures
		if len(failures) > 5 {
			failures = failures[len(failures)-5:]
		}
		view.Turns = append(view.Turns, Turn{
			ID: turn.ID, Model: turn.Model, CWD: abbreviate(turn.CWD), Status: status,
			Tools: facts.tools, Failed: facts.failed, Paths: len(facts.touches), Touches: facts.touches, Failures: failures,
			StartedAt: formatTime(turn.StartedAt), EndedAt: formatTime(turn.EndedAt),
			FirstEventID: firstEvent[turn.ID],
			Objective:    objectives[turn.ID], Phases: facts.phases, Review: turnReviewDTO(reviews[turn.ID]),
		})
		view.Current = turn.ID
	}
	if view.Summary.Activity == "" {
	lifecycle:
		for i := len(s.Events) - 1; i >= 0; i-- {
			event := s.Events[i]
			if event.Type != model.Lifecycle {
				continue
			}
			switch event.Text {
			case "task_started":
				view.Summary.Activity = "started"
			case "task_complete":
				view.Summary.Activity = "ended"
			case "task_failed":
				view.Summary.Activity = "failed"
			case "task_ended":
				view.Summary.Activity = "ended"
			case "turn_aborted":
				view.Summary.Activity = "aborted"
			default:
				continue
			}
			view.Summary.Evidence = event.Text
			break lifecycle
		}
	}
	if view.Summary.Activity == "" && view.Current != "" {
		for _, turn := range view.Turns {
			if turn.ID != view.Current {
				continue
			}
			switch turn.Status {
			case "running":
				view.Summary.Activity = "started"
			case "completed":
				view.Summary.Activity = "ended"
			case "aborted":
				view.Summary.Activity = "aborted"
			default:
				view.Summary.Activity = "unknown"
			}
			view.Summary.Evidence = "turn status"
		}
	}
	for _, signal := range s.Signals {
		view.Signals = append(view.Signals, Signal{
			ID: signal.ID, Kind: signal.Kind, Level: signal.Level, Rule: signal.Rule,
			Message: abbreviate(signal.Message), Evidence: append([]string(nil), signal.Evidence...), Count: signal.Count,
		})
	}
	digest := analyze.ComputeDigest(s)
	eval := guardrails.Evaluate(s, digest, view.Summary.Activity, rules)
	view.Digest = digestDTO(digest)
	view.Risk = abbreviateEvaluation(eval)
	view.Summary.RiskLevel = view.Risk.RiskLevel
	view.Summary.IndexStatus = store.SessionIndexStatus(s)
	view.Summary.FindingCount = view.Risk.FindingCount
	view.Summary.EstimatedCostUSD = view.Risk.Cost.TotalUSD
	if view.Summary.Objective == "" {
		view.Summary.Objective = analyze.FirstObjective(s.Events, summaryObjectiveLimit)
	}
	return view, digest, eval
}

func turnReviewDTO(review analyze.TurnReview) TurnReview {
	out := TurnReview{MessageCount: review.MessageCount, Status: string(review.Status), Summary: review.Summary}
	populateTurnReviewDetails(&out, review)
	if len(review.Checks) > 0 {
		out.Checks = make([]TurnReviewCheck, 0, len(review.Checks))
	}
	for _, check := range review.Checks {
		item := TurnReviewCheck{
			ID: check.ID, Status: string(check.Status), Title: check.Title, Detail: check.Detail, EvidenceCount: check.EvidenceCount,
		}
		if len(check.Evidence) > 0 {
			item.Evidence = make([]TurnReviewEvidence, 0, len(check.Evidence))
		}
		for _, evidence := range check.Evidence {
			item.Evidence = append(item.Evidence, TurnReviewEvidence{EventID: evidence.EventID, Line: evidence.Line})
		}
		out.Checks = append(out.Checks, item)
	}
	return out
}

// abbreviateEvaluation shortens the home directory in user-visible text.
func abbreviateEvaluation(eval guardrails.Evaluation) guardrails.Evaluation {
	eval.Findings = append([]guardrails.Finding(nil), eval.Findings...)
	eval.Forecasts = append([]guardrails.Forecast(nil), eval.Forecasts...)
	for i := range eval.Findings {
		eval.Findings[i].Title = abbreviate(eval.Findings[i].Title)
		eval.Findings[i].WhyItMatters = abbreviate(eval.Findings[i].WhyItMatters)
	}
	for i := range eval.Forecasts {
		eval.Forecasts[i].Trigger = abbreviate(eval.Forecasts[i].Trigger)
		eval.Forecasts[i].Prediction = abbreviate(eval.Forecasts[i].Prediction)
	}
	return eval
}

func digestDTO(d analyze.Digest) SessionDigest {
	out := SessionDigest{
		Objective: d.Objective, TotalTools: d.TotalTools, Phases: phaseDTO(d.Phases),
		FilesModified: d.FilesModified, FilesRead: d.FilesRead, VerifyRuns: d.VerifyRuns, VerifyPassed: d.VerifyPassed,
		UnresolvedFailures: d.UnresolvedFailures, ResolvedFailures: d.ResolvedFailures,
		MutatedAfterVerify: d.MutatedAfterVerify,
	}
	files := d.Files
	if len(files) > maxDigestFiles {
		out.FilesTruncated = true
		files = files[:maxDigestFiles]
	}
	for _, f := range files {
		out.Files = append(out.Files, FileImpact{
			ResourceKey: f.ResourceKey, ResolvedPath: abbreviate(f.ResolvedPath),
			Path: abbreviate(f.Path), Reads: f.Reads, Writes: f.Writes, Deletes: f.Deletes, Unknowns: f.Unknowns,
			Turns: append([]int(nil), f.Turns...), Sensitive: f.Sensitive, LastEventID: f.LastEventID, LastLine: f.LastLine,
		})
	}
	failures := d.Failures
	if len(failures) > maxDigestFailures {
		out.FailuresTruncated = true
		failures = failures[len(failures)-maxDigestFailures:]
	}
	for _, f := range failures {
		command, _ := clip(f.Command, commandLimit)
		out.Failures = append(out.Failures, FailureDiagnostic{
			EventID: f.EventID, TurnID: f.TurnID, TurnIndex: f.TurnIndex, ToolName: f.ToolName, Command: command,
			Category: f.Category, Evidence: f.Evidence, Line: f.Line, Resolved: f.Resolved,
			ResolvedByEventID: f.ResolvedByEventID, ResolvedLine: f.ResolvedLine,
		})
	}
	return out
}

func phaseDTO(p analyze.PhaseCounts) PhaseCounts {
	return PhaseCounts{Explore: p.Explore, Mutate: p.Mutate, Verify: p.Verify, Git: p.Git, Other: p.Other}
}

func aroundTimeline(s model.Session, eventID string, limit int) (TimelinePage, error) {
	targetIdx := -1
	for i, event := range s.Events {
		if event.ID == eventID {
			targetIdx = i
			break
		}
	}
	if targetIdx < 0 {
		return TimelinePage{}, fmt.Errorf("event not found: %s", eventID)
	}
	// Always return a bounded window around the target. Extending all the way
	// to "latest" made jump-to-event paste hundreds of DOM nodes and stutter.
	span := pageLimit(limit)
	if span < 80 {
		span = 80
	}
	before := 10
	if before >= span {
		before = span / 4
	}
	start := targetIdx - before
	if start < 0 {
		start = 0
	}
	end := start + span
	if end > len(s.Events) {
		end = len(s.Events)
		start = end - span
		if start < 0 {
			start = 0
		}
	}
	// Keep the target inside the window even when clamped to the tail.
	if targetIdx >= end {
		end = targetIdx + 1
		start = end - span
		if start < 0 {
			start = 0
		}
	}
	if targetIdx < start {
		start = targetIdx
		end = start + span
		if end > len(s.Events) {
			end = len(s.Events)
		}
	}
	slice := s.Events[start:end]
	resolver := model.NewPathResolver(s)
	chosen := make([]Event, 0, len(slice))
	for _, event := range slice {
		chosen = append(chosen, eventDTO(event, previewLimit, resolver))
	}
	var oldest uint64
	if len(chosen) > 0 {
		oldest = chosen[0].Sequence
	}
	return TimelinePage{
		SessionID: s.ID,
		Events:    chosen,
		HasOlder:  start > 0,
		Oldest:    oldest,
		HasNewer:  end < len(s.Events),
	}, nil
}

func pageTimeline(s model.Session, before uint64, limit int) TimelinePage {
	limit = pageLimit(limit)
	events := s.Events
	end := len(events)
	hasNewer := false
	if before > 0 {
		// Events stay in source order; Sequence is a monotonic adapter cursor.
		end = sort.Search(len(events), func(i int) bool { return events[i].Sequence >= before })
		hasNewer = end < len(events)
	}
	start := 0
	hasOlder := false
	if end-start > limit {
		hasOlder = true
		start = end - limit
	}
	chosen := make([]Event, 0, end-start)
	resolver := model.NewPathResolver(s)
	for _, event := range events[start:end] {
		chosen = append(chosen, eventDTO(event, previewLimit, resolver))
	}
	var oldest uint64
	if len(chosen) > 0 {
		oldest = chosen[0].Sequence
	}
	return TimelinePage{
		SessionID: s.ID,
		Events:    chosen,
		HasOlder:  hasOlder,
		Oldest:    oldest,
		HasNewer:  hasNewer,
	}
}

func pageEvents(sessionID string, events []Event, before uint64, limit int) TimelinePage {
	limit = pageLimit(limit)
	chosen := events
	hasNewer := false
	if before > 0 {
		chosen = nil
		for _, event := range events {
			if event.Sequence < before {
				chosen = append(chosen, event)
			}
		}
		hasNewer = len(chosen) < len(events)
	}
	hasOlder := false
	if len(chosen) > limit {
		hasOlder = true
		chosen = chosen[len(chosen)-limit:]
	}
	var oldest uint64
	if len(chosen) > 0 {
		oldest = chosen[0].Sequence
	}
	return TimelinePage{SessionID: sessionID, Events: chosen, HasOlder: hasOlder, HasNewer: hasNewer, Oldest: oldest}
}

func pageLimit(limit int) int {
	if limit <= 0 {
		return defaultPageSize
	}
	if limit > maxPageSize {
		return maxPageSize
	}
	return limit
}

func eventDTO(event model.Event, limit int, resolver model.PathResolver) Event {
	dto := Event{
		ID: event.ID, Agent: event.Agent, TurnID: event.TurnID, Type: string(event.Type), Time: formatTime(event.Time),
		Sequence: event.Sequence, Line: event.Source.Line, Record: event.Source.Record, Projection: event.Projection(),
	}
	text, clipped := clip(event.Text, limit)
	dto.Text = text
	dto.Truncated = clipped
	if event.Tool != nil {
		input, inputClipped := clip(event.Tool.Input, limit)
		output, outputClipped := clip(event.Tool.Output, limit)
		tool := &Tool{
			CallID: event.Tool.CallID, Name: event.Tool.Name, Input: input, Output: output,
			State: string(event.Tool.State), StateEvidence: event.Tool.StateEvidence, ResultLine: event.Tool.ResultLine,
			Category: analyze.ClassifyTool(event.Tool),
		}
		if out := event.Tool.Outcome; out != nil {
			tool.Outcome = outcomeDTO(out)
		}
		for _, touch := range analyze.TouchesOf(event.Tool) {
			ref := resolver.Resolve(event, touch)
			tool.Paths = append(tool.Paths, PathTouch{Path: abbreviate(touch.Path), Direction: string(touch.Direction), ResourceKey: ref.Key, ResolvedPath: abbreviate(ref.ResolvedPath)})
		}
		dto.Tool = tool
		dto.Truncated = dto.Truncated || inputClipped || outputClipped
	}
	return dto
}

func clip(value string, limit int) (string, bool) {
	if limit <= 0 {
		return value, false
	}
	runes := []rune(value)
	if len(runes) <= limit {
		return value, false
	}
	return string(runes[:limit]) + "…", true
}

func formatTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.Format(time.RFC3339Nano)
}

func abbreviate(value string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" || value == "" {
		return value
	}
	home = filepath.Clean(home)
	if value == home {
		return "~"
	}
	prefix := home + string(filepath.Separator)
	return strings.ReplaceAll(value, prefix, "~"+string(filepath.Separator))
}
