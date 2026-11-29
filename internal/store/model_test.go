package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/amlun/agentlens/internal/guardrails"
	"github.com/amlun/agentlens/internal/model"
)

func TestIndexPreservesEveryFileBeyondDisplayLimit(t *testing.T) {
	s := openStore(t)
	var events []model.Event
	for i := 0; i < 130; i++ {
		events = append(events, touch(fmt.Sprint(i), uint64(i+1), "Write", fmt.Sprintf("/work/demo/f%d.go", i), model.PathWrite, model.Succeeded))
	}
	f := newFixture("many", "/work/demo", 0, 100, model.Usage{}, events...)
	o := newOpener(f)
	if _, err := s.SyncSessions(summaries(f), o.open); err != nil {
		t.Fatal(err)
	}
	if got := countRows(t, s, "file_touches", f.sum.Path); got != 130 {
		t.Fatalf("expected 130 indexed files, got %d", got)
	}
}

func TestIndexResourceIdentityAcrossProjectsTurnsAndAliases(t *testing.T) {
	s := openStore(t)
	a := newFixture("a", "/work/a", 0, 100, model.Usage{}, touch("a", 1, "Write", "src/main.go", model.PathWrite, model.Succeeded), touch("a2", 2, "Write", "/work/a/src/main.go", model.PathWrite, model.Succeeded))
	b := newFixture("b", "/work/b", 0, 100, model.Usage{}, touch("b", 1, "Write", "src/main.go", model.PathWrite, model.Succeeded))
	b.sess.Events[0].TurnID = "nested"
	b.sess.Turns = []model.Turn{{ID: "nested", CWD: "/work/c"}}
	o := newOpener(a, b)
	if _, err := s.SyncSessions(summaries(a, b), o.open); err != nil {
		t.Fatal(err)
	}
	d, err := s.QueryAnalytics("", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Hotspots) != 2 {
		t.Fatalf("project files merged: %+v", d.Hotspots)
	}
	got := map[string]HotspotFile{}
	for _, h := range d.Hotspots {
		got[h.ResolvedPath] = h
	}
	if got["/work/a/src/main.go"].TotalWrites != 2 || got["/work/c/src/main.go"].TotalWrites != 1 || got["/work/c/src/main.go"].LatestEventID != "b" {
		t.Fatalf("wrong aliases or turn context: %+v", got)
	}
}

func TestFailedIndexRetriesAfterBackoffAndReportsCoverage(t *testing.T) {
	s := openStore(t)
	f := verifiedFixture()
	sums := summaries(f)
	if _, err := s.SyncSessions(sums, func(string) (model.Session, error) { return model.Session{}, errors.New("temporary read failure") }); err != nil {
		t.Fatal(err)
	}
	cached, err := s.CachedSummaries()
	if err != nil {
		t.Fatal(err)
	}
	if row := cached[f.sum.Path]; row.IndexStatus != IndexFailed || row.IndexError == "" || row.RiskLevel != "unknown" {
		t.Fatalf("failed parse presented as clean: %+v", row)
	}
	d, err := s.QueryAnalytics("", 0)
	if err != nil {
		t.Fatal(err)
	}
	if d.TotalSessions != 1 || d.FailedSessions != 1 || d.ReadySessions != 0 || d.VerificationRate != 0 {
		t.Fatalf("bad failed coverage: %+v", d)
	}
	o := newOpener(f)
	if _, err := s.SyncSessions(sums, o.open); err != nil {
		t.Fatal(err)
	}
	if o.calls[f.sum.Path] != 0 {
		t.Fatal("retry storm during backoff")
	}
	if _, err := s.db.Exec("UPDATE sessions SET retry_after_ns = 0"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SyncSessions(sums, o.open); err != nil {
		t.Fatal(err)
	}
	if o.calls[f.sum.Path] != 1 {
		t.Fatal("unchanged failed source was never retried")
	}
	d, err = s.QueryAnalytics("", 0)
	if err != nil {
		t.Fatal(err)
	}
	if d.FailedSessions != 0 || d.ReadySessions != 1 || d.P0Sessions != 1 {
		t.Fatalf("retry did not replace failed state: %+v", d)
	}
}

func TestFailedIndexStateSurvivesReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "index.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	f := verifiedFixture()
	if _, err := s.SyncSessions(summaries(f), func(string) (model.Session, error) { return model.Session{}, errors.New("temporary read failure") }); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	cached, err := s.CachedSummaries()
	if err != nil {
		t.Fatal(err)
	}
	if cached[f.sum.Path].IndexStatus != IndexFailed || cached[f.sum.Path].IndexError != "temporary read failure" {
		t.Fatalf("failed evidence state lost: %+v", cached[f.sum.Path])
	}
	o := newOpener(f)
	if _, err := s.SyncSessions(summaries(f), o.open); err != nil {
		t.Fatal(err)
	}
	if o.calls[f.sum.Path] != 0 {
		t.Fatal("persistent retry cooldown lost on reopen")
	}
}

