package store

import (
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/guardrails"
	"github.com/amlun/agentlens/internal/model"
)

func TestNoOpSyncDoesNotWriteAndStillPrunesAfterConcurrentUpdate(t *testing.T) {
	s := openStore(t)
	f := verifiedFixture()
	o := newOpener(f)
	if _, err := s.SyncSessions(summaries(f), o.open); err != nil {
		t.Fatal(err)
	}
	revision := s.AnalyticsRevision()
	if revision == 0 {
		t.Fatal("committed batch did not invalidate analytics revision")
	}
	var before, after int64
	s.db.QueryRow("SELECT total_changes()").Scan(&before)
	if _, err := s.SyncSessions(summaries(f), o.open); err != nil {
		t.Fatal(err)
	}
	s.db.QueryRow("SELECT total_changes()").Scan(&after)
	if after != before {
		t.Fatalf("unchanged scan wrote rows: %d -> %d", before, after)
	}
	if s.AnalyticsRevision() != revision {
		t.Fatal("unchanged scan invalidated analytics")
	}
	cur, err := s.openSync(nil, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.IndexOne(f.sess, f.sum); err != nil {
		t.Fatal(err)
	}
	if s.AnalyticsRevision() != revision+1 {
		t.Fatal("single-session commit did not invalidate analytics")
	}
	revision = s.AnalyticsRevision()
	if _, err := cur.Advance(o.open, 0); err != nil {
		t.Fatal(err)
	}
	if countRows(t, s, "sessions", f.sum.Path) != 1 {
		t.Fatal("stale removal deleted a concurrent write")
	}
	if s.AnalyticsRevision() != revision {
		t.Fatal("skipped stale removal invalidated analytics")
	}
	if _, err := s.SyncSessions(nil, o.open); err != nil {
		t.Fatal(err)
	}
	if countRows(t, s, "sessions", f.sum.Path) != 0 {
		t.Fatal("genuine removal skipped")
	}
	if s.AnalyticsRevision() != revision+1 {
		t.Fatal("deletion-only scan did not invalidate analytics")
	}
	revision = s.AnalyticsRevision()
	if err := s.Clear(); err != nil {
		t.Fatal(err)
	}
	if s.AnalyticsRevision() != revision+1 {
		t.Fatal("explicit clear did not invalidate analytics")
	}
}

func TestProgressWritePreservesDerivedRowsAndChecksBaseline(t *testing.T) {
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
	// A progress-only update must never rewrite either derived table.
	for _, table := range []string{"file_touches", "rule_findings"} {
		if _, err := s.db.Exec(`CREATE TRIGGER protect_` + table + ` BEFORE DELETE ON ` + table + ` BEGIN SELECT RAISE(ABORT,'derived rows rewritten'); END`); err != nil {
			t.Fatal(err)
		}
	}
	next := f.sum
	next.Size++
	next.UpdatedAt = next.UpdatedAt.Add(time.Second)
	f.sess.Position = &model.SourcePosition{Offset: next.Size, Line: 50}
	f.sess.Coverage.Records = 50
	f.sess.Coverage.Ignored = 45
	revision := s.AnalyticsRevision()
	ok, err := s.IndexProgress(f.sess, next, f.sum, fp)
	if err != nil || !ok {
		t.Fatalf("progress write failed: %v %v", ok, err)
	}
	if s.AnalyticsRevision() != revision+1 {
		t.Fatal("progress commit did not invalidate analytics")
	}
	revision = s.AnalyticsRevision()
	facts, ok, err := s.SessionFacts(f.sum.Path)
	if err != nil || !ok || facts.Records != 50 || facts.ParsedLine != 50 || facts.SourceSize != next.Size {
		t.Fatalf("progress facts not written: %+v %v", facts, err)
	}
	if ok, err := s.IndexProgress(f.sess, next, f.sum, fp); err != nil || ok {
		t.Fatalf("stale baseline was accepted: %v %v", ok, err)
	}
	if ok, err := s.IndexProgress(f.sess, next, next, "different-rules"); err != nil || ok {
		t.Fatalf("changed rule fingerprint was accepted: %v %v", ok, err)
	}
	// Unknown coverage changes can affect evaluation completeness.
	f.sess.Coverage.Unknown = 1
	if ok, err := s.IndexProgress(f.sess, next, next, fp); err != nil || ok {
		t.Fatalf("changed quality status was accepted: %v %v", ok, err)
	}
	if s.AnalyticsRevision() != revision {
		t.Fatal("rejected progress update invalidated analytics")
	}
	if _, _, err := s.IndexOne(f.sess, f.sum); err == nil {
		t.Fatal("synthetic trigger did not reject the full write")
	}
	if s.AnalyticsRevision() != revision {
		t.Fatal("failed transaction invalidated analytics")
	}
}
