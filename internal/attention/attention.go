package attention

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/amlun/agentlens/internal/adapter"
	"github.com/amlun/agentlens/internal/analyze"
	"github.com/amlun/agentlens/internal/guardrails"
	"github.com/amlun/agentlens/internal/model"
	"github.com/amlun/agentlens/internal/tail"
)

// Attention contains private navigation data. Only Body may reach the OS.
type Attention struct {
	ID, Path, EventID, TurnID, Body string
	RuleID                          string
	OptIn                           bool
}
type AttentionPreferences struct {
	Enabled   bool
	NotifyEnd bool
	Denied    bool
}
type attentionState struct {
	Preferences AttentionPreferences
	Seen        map[string]Attention
}
type attentionLog struct {
	reader         *tail.Reader
	parser         adapter.StreamParser
	completeOffset int64
}

// Observer is independent of the selected session and derived index.
// Its local ledger survives index maintenance and is committed before delivery.
type Observer struct {
	mu      sync.Mutex
	scanMu  sync.Mutex
	path    string
	state   attentionState
	logs    map[string]*attentionLog
	started bool
}

func NewObserver(path string) (*Observer, error) {
	o := &Observer{path: path, logs: map[string]*attentionLog{}, state: attentionState{Preferences: AttentionPreferences{Enabled: true}, Seen: map[string]Attention{}}}
	data, err := os.ReadFile(path)
	if err == nil {
		if err = json.Unmarshal(data, &o.state); err != nil {
			return nil, err
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if o.state.Seen == nil {
		o.state.Seen = map[string]Attention{}
	}
	return o, nil
}
func (o *Observer) Preferences() AttentionPreferences {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.state.Preferences
}
func (o *Observer) SetPreferences(p AttentionPreferences) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	old := o.state.Preferences
	o.state.Preferences = p
	if err := o.save(); err != nil {
		o.state.Preferences = old
		return err
	}
	return nil
}
func (o *Observer) Lookup(id string) (Attention, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	n, ok := o.state.Seen[id]
	return n, ok
}
func (o *Observer) save() error {
	if err := os.MkdirAll(filepath.Dir(o.path), 0700); err != nil {
		return err
	}
	data, err := json.Marshal(o.state)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(o.path), ".attention-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), o.path)
}

// Scan establishes the first discovery's history baseline, then consumes every
// appended complete record. Neither EOF nor mtime supplies lifecycle evidence.
func (o *Observer) Scan(paths []string, rules []guardrails.Rule) ([]Attention, error) {
	o.scanMu.Lock()
	defer o.scanMu.Unlock()
	baseline := !o.started
	var pending []Attention
	var problems []error
	for _, path := range paths {
		log := o.logs[path]
		if log == nil {
			log = &attentionLog{reader: tail.New(path)}
			o.logs[path] = log
		}
		previousOffset := log.completeOffset
		allRules := append([]guardrails.Rule(nil), rules...)
		for i := range allRules {
			allRules[i].Enabled = true
		}
		observe := func(s model.Session, suppress bool) {
			prefs := o.Preferences()
			allowed := map[string]bool{}
			for _, n := range attentionCandidates(path, s, rules, prefs.NotifyEnd) {
				allowed[n.ID] = true
			}
			candidates := attentionCandidates(path, s, allRules, true)
			newEvidence := map[string]bool{}
			for _, e := range s.Events {
				newEvidence[e.ID] = e.Source.Offset >= previousOffset
			}
			o.mu.Lock()
			defer o.mu.Unlock()
			for _, n := range candidates {
				if _, ok := o.state.Seen[n.ID]; ok {
					continue
				}
				o.state.Seen[n.ID] = n
				isCost := n.ID == attentionID(path, n.TurnID, "cost", "")
				if (newEvidence[n.EventID] || isCost) && allowed[n.ID] && !baseline && !suppress && o.state.Preferences.Enabled && !o.state.Preferences.Denied {
					pending = append(pending, n)
				}
			}
		}
		readErr := func() error {
			reset := false
			result, err := log.reader.ReadEach(func(record tail.Record) error {
				reset = reset || record.Reset
				if record.Reset || record.Number == 1 || log.parser == nil {
					next, err := adapter.ParserFor(path, record.Raw)
					if err != nil {
						return err
					}
					log.parser = next
				}
				events, err := adapter.FeedAt(log.parser, record.Raw, record.Number, record.Offset, record.End)
				log.completeOffset = record.End
				if err != nil {
					return err
				}
				// Capture each explicit end before another task in the same poll.
				// This also binds session cost to the task present at that record.
				if !baseline && !reset {
					for _, e := range events {
						if explicitAttentionEnd(e) {
							snapshot, err := log.parser.Session()
							if err != nil && snapshot.Agent == "" {
								return err
							}
							observe(snapshot, false)
							log.parser.TakeChanges()
							break
						}
					}
				}
				return nil
			})
			if err != nil {
				return err
			}
			if log.parser != nil && result.Count > 0 {
				snapshot, err := log.parser.Session()
				if err != nil && snapshot.Agent == "" {
					return err
				}
				observe(snapshot, reset)
				log.parser.TakeChanges()
			}
			return nil
		}()
		if readErr != nil {
			problems = append(problems, readErr)
		}
	}
	// Suppressed conclusions are seen too: changing settings never replays history.
	o.mu.Lock()
	defer o.mu.Unlock()
	if err := o.save(); err != nil {
		return nil, err
	}
	o.started = true
	return pending, errors.Join(problems...)
}
func attentionID(path, turn, kind, event string) string {
	sum := sha256.Sum256([]byte(path + "\x00" + turn + "\x00" + kind + "\x00" + event))
	return "attention-" + hex.EncodeToString(sum[:])
}
func attentionCandidates(path string, s model.Session, rules []guardrails.Rule, notifyEnd bool) []Attention {
	agent := map[string]string{"codex": "Codex", "claude": "Claude Code", "cursor": "Cursor"}[s.Agent]
	if agent == "" {
		return nil
	}
	enabled := map[string]bool{}
	for _, r := range rules {
		enabled[r.ID] = r.Enabled && r.BuiltIn
	}
	var out []Attention
	add := func(turn, kind, event, body string) {
		if event != "" {
			keyEvent := event
			if kind == "cost" || kind == "end" {
				keyEvent = ""
			}
			ruleID := ""
			switch kind {
			case "destructive":
				ruleID = guardrails.RuleDestructiveCommand
			case "cost":
				ruleID = guardrails.RuleCostBudget
			}
			out = append(out, Attention{ID: attentionID(path, turn, kind, keyEvent), Path: path, EventID: event, TurnID: turn, Body: agent + " · " + body, RuleID: ruleID})
		}
	}
	// Evaluate destruction per event: guardrail findings cap their evidence list.
	for _, e := range s.Events {
		if enabled[guardrails.RuleDestructiveCommand] && e.TurnID != "" && e.Tool != nil {
			one := s
			one.Events = []model.Event{e}
			one.Signals = nil
			one.SignalsReady = false
			var destructiveRules []guardrails.Rule
			for _, r := range rules {
				if r.ID == guardrails.RuleDestructiveCommand {
					destructiveRules = append(destructiveRules, r)
				}
			}
			ev := guardrails.Evaluate(one, analyze.Digest{}, "running", destructiveRules)
			for _, f := range ev.Findings {
				if f.RuleID == guardrails.RuleDestructiveCommand {
					add(e.TurnID, "destructive", e.ID, "发现不可逆破坏命令，需要核查")
				}
			}
		}
	}
	endings := map[string]model.Event{}
	for _, e := range s.Events {
		if explicitAttentionEnd(e) {
			if _, ok := endings[e.TurnID]; !ok {
				endings[e.TurnID] = e
			}
		}
	}
	budget := 0.0
	for _, r := range rules {
		if r.ID == guardrails.RuleCostBudget && r.Enabled && r.BuiltIn {
			budget = r.Threshold
		}
	}
	cost := guardrails.EstimateCost(s.Usage, budget)
	if enabled[guardrails.RuleCostBudget] && cost.BudgetExceeded && len(s.Turns) > 0 {
		turn := s.Turns[len(s.Turns)-1]
		// Cost is a session estimate, not invented per-Turn token accounting.
		for i := len(s.Events) - 1; i >= 0; i-- {
			if s.Events[i].TurnID == turn.ID {
				add(turn.ID, "cost", s.Events[i].ID, fmt.Sprintf("单会话估算成本已达到预算 $%.2f，需要核查", cost.BudgetUSD))
				break
			}
		}
	}
	for _, review := range analyze.ComputeTurnReviews(s) {
		end, ok := endings[review.TurnID]
		if !ok {
			continue
		}
		reason := ""
		switch review.Status {
		case analyze.ReviewVerified:
			if notifyEnd {
				reason = "已验证"
			}
		case analyze.ReviewFailed:
			reason = "已失败"
		case analyze.ReviewMissingEvidence:
			reason = "缺少证据"
			for _, check := range review.Checks {
				if check.ID == "changes" && check.Status == analyze.ReviewMissingEvidence && check.EvidenceCount > 0 {
					reason = "未验证改动或工具结果缺少证据"
				}
			}
		case analyze.ReviewWaiting:
			reason = "已结束，但工具结果缺少证据"
		default:
			reason = "无法判断"
		}
		pureUnverified := false
		if review.Status == analyze.ReviewMissingEvidence {
			pure := true
			for _, c := range review.Checks {
				if c.ID == "parsing" || c.ID == "tool_results" && c.Status != analyze.ReviewVerified && c.EvidenceCount > 0 {
					pure = false
				}
			}
			pureUnverified = pure
			if pure && !enabled[guardrails.RuleUnverifiedChanges] {
				reason = ""
			}
		}
		if review.Status == analyze.ReviewVerified {
			for _, issue := range out {
				if issue.TurnID == review.TurnID {
					if issue.ID == attentionID(path, review.TurnID, "cost", "") {
						reason = "已验证；单会话估算成本已达到预算，需要核查"
						break
					}
					reason = "已验证；发现不可逆破坏命令，需要核查"
				}
			}
		}
		if reason != "" {
			add(review.TurnID, "end", end.ID, "任务结束："+reason)
			note := &out[len(out)-1]
			if pureUnverified {
				note.RuleID = guardrails.RuleUnverifiedChanges
			}
			if review.Status == analyze.ReviewVerified {
				note.OptIn = reason == "已验证"
				if !note.OptIn {
					note.RuleID = guardrails.RuleDestructiveCommand
					if reason == "已验证；单会话估算成本已达到预算，需要核查" {
						note.RuleID = guardrails.RuleCostBudget
					}
				}
			}
		}
	}
	return out
}
func explicitAttentionEnd(e model.Event) bool {
	if e.Type != model.Lifecycle || e.TurnID == "" {
		return false
	}
	switch e.Text {
	case "task_complete", "task_failed", "turn_aborted":
		return true
	case "task_ended":
		return e.Source.Record == "turn_ended"
	}
	return false
}

// MarkDenied never retries authorization in this process, even if disk fails.
func (o *Observer) MarkDenied() error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.state.Preferences.Denied = true
	return o.save()
}

// UpdatePreferences changes only the intended setting, preserving a concurrent
// system permission denial.
func (o *Observer) UpdatePreferences(change func(*AttentionPreferences)) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	old := o.state.Preferences
	change(&o.state.Preferences)
	if err := o.save(); err != nil {
		o.state.Preferences = old
		return err
	}
	return nil
}