func TestProcessingVersionInvalidatesUnchangedSource(t *testing.T) {
	s := openStore(t)
	f := verifiedFixture()
	o := newOpener(f)
	if _, err := s.SyncSessions(summaries(f), o.open); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("UPDATE sessions SET processing_fingerprint = 'previous-release'"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SyncSessions(summaries(f), o.open); err != nil {
		t.Fatal(err)
	}
	if o.calls[f.sum.Path] != 2 {
		t.Fatal("processing upgrade did not re-index")
	}
	if _, err := s.SyncSessions(summaries(f), o.open); err != nil {
		t.Fatal(err)
	}
	if o.calls[f.sum.Path] != 2 {
		t.Fatal("current processing version was not cached")
	}
}

func TestLateFailedReadCannotReplaceNewerSuccessfulIndex(t *testing.T) {
	s := openStore(t)
	f := verifiedFixture()
	fail := func(string) (model.Session, error) { return model.Session{}, errors.New("old failing read") }
	if _, err := s.SyncSessions(summaries(f), fail); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("UPDATE sessions SET retry_after_ns = 0"); err != nil {
		t.Fatal(err)
	}
	cur, err := s.openSync(summaries(f), false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.IndexOne(f.sess, f.sum); err != nil {
		t.Fatal(err)
	}
	if _, err := cur.Advance(fail, 0); err != nil {
		t.Fatal(err)
	}
	rows, err := s.CachedSummaries()
	if err != nil {
		t.Fatal(err)
	}
	if rows[f.sum.Path].IndexStatus != IndexReady || rows[f.sum.Path].RiskLevel != "p0" {
		t.Fatalf("late failure replaced interactive result: %+v", rows[f.sum.Path])
	}
}

func TestPartialEvidenceKeepsFindingsButCannotClaimVerification(t *testing.T) {
	s := openStore(t)
	f := verifiedFixture()
	f.sess.Coverage.Unknown = 1
	o := newOpener(f)
	if _, err := s.SyncSessions(summaries(f), o.open); err != nil {
		t.Fatal(err)
	}
	d, err := s.QueryAnalytics("", 0)
	if err != nil {
		t.Fatal(err)
	}
	if d.PartialSessions != 1 || d.ReadySessions != 0 || d.P0Sessions != 1 || len(d.Findings) == 0 || d.VerifiedSessions != 0 || d.VerificationRate != 0 {
		t.Fatalf("partial evidence mishandled: %+v", d)
	}
}

func TestSchemaUpgradeKeepsUserRulesAndRebuildsDerivedRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "index.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveRule(guardrails.Rule{ID: "custom_keep", Name: "keep me", Severity: "p1", Enabled: true, Target: "path_regex", Pattern: "custom"}); err != nil {
		t.Fatal(err)
	}
	f := verifiedFixture()
	if _, err := s.SyncSessions(summaries(f), newOpener(f).open); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("UPDATE meta SET value = '1' WHERE key = 'schema_version'"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	rules, err := s.ListRules()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, rule := range rules {
		if rule.ID == "custom_keep" {
			found = true
		}
	}
	if !found {
		t.Fatal("user rule lost during derived-index upgrade")
	}
	status, err := s.Status()
	if err != nil || status.IndexedSessions != 0 {
		t.Fatalf("derived rows not reset: %+v %v", status, err)
	}
}
