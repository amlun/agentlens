package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"sort"
	"time"

	"github.com/amlun/agentlens/internal/model"
)

// SessionFacts is a small, rebuildable query projection, never a second copy
// of prompts/code/output and never a parser checkpoint. File version fields
// let consumers validate it against the source before trusting the cursor.
type SessionFacts struct {
	SourceSize       int64    `json:"sourceSize"`
	SourceMtimeNS    int64    `json:"sourceMtimeNs"`
	ParsedOffset     int64    `json:"parsedOffset"`
	ParsedLine       uint64   `json:"parsedLine"`
	EventCount       int      `json:"eventCount"`
	TurnCount        int      `json:"turnCount"`
	Records          int      `json:"records"`
	Ignored          int      `json:"ignored"`
	Unknown          int      `json:"unknown"`
	UnknownTypes     []string `json:"unknownTypes,omitempty"`
	ParseWarnings    int      `json:"parseWarnings"`
	Models           []string `json:"models,omitempty"`
	FirstEventAt     string   `json:"firstEventAt,omitempty"`
	LastEventAt      string   `json:"lastEventAt,omitempty"`
	CacheWriteTokens int64    `json:"cacheWriteTokens"`
	ReasoningTokens  int64    `json:"reasoningTokens"`
	UsageBasis       string   `json:"usageBasis"`
	ParserVersion    string   `json:"parserVersion"`
	AnalysisVersion  string   `json:"analysisVersion"`
	PricingVersion   string   `json:"pricingVersion"`
}

func sourceFacts(sess model.Session) SessionFacts {
	f := SessionFacts{EventCount: len(sess.Events), TurnCount: len(sess.Turns), Records: sess.Coverage.Records, Ignored: sess.Coverage.Ignored, Unknown: sess.Coverage.Unknown, UnknownTypes: append([]string(nil), sess.Coverage.UnknownTypes...), CacheWriteTokens: sess.Usage.CacheWrite, ReasoningTokens: sess.Usage.Reasoning, UsageBasis: sess.Usage.Basis}
	if sess.Position != nil {
		f.ParsedOffset = sess.Position.Offset
		f.ParsedLine = sess.Position.Line
	}
	models := map[string]bool{}
	for _, turn := range sess.Turns {
		if turn.Model != "" {
			models[turn.Model] = true
		}
	}
	for name := range models {
		f.Models = append(f.Models, name)
	}
	sort.Strings(f.Models)
	var first, last time.Time
	for _, event := range sess.Events {
		if event.Type == model.ParseWarning {
			f.ParseWarnings++
		}
		if !event.Time.IsZero() {
			if first.IsZero() || event.Time.Before(first) {
				first = event.Time
			}
			if last.IsZero() || event.Time.After(last) {
				last = event.Time
			}
		}
	}
	if !first.IsZero() {
		f.FirstEventAt = first.UTC().Format(time.RFC3339Nano)
	}
	if !last.IsZero() {
		f.LastEventAt = last.UTC().Format(time.RFC3339Nano)
	}
	return f
}

func (s *Store) SessionFacts(path string) (SessionFacts, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var data string
	err := s.db.QueryRowContext(context.Background(), `SELECT f.facts_json FROM session_facts f JOIN sessions s ON s.path=f.session_path WHERE s.path=?`, path).Scan(&data)
	if err == sql.ErrNoRows {
		return SessionFacts{}, false, nil
	}
	if err != nil {
		return SessionFacts{}, false, err
	}
	var facts SessionFacts
	if err = json.Unmarshal([]byte(data), &facts); err != nil {
		return facts, false, err
	}
	return facts, true, nil
}
