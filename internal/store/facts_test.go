package store

import (
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/adapter"
	"github.com/amlun/agentlens/internal/model"
)

func TestFactsPersistCoverageUsageModelsAndProgress(t *testing.T) {
	s := openStore(t)
	f := verifiedFixture()
	f.sess.Turns = []model.Turn{{ID: "a", Model: "model-a"}, {ID: "b", Model: "model-b"}, {ID: "c", Model: "model-a"}}
	f.sess.Coverage = model.Coverage{Records: 15, Ignored: 3, Unknown: 1, UnknownTypes: []string{"new_record"}}
	f.sess.Position = &model.SourcePosition{Offset: 900, Line: 15}
	f.sess.Usage.CacheWrite = 7
	f.sess.Usage.Reasoning = 8
	f.sess.Usage.Basis = "thread_snapshot"
	f.sess.Events[0].Time = time.Unix(100, 0)
	f.sess.Events[1].Time = time.Unix(200, 0)
	if _, _, err := s.IndexOne(f.sess, f.sum); err != nil {
		t.Fatal(err)
	}
	facts, ok, err := s.SessionFacts(f.sum.Path)
	if err != nil || !ok || facts.Records != 15 || facts.Unknown != 1 || facts.ParsedOffset != 900 || facts.ParsedLine != 15 || facts.CacheWriteTokens != 7 || facts.ReasoningTokens != 8 || facts.UsageBasis != "thread_snapshot" || len(facts.Models) != 2 || facts.ParserVersion != adapter.ParserVersion || facts.FirstEventAt == "" || facts.LastEventAt == "" {
		t.Fatalf("facts: %+v %v %v", facts, ok, err)
	}
	if err := s.Clear(); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.SessionFacts(f.sum.Path); err != nil || ok {
		t.Fatalf("clear left derived facts behind: %v %v", ok, err)
	}
}

func TestUnchangedSyncKeepsAnalyticsCache(t *testing.T) {
	s := openStore(t)
	f := verifiedFixture()
	o := newOpener(f)
	if _, err := s.SyncSessions(summaries(f), o.open); err != nil {
		t.Fatal(err)
	}
	if _, err := s.QueryAnalytics("", 0); err != nil {
		t.Fatal(err)
	}
	if len(s.analyticsCache) == 0 {
		t.Fatal("cache not primed")
	}
	if _, err := s.SyncSessions(summaries(f), o.open); err != nil {
		t.Fatal(err)
	}
	if len(s.analyticsCache) == 0 {
		t.Fatal("no-op scan invalidated aggregate cache")
	}
	if _, err := s.SyncSessions(nil, o.open); err != nil {
		t.Fatal(err)
	}
	if len(s.analyticsCache) != 0 {
		t.Fatal("pruning did not invalidate aggregate cache")
	}
}
