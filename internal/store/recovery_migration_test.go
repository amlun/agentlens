package store

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/adapter"
	"github.com/amlun/agentlens/internal/analyze"
	"github.com/amlun/agentlens/internal/guardrails"
	"github.com/amlun/agentlens/internal/model"
)

func analysisFiveFingerprint(rulesFP string) string {
	return strings.Join([]string{adapter.ParserVersion, "5", guardrails.EvaluationVersion, guardrails.PricingVersion, rulesFP}, ":")
}

func TestAnalysisUpgradeRecomputesRecoveryForUnchangedLog(t *testing.T) {
	s := openStore(t)
	failed := shell("failed", 2, "go test ./pkg/example", model.Failed)
	passed := shell("passed", 3, "go test ./...", model.Succeeded)
	failed.Context, passed.Context = &model.EventContext{CWD: "/synthetic/one"}, &model.EventContext{CWD: "/synthetic/two"}
	f := newFixture("migration", "/synthetic/one", 0, 100, model.Usage{}, touch("write", 1, "Write", "main.go", model.PathWrite, model.Succeeded), failed, passed)
	rules, err := s.ListRules()
	if err != nil {
		t.Fatal(err)
	}
	fp := guardrails.RulesFingerprint(rules)
	// Seed the old analysis result: a success from another directory used to
	// count as recovery and suppress the unverified-changes finding.
	legacy := analyze.ComputeDigest(f.sess)
	legacy.UnresolvedFailures, legacy.ResolvedFailures = 0, 1
	legacy.Failures[0].Resolved, legacy.Failures[0].ResolvedByEventID, legacy.Failures[0].ResolvedLine = true, passed.ID, passed.Source.Line
	if err := s.IndexPrepared(f.sess, f.sum, legacy, guardrails.Evaluate(f.sess, legacy, f.sum.Activity, rules), fp); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("UPDATE sessions SET processing_fingerprint=? WHERE path=?", analysisFiveFingerprint(fp), f.sum.Path); err != nil {
		t.Fatal(err)
	}
	facts, ok, err := s.SessionFacts(f.sum.Path)
	if err != nil || !ok {
		t.Fatalf("missing legacy facts: %v", err)
	}
	facts.AnalysisVersion = "5"
	rawFacts, err := json.Marshal(facts)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("UPDATE session_facts SET facts_json=? WHERE session_path=?", string(rawFacts), f.sum.Path); err != nil {
		t.Fatal(err)
	}
	before, err := s.QueryAnalytics("", 0)
	if err != nil || before.VerifiedSessions != 1 || before.UnresolvedFailures != 0 {
		t.Fatalf("incorrect legacy baseline: %+v / %v", before, err)
	}
	opener := newOpener(f)
	if _, err := s.SyncSessions(summaries(f), opener.open); err != nil {
		t.Fatal(err)
	}
	if opener.calls[f.sum.Path] != 1 {
		t.Fatal("analysis upgrade did not re-open the unchanged source")
	}
	after, err := s.QueryAnalytics("", 0)
	if err != nil || after.VerifiedSessions != 0 || after.UnresolvedFailures != 1 {
		t.Fatalf("stale recovery survived upgrade: %+v / %v", after, err)
	}
	var resolved, unresolved, findings int
	if err := s.db.QueryRow("SELECT resolved_failures,unresolved_failures FROM sessions WHERE path=?", f.sum.Path).Scan(&resolved, &unresolved); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRow("SELECT COUNT(*) FROM rule_findings WHERE session_path=? AND rule_id='unverified_changes'", f.sum.Path).Scan(&findings); err != nil {
		t.Fatal(err)
	}
	if resolved != 0 || unresolved != 1 || findings != 1 {
		t.Fatalf("derived rows not migrated: resolved=%d unresolved=%d findings=%d", resolved, unresolved, findings)
	}
	facts, ok, err = s.SessionFacts(f.sum.Path)
	if err != nil || !ok || facts.AnalysisVersion != analyze.AnalysisVersion || facts.AnalysisVersion == "5" || facts.ParserVersion != adapter.ParserVersion || facts.SourceSize != f.sum.Size || facts.SourceMtimeNS != mtimeNS(f.sum.UpdatedAt) {
		t.Fatalf("incorrect migrated facts: %+v / %v", facts, err)
	}
	if _, err := s.SyncSessions(summaries(f), opener.open); err != nil {
		t.Fatal(err)
	}
	if opener.calls[f.sum.Path] != 1 {
		t.Fatal("current analysis was not cached")
	}
}

func TestProgressWriteRejectsPreviousProcessingVersion(t *testing.T) {
	for _, version := range []string{"parser", "analysis"} {
		t.Run(version, func(t *testing.T) {
			s := openStore(t)
			f := verifiedFixture()
			if _, _, err := s.IndexOne(f.sess, f.sum); err != nil {
				t.Fatal(err)
			}
			rules, err := s.ListRules()
			if err != nil {
				t.Fatal(err)
			}
			fp := guardrails.RulesFingerprint(rules)
			legacyFP := analysisFiveFingerprint(fp)
			if version == "parser" {
				legacyFP = strings.Join([]string{"15", analyze.AnalysisVersion, guardrails.EvaluationVersion, guardrails.PricingVersion, fp}, ":")
			}
			if _, err := s.db.Exec("UPDATE sessions SET processing_fingerprint=? WHERE path=?", legacyFP, f.sum.Path); err != nil {
				t.Fatal(err)
			}
			next := f.sum
			next.Size++
			next.UpdatedAt = next.UpdatedAt.Add(time.Second)
			f.sess.Position = &model.SourcePosition{Offset: next.Size, Line: 20}
			if ok, err := s.IndexProgress(f.sess, next, f.sum, fp); err != nil || ok {
				t.Fatalf("progress write reused obsolete processing version: %v / %v", ok, err)
			}
			var size int64
			if err := s.db.QueryRow("SELECT file_size FROM sessions WHERE path=?", f.sum.Path).Scan(&size); err != nil || size != f.sum.Size {
				t.Fatalf("rejected progress changed the source baseline: %d / %v", size, err)
			}
		})
	}
}

func TestCursorParserUpgradeReindexesRecordedErrorForUnchangedLog(t *testing.T) {
	s := openStore(t)
	source := strings.Join([]string{
		`{"role":"user","message":{"content":"Synthetic task"}}`,
		`{"type":"turn_ended","status":"error","error":"Synthetic task failure"}`,
	}, "\n") + "\n"
	f := newFixture("cursor-upgrade", "/synthetic/project", 0, int64(len(source)), model.Usage{})
	f.sum.Agent = "cursor"
	parsed, err := adapter.Parse(strings.NewReader(source), f.sum.Path)
	if err != nil {
		t.Fatal(err)
	}
	f.sess = parsed
	legacy := parsed
	legacy.Events = nil
	for _, event := range parsed.Events {
		if event.Source.Record != "turn_ended/error" {
			legacy.Events = append(legacy.Events, event)
		}
	}
	if _, _, err := s.IndexOne(legacy, f.sum); err != nil {
		t.Fatal(err)
	}
	rules, err := s.ListRules()
	if err != nil {
		t.Fatal(err)
	}
	legacyFP := strings.Join([]string{"15", analyze.AnalysisVersion, guardrails.EvaluationVersion, guardrails.PricingVersion, guardrails.RulesFingerprint(rules)}, ":")
	if _, err := s.db.Exec("UPDATE sessions SET processing_fingerprint=? WHERE path=?", legacyFP, f.sum.Path); err != nil {
		t.Fatal(err)
	}
	facts, ok, err := s.SessionFacts(f.sum.Path)
	if err != nil || !ok || facts.EventCount != 2 {
		t.Fatalf("incorrect old parser baseline: %+v / %v", facts, err)
	}
	facts.ParserVersion = "15"
	raw, err := json.Marshal(facts)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("UPDATE session_facts SET facts_json=? WHERE session_path=?", string(raw), f.sum.Path); err != nil {
		t.Fatal(err)
	}
	calls := 0
	open := func(path string) (model.Session, error) {
		calls++
		return adapter.Parse(strings.NewReader(source), path)
	}
	if _, err := s.SyncSessions(summaries(f), open); err != nil {
		t.Fatal(err)
	}
	facts, ok, err = s.SessionFacts(f.sum.Path)
	if err != nil || !ok || calls != 1 || facts.EventCount != 3 || facts.ParserVersion != adapter.ParserVersion || facts.ParserVersion == "15" || facts.SourceSize != f.sum.Size || facts.SourceMtimeNS != mtimeNS(f.sum.UpdatedAt) {
		t.Fatalf("unchanged log lost its error after parser upgrade: calls=%d facts=%+v / %v", calls, facts, err)
	}
	if _, err := s.SyncSessions(summaries(f), open); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatal("upgraded parser result was not cached")
	}
}
