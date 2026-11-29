package store

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/guardrails"
	"github.com/amlun/agentlens/internal/model"
	"github.com/amlun/agentlens/internal/session"
)

func shell(id string, line uint64, command string, state model.OperationState) model.Event {
	input, _ := json.Marshal(map[string]string{"command": command})
	return model.Event{
		ID: id, Type: model.ToolEvent, TurnID: "t1",
		Source: model.SourceReference{Line: line},
		Tool:   &model.ToolOperation{Name: "shell", Input: string(input), State: state},
	}
}

func touch(id string, line uint64, name, path string, dir model.PathDirection, state model.OperationState) model.Event {
	input, _ := json.Marshal(map[string]string{"path": path})
	return model.Event{
		ID: id, Type: model.ToolEvent, TurnID: "t1",
		Source: model.SourceReference{Line: line},
		Tool: &model.ToolOperation{
			Name: name, Input: string(input), State: state,
			Paths: []model.PathTouch{{Path: path, Direction: dir}},
		},
	}
}

type fixture struct {
	sum  session.Summary
	sess model.Session
}

func noon(daysAgo int) time.Time {
	now := time.Now()
	return time.Date(now.Year(), now.Month(), now.Day(), 12, 0, 0, 0, now.Location()).AddDate(0, 0, -daysAgo)
}

func newFixture(name, cwd string, daysAgo int, size int64, usage model.Usage, events ...model.Event) fixture {
	path := "/logs/" + name + ".jsonl"
	return fixture{
		sum: session.Summary{
			ID: name, Agent: "codex", Path: path, CWD: cwd, Objective: "任务 " + name,
			Size: size, UpdatedAt: noon(daysAgo), Activity: "ended",
		},
		sess: model.Session{ID: name, Agent: "codex", Path: path, CWD: cwd, Usage: usage, Events: events},
	}
}

// verified: edits main.go and a passing test afterwards, also reads .env (P0).
func verifiedFixture() fixture {
	return newFixture("verified", "/work/alpha", 1, 100, model.Usage{Input: 1_000_000, CachedInput: 500_000, Output: 100_000},
		touch("e1", 3, "Write", "/work/alpha/main.go", model.PathWrite, model.Succeeded),
		touch("e2", 4, "Read", "/work/alpha/.env", model.PathRead, model.Succeeded),
		shell("e3", 5, "go test ./...", model.Succeeded),
	)
}

// unverified: edits main.go, a failed write touches main.go, no passing test.
func unverifiedFixture() fixture {
	return newFixture("unverified", "/work/beta", 2, 200, model.Usage{Input: 10_000, Output: 1_000},
		touch("u1", 2, "Write", "/work/alpha/main.go", model.PathWrite, model.Succeeded),
		touch("u2", 3, "Write", "/work/alpha/main.go", model.PathWrite, model.Failed),
		touch("u3", 4, "Write", "/etc/hosts", model.PathWrite, model.Succeeded),
	)
}

func readOnlyFixture() fixture {
	return newFixture("readonly", "/work/alpha", 20, 50, model.Usage{Input: 100, Output: 10},
		touch("r1", 2, "Read", "/work/alpha/README.md", model.PathRead, model.Succeeded),
	)
}

func openStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

type opener struct {
	mu    sync.Mutex
	files map[string]model.Session
	calls map[string]int
}

func newOpener(fs ...fixture) *opener {
	o := &opener{files: map[string]model.Session{}, calls: map[string]int{}}
	for _, f := range fs {
		o.files[f.sum.Path] = f.sess
	}
	return o
}

func (o *opener) open(path string) (model.Session, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.calls[path]++
	s, ok := o.files[path]
	if !ok {
		return model.Session{}, errors.New("unrecognized file")
	}
	return s, nil
}

func summaries(fs ...fixture) []session.Summary {
	out := make([]session.Summary, len(fs))
	for i, f := range fs {
		out[i] = f.sum
	}
	return out
}

func TestOpenCreatesSchemaAndMemoryWorks(t *testing.T) {
	for _, path := range []string{":memory:", filepath.Join(t.TempDir(), "sub", "index.db")} {
		s, err := Open(path)
		if err != nil {
			t.Fatalf("open %s: %v", path, err)
		}
		st, err := s.Status()
		if err != nil || st.IndexedSessions != 0 || st.DBPath != path {
			t.Fatalf("status %+v err %v", st, err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDefaultPathUnderUserConfigDir(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)
	t.Setenv("AppData", dir)
	got, err := DefaultPath()
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(got) != "index.db" || filepath.Base(filepath.Dir(got)) != "AgentLens" {
		t.Fatalf("unexpected default path %s", got)
	}
}

func TestSyncDoesNotClobberNewerInteractiveIndex(t *testing.T) {
	s := openStore(t)
	v := verifiedFixture()
	if _, err := s.SyncSessions(summaries(v), newOpener(v).open); err != nil {
		t.Fatal(err)
	}
	stale := v
	stale.sum.Size = v.sum.Size + 50
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := s.SyncSessions(summaries(stale), func(path string) (model.Session, error) {
			close(started)
			<-release
			return v.sess, nil
		})
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("sync did not start parsing")
	}
	rules, err := s.ListRules()
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range rules {
		if rule.ID == guardrails.RuleSensitiveCredentials {
			rule.Enabled = false
			if _, err := s.SaveRule(rule); err != nil {
				t.Fatal(err)
			}
		}
	}
	newer := v
	newer.sum.Size = v.sum.Size + 80
	newer.sum.UpdatedAt = time.Now()
	newer.sum.Objective = "interactive"
	if _, _, err := s.IndexOne(newer.sess, newer.sum); err != nil {
		t.Fatal(err)
	}
	var wantSize int64
	var wantFP string
	if err := s.db.QueryRow(`SELECT file_size, rules_fingerprint FROM sessions WHERE path = ?`, v.sum.Path).Scan(&wantSize, &wantFP); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var gotSize int64
	var gotFP, objective string
	if err := s.db.QueryRow(`SELECT file_size, rules_fingerprint, objective FROM sessions WHERE path = ?`, v.sum.Path).Scan(&gotSize, &gotFP, &objective); err != nil {
		t.Fatal(err)
	}
	if gotSize != wantSize || gotFP != wantFP || objective != "interactive" {
		t.Fatalf("stale sync overwrote interactive index: size %d (%d) fp %s (%s) objective %q", gotSize, wantSize, gotFP, wantFP, objective)
	}
}

func TestSyncPruneKeepsRowsCreatedOrUpdatedDuringSync(t *testing.T) {
	s := openStore(t)
	listed := verifiedFixture()
	gone := unverifiedFixture()
	kept := newFixture("kept", "/work/gamma", 3, 40, model.Usage{})
	if _, err := s.SyncSessions(summaries(listed, gone, kept), newOpener(listed, gone, kept).open); err != nil {
		t.Fatal(err)
	}
	fresh := readOnlyFixture()
	rescanned := listed
	rescanned.sum.Size = listed.sum.Size + 1
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := s.SyncSessions(summaries(rescanned), func(path string) (model.Session, error) {
			if path == listed.sum.Path {
				close(started)
				<-release
			}
			return listed.sess, nil
		})
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("sync did not start parsing")
	}
	if _, _, err := s.IndexOne(fresh.sess, fresh.sum); err != nil {
		t.Fatal(err)
	}
	updated := kept
	updated.sum.Size = kept.sum.Size + 9
	updated.sum.UpdatedAt = time.Now()
	if _, _, err := s.IndexOne(kept.sess, updated.sum); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	count := func(path string) int {
		t.Helper()
		var n int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM sessions WHERE path = ?`, path).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if count(fresh.sum.Path) != 1 {
		t.Fatal("session indexed during sync was pruned")
	}
	if count(kept.sum.Path) != 1 {
		t.Fatal("session updated during sync was pruned")
	}
	if count(gone.sum.Path) != 0 {
		t.Fatal("unchanged session missing from the scan was not pruned")
	}
	var size int64
	if err := s.db.QueryRow(`SELECT file_size FROM sessions WHERE path = ?`, kept.sum.Path).Scan(&size); err != nil {
		t.Fatal(err)
	}
	if size != updated.sum.Size {
		t.Fatalf("kept session size %d, want %d", size, updated.sum.Size)
	}
}

func TestSyncSomeStopsAfterLimitAndContinues(t *testing.T) {
	s := openStore(t)
	v, u, r := verifiedFixture(), unverifiedFixture(), readOnlyFixture()
	o := newOpener(v, u, r)
	more, err := s.SyncSome(summaries(v, u, r), o.open, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !more {
		t.Fatal("expected remaining sessions after one write")
	}
	cached, err := s.CachedSummaries()
	if err != nil {
		t.Fatal(err)
	}
	if len(cached) != 1 {
		t.Fatalf("indexed %+v", cached)
	}
	more, err = s.SyncSome(summaries(v, u, r), o.open, 2)
	if err != nil {
		t.Fatal(err)
	}
	if more {
		t.Fatal("batch should be finished")
	}
	cached, err = s.CachedSummaries()
	if err != nil {
		t.Fatal(err)
	}
	if len(cached) != 3 {
		t.Fatalf("indexed %+v", cached)
	}
}

func TestSyncCursorKeepsSessionsCreatedBetweenAdvances(t *testing.T) {
	s := openStore(t)
	listed := verifiedFixture()
	other := unverifiedFixture()
	fresh := readOnlyFixture()
	cur, err := s.OpenSync(summaries(listed, other))
	if err != nil {
		t.Fatal(err)
	}
	open := func(path string) (model.Session, error) {
		if path == listed.sum.Path {
			return listed.sess, nil
		}
		return other.sess, nil
	}
	more, err := cur.Advance(open, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !more {
		t.Fatal("expected the scan to continue")
	}
	if _, _, err := s.IndexOne(fresh.sess, fresh.sum); err != nil {
		t.Fatal(err)
	}
	more, err = cur.Advance(open, 0)
	if err != nil {
		t.Fatal(err)
	}
	if more {
		t.Fatal("scan should be finished")
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM sessions WHERE path = ?`, fresh.sum.Path).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatal("session indexed between sync batches was pruned")
	}
}

func TestSyncLetsInteractiveIndexBetweenFiles(t *testing.T) {
	s := openStore(t)
	v, u := verifiedFixture(), unverifiedFixture()
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := s.SyncSessions(summaries(v, u), func(path string) (model.Session, error) {
			if path == u.sum.Path {
				close(started)
				<-release
			}
			if path == v.sum.Path {
				return v.sess, nil
			}
			return u.sess, nil
		})
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("sync did not reach the second file")
	}
	cached, err := s.CachedSummaries()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := cached[v.sum.Path]; !ok {
		t.Fatal("first session was not committed before the next file was parsed")
	}
	interactive := make(chan error, 1)
	go func() {
		_, _, err := s.IndexOne(v.sess, v.sum)
		interactive <- err
	}()
	select {
	case err := <-interactive:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("interactive index waited for the rest of the sync")
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestSyncReportsProgress(t *testing.T) {
	s := openStore(t)
	v, u := verifiedFixture(), unverifiedFixture()
	o := newOpener(v, u)
	var events [][3]int // done, total, running(0/1)
	s.SetProgressHandler(func(done, total int, running, failed bool) {
		if failed {
			t.Errorf("successful sync reported failure at %d/%d", done, total)
		}
		flag := 0
		if running {
			flag = 1
		}
		events = append(events, [3]int{done, total, flag})
	})
	if _, err := s.SyncSessions(summaries(v, u), o.open); err != nil {
		t.Fatal(err)
	}
	if len(events) < 3 {
		t.Fatalf("expected start + per-file + finish, got %v", events)
	}
	if events[0] != [3]int{0, 2, 1} {
		t.Fatalf("start: %v", events[0])
	}
	last := events[len(events)-1]
	if last != [3]int{2, 2, 0} {
		t.Fatalf("finish: %v", last)
	}
	st, err := s.Status()
	if err != nil || st.Indexing || st.IndexTotal != 2 || st.IndexDone != 2 {
		t.Fatalf("idle status %+v %v", st, err)
	}
	// Unchanged sync should not report progress (nothing to reparse).
	events = nil
	if _, err := s.SyncSessions(summaries(v, u), o.open); err != nil {
		t.Fatal(err)
	}
	if len(events) != 0 {
		t.Fatalf("warm sync should stay quiet: %v", events)
	}
}

func TestSyncSkipsUnchangedFilesAndReparsesOnRuleChange(t *testing.T) {
	s := openStore(t)
	v, u := verifiedFixture(), unverifiedFixture()
	o := newOpener(v, u)

	first, err := s.SyncSessions(summaries(v, u), o.open)
	if err != nil {
		t.Fatal(err)
	}
	if o.calls[v.sum.Path] != 1 || o.calls[u.sum.Path] != 1 {
		t.Fatalf("first sync should parse each file once: %v", o.calls)
	}
	if first[v.sum.Path].RiskLevel != "p0" || first[v.sum.Path].FindingCount < 1 || first[v.sum.Path].Objective != "任务 verified" {
		t.Fatalf("indexed summary %+v", first[v.sum.Path])
	}
	if first[v.sum.Path].EstimatedCostUSD <= 0 {
		t.Fatalf("expected cost estimate: %+v", first[v.sum.Path])
	}
	cached, err := s.CachedSummaries()
	if err != nil {
		t.Fatal(err)
	}
	if cached[v.sum.Path] != first[v.sum.Path] || cached[u.sum.Path] != first[u.sum.Path] {
		t.Fatalf("CachedSummaries=%+v first=%+v", cached, first)
	}
	beforeCache := o.calls[v.sum.Path]
	if _, err := s.CachedSummaries(); err != nil {
		t.Fatal(err)
	}
	if o.calls[v.sum.Path] != beforeCache {
		t.Fatalf("CachedSummaries must not open session logs: %v", o.calls)
	}

	second, err := s.SyncSessions(summaries(v, u), o.open)
	if err != nil {
		t.Fatal(err)
	}
	if o.calls[v.sum.Path] != 1 || o.calls[u.sum.Path] != 1 {
		t.Fatalf("unchanged files must not be reparsed: %v", o.calls)
	}
	if second[v.sum.Path] != first[v.sum.Path] || second[u.sum.Path] != first[u.sum.Path] {
		t.Fatalf("cached summaries differ: %+v vs %+v", second, first)
	}

	// Changed file size triggers a reparse of only that file.
	v.sum.Size++
	if _, err := s.SyncSessions(summaries(v, u), o.open); err != nil {
		t.Fatal(err)
	}
	if o.calls[v.sum.Path] != 2 || o.calls[u.sum.Path] != 1 {
		t.Fatalf("size change should reparse one file: %v", o.calls)
	}

	// A rule change alters the fingerprint and re-evaluates every session.
	rules, err := s.ListRules()
	if err != nil {
		t.Fatal(err)
	}
	var sens guardrails.Rule
	for _, r := range rules {
		if r.ID == guardrails.RuleSensitiveCredentials {
			sens = r
		}
	}
	sens.Enabled = false
	if _, err := s.SaveRule(sens); err != nil {
		t.Fatal(err)
	}
	third, err := s.SyncSessions(summaries(v, u), o.open)
	if err != nil {
		t.Fatal(err)
	}
	if o.calls[v.sum.Path] != 3 || o.calls[u.sum.Path] != 2 {
		t.Fatalf("rule change should reparse everything: %v", o.calls)
	}
	if third[v.sum.Path].RiskLevel == "p0" {
		t.Fatalf("disabled rule should drop the p0 finding, got %+v", third[v.sum.Path])
	}
}

func TestSyncSkipParseKeepsRowsAndStillPrunesAbsentSessions(t *testing.T) {
	s := openStore(t)
	v, u := verifiedFixture(), unverifiedFixture()
	o := newOpener(v, u)
	if _, err := s.SyncSessions(summaries(v, u), o.open); err != nil {
		t.Fatal(err)
	}
	findings := countRows(t, s, "rule_findings", v.sum.Path)
	touches := countRows(t, s, "file_touches", v.sum.Path)
	if findings < 1 || touches < 1 {
		t.Fatalf("indexed fixture: findings=%d touches=%d", findings, touches)
	}
	changed := v
	changed.sum.Size = v.sum.Size + 50
	other := u
	other.sum.Size = u.sum.Size + 50
	parsed := o.calls[v.sum.Path]
	if _, err := s.SyncSessions(summaries(changed, other), o.open, v.sum.Path); err != nil {
		t.Fatal(err)
	}
	if o.calls[v.sum.Path] != parsed {
		t.Fatalf("skipParse path was parsed: %d -> %d", parsed, o.calls[v.sum.Path])
	}
	if o.calls[u.sum.Path] != 2 {
		t.Fatalf("other session should be parsed: %v", o.calls)
	}
	if got := countRows(t, s, "rule_findings", v.sum.Path); got != findings {
		t.Fatalf("findings: %d -> %d", findings, got)
	}
	if got := countRows(t, s, "file_touches", v.sum.Path); got != touches {
		t.Fatalf("touches: %d -> %d", touches, got)
	}
	if _, err := s.SyncSessions(summaries(u), o.open, v.sum.Path); err != nil {
		t.Fatal(err)
	}
	if got := countRows(t, s, "sessions", v.sum.Path); got != 0 {
		t.Fatalf("absent session should be pruned even if listed in skipParse: n=%d", got)
	}
	if got := countRows(t, s, "rule_findings", v.sum.Path); got != 0 {
		t.Fatalf("findings of pruned session: n=%d", got)
	}
	if got := countRows(t, s, "file_touches", v.sum.Path); got != 0 {
		t.Fatalf("touches of pruned session: n=%d", got)
	}
}

func countRows(t *testing.T, s *Store, table, path string) int {
	t.Helper()
	var column = "session_path"
	if table == "sessions" {
		column = "path"
	}
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE `+column+` = ?`, path).Scan(&n)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSyncPrunesRemovedSessionsAndToleratesCorruptFiles(t *testing.T) {
	s := openStore(t)
	v, u := verifiedFixture(), unverifiedFixture()
	o := newOpener(v, u)
	if _, err := s.SyncSessions(summaries(v, u), o.open); err != nil {
		t.Fatal(err)
	}

	bad := newFixture("bad", "/work/alpha", 0, 10, model.Usage{})
	// bad is deliberately unknown to the opener -> openFn errors.
	got, err := s.SyncSessions(summaries(v, bad), o.open)
	if err != nil {
		t.Fatalf("corrupt file must not abort the batch: %v", err)
	}
	if _, ok := got[v.sum.Path]; !ok {
		t.Fatal("healthy session missing from result")
	}
	if got[bad.sum.Path].RiskLevel != "unknown" || got[bad.sum.Path].IndexStatus != IndexFailed {
		t.Fatalf("corrupt file must stay explicitly unevaluated: %+v", got[bad.sum.Path])
	}
	callsBefore := o.calls[bad.sum.Path]
	if _, err := s.SyncSessions(summaries(v, bad), o.open); err != nil {
		t.Fatal(err)
	}
	if o.calls[bad.sum.Path] != callsBefore {
		t.Fatalf("corrupt file should not be reparsed while unchanged: %d -> %d", callsBefore, o.calls[bad.sum.Path])
	}

	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM sessions WHERE path = ?`, u.sum.Path).Scan(&n); err != nil || n != 0 {
		t.Fatalf("removed session should be pruned: n=%d err=%v", n, err)
	}
	for _, table := range []string{"file_touches", "rule_findings"} {
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE session_path = ?`, u.sum.Path).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%s rows of removed session should be pruned: n=%d err=%v", table, n, err)
		}
	}
	st, _ := s.Status()
	if st.IndexedSessions != 2 || st.LastSyncedAt == "" || st.TotalFindings < 1 {
		t.Fatalf("status %+v", st)
	}
}

func TestRulePersistenceValidationAndCustomRules(t *testing.T) {
	path := filepath.Join(t.TempDir(), "index.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defaults := guardrails.DefaultRules()
	rules, err := s.ListRules()
	if err != nil || len(rules) != len(defaults) {
		t.Fatalf("expected %d defaults, got %d err %v", len(defaults), len(rules), err)
	}
	for i := range defaults {
		if rules[i].ID != defaults[i].ID {
			t.Fatalf("canonical order broken at %d: %s", i, rules[i].ID)
		}
	}
	fp0 := guardrails.RulesFingerprint(rules)

	// Invalid regex on a custom rule is rejected with a Chinese message.
	_, err = s.SaveRule(guardrails.Rule{ID: "custom_x", Name: "x", Severity: "p1", Enabled: true, Target: "path_regex", Pattern: "([a-z"})
	if err == nil || !strings.Contains(err.Error(), "正则") {
		t.Fatalf("expected Chinese regex error, got %v", err)
	}

	// Built-in override: severity, threshold and enabled persist across reopen.
	budget := rules[6]
	if budget.ID != guardrails.RuleCostBudget {
		t.Fatalf("unexpected rule order: %s", budget.ID)
	}
	budget.Threshold = 5
	budget.Severity = "p1"
	if _, err := s.SaveRule(budget); err != nil {
		t.Fatal(err)
	}
	// Editing a built-in regex to an invalid one is rejected too.
	sens := rules[0]
	sens.Pattern = "(unclosed"
	if _, err := s.SaveRule(sens); err == nil {
		t.Fatal("expected invalid built-in pattern error")
	}
	// Custom rule.
	all, err := s.SaveRule(guardrails.Rule{Name: "生产部署目录", Severity: "p0", Enabled: true, Target: "path_regex", Pattern: `deploy/prod/`, ActionTemplate: "git diff deploy/prod"})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != len(defaults)+1 {
		t.Fatalf("expected one custom rule, got %d", len(all))
	}
	custom := all[len(all)-1]
	if custom.BuiltIn || custom.ID == "" || custom.Category != "custom" {
		t.Fatalf("custom rule %+v", custom)
	}
	if guardrails.RulesFingerprint(all) == fp0 {
		t.Fatal("fingerprint must change after rule edits")
	}
	s.Close()

	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	reopened, err := s.ListRules()
	if err != nil || len(reopened) != len(defaults)+1 {
		t.Fatalf("reopen got %d rules err %v", len(reopened), err)
	}
	if reopened[6].Threshold != 5 || reopened[6].Severity != "p1" {
		t.Fatalf("override lost: %+v", reopened[6])
	}
	if reopened[0].Pattern != defaults[0].Pattern {
		t.Fatal("rejected pattern must not persist")
	}

	after, err := s.DeleteCustomRule(custom.ID)
	if err != nil || len(after) != len(defaults) {
		t.Fatalf("delete custom: %d err %v", len(after), err)
	}
	if _, err := s.DeleteCustomRule(guardrails.RuleCostBudget); err == nil {
		t.Fatal("built-in rules cannot be deleted")
	}
	reset, err := s.ResetRules()
	if err != nil || reset[6].Threshold != defaults[6].Threshold || reset[6].Severity != defaults[6].Severity {
		t.Fatalf("reset %+v err %v", reset[6], err)
	}
	if guardrails.RulesFingerprint(reset) != fp0 {
		t.Fatal("reset must restore the default fingerprint")
	}
}

func TestQueryAnalyticsCacheIsolatesReturnedData(t *testing.T) {
	s := openStore(t)
	v := verifiedFixture()
	o := newOpener(v)
	if _, err := s.SyncSessions(summaries(v), o.open); err != nil {
		t.Fatal(err)
	}
	var want string
	// Exercise both the initial query and cache hits, including nested evidence.
	for i := 0; i < 3; i++ {
		d, err := s.QueryAnalytics("", 0)
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			want = string(data)
		} else if string(data) != want {
			t.Fatalf("caller mutation leaked into analytics cache: %s", data)
		}
		if len(d.Projects) == 0 || len(d.Daily) == 0 || len(d.Hotspots) == 0 || len(d.Findings) == 0 || len(d.Findings[0].EvidenceIDs) == 0 {
			t.Fatal("fixture must exercise all cached slices")
		}
		d.Projects[0].CWD = "~/display-only"
		d.Daily[0].Sessions = -1
		d.Hotspots[0].Path = "~/display-only"
		d.Findings[0].Title = "display-only"
		d.Findings[0].EvidenceIDs[0] = "display-only"
	}
}

func TestQueryAnalyticsAggregates(t *testing.T) {
	s := openStore(t)
	v, u, r := verifiedFixture(), unverifiedFixture(), readOnlyFixture()
	o := newOpener(v, u, r)
	if _, err := s.SyncSessions(summaries(v, u, r), o.open); err != nil {
		t.Fatal(err)
	}

	d, err := s.QueryAnalytics("", 0)
	if err != nil {
		t.Fatal(err)
	}
	if d.TotalSessions != 3 || d.MutatingSessions != 2 || d.VerifiedSessions != 1 {
		t.Fatalf("counts %+v", d)
	}
	if d.VerifiedSessionPath != "/logs/verified.jsonl" {
		t.Fatalf("verified session path %q", d.VerifiedSessionPath)
	}
	if d.VerificationRate != 0.5 {
		t.Fatalf("verification rate %v", d.VerificationRate)
	}
	if d.P0Sessions != 1 {
		t.Fatalf("p0 sessions %d", d.P0Sessions)
	}
	if d.TotalInputTokens != 1_010_100 || d.TotalCachedTokens != 500_000 || d.EstimatedCostUSD <= 0 || d.CacheSavedUSD <= 0 {
		t.Fatalf("usage totals %+v", d)
	}
	if d.CacheHitRatio <= 0.4 || d.CacheHitRatio > 0.5 {
		t.Fatalf("cache hit ratio %v", d.CacheHitRatio)
	}
	if len(d.Projects) != 2 || d.Projects[0].Project != "alpha" || d.Projects[0].Sessions != 2 || d.Projects[0].CWD != "/work/alpha" {
		t.Fatalf("projects %+v", d.Projects)
	}

	// Hotspot: main.go written in two sessions, one failed write.
	if len(d.Hotspots) == 0 || d.Hotspots[0].Path != "/work/alpha/main.go" {
		t.Fatalf("hotspots %+v", d.Hotspots)
	}
	h := d.Hotspots[0]
	if h.SessionsTouched != 2 || h.TotalWrites != 3 || h.AssociatedFailures != 1 || h.Project == "" || h.LatestSessionPath != v.sum.Path || h.LatestLine == 0 {
		t.Fatalf("hotspot %+v", h)
	}
	var env, hosts *HotspotFile
	for i := range d.Hotspots {
		switch d.Hotspots[i].Path {
		case "/work/alpha/.env":
			env = &d.Hotspots[i]
		case "/etc/hosts":
			hosts = &d.Hotspots[i]
		}
	}
	if env == nil || !env.Sensitive || env.OutsideWorkspace {
		t.Fatalf("env hotspot %+v", env)
	}
	if hosts == nil || !hosts.OutsideWorkspace {
		t.Fatalf("hosts hotspot %+v", hosts)
	}

	// Findings ordered p0 first.
	if len(d.Findings) == 0 || d.Findings[0].Severity != "p0" || d.Findings[0].RuleID != guardrails.RuleSensitiveCredentials {
		t.Fatalf("findings %+v", d.Findings)
	}
	f := d.Findings[0]
	if f.SessionPath != v.sum.Path || f.SessionID != "verified" || f.Project != "alpha" || f.FirstLine == 0 || f.Title == "" || f.UpdatedAt == "" || len(f.EvidenceIDs) == 0 {
		t.Fatalf("finding row %+v", f)
	}
	for i := 1; i < len(d.Findings); i++ {
		if rank(d.Findings[i-1].Severity) > rank(d.Findings[i].Severity) {
			t.Fatalf("findings not ordered by severity: %+v", d.Findings)
		}
	}

	// Daily buckets are chronological and include every session.
	if len(d.Daily) != 3 {
		t.Fatalf("daily %+v", d.Daily)
	}
	total := 0
	for i, b := range d.Daily {
		total += b.Sessions
		if i > 0 && d.Daily[i-1].Date >= b.Date {
			t.Fatalf("daily not chronological: %+v", d.Daily)
		}
	}
	if total != 3 || d.Daily[len(d.Daily)-1].P0Count < 1 {
		t.Fatalf("daily %+v", d.Daily)
	}

	// Days filter: drop the 20-day-old session; windows are filled with empty days.
	w, err := s.QueryAnalytics("", 7)
	if err != nil {
		t.Fatal(err)
	}
	if w.TotalSessions != 2 || w.DaysFilter != 7 || len(w.Projects) != 2 || w.Projects[0].Sessions != 2 {
		t.Fatalf("7-day window %+v", w)
	}
	if len(w.Daily) < 7 || len(w.Daily) > 8 {
		t.Fatalf("expected a filled 7-day window, got %d buckets", len(w.Daily))
	}
	if w.Daily[len(w.Daily)-1].Date != time.Now().Format("2006-01-02") {
		t.Fatalf("window must end today: %+v", w.Daily[len(w.Daily)-1])
	}

	// Project filter by name and by cwd; dropdown stays populated.
	for _, filter := range []string{"beta", "/work/beta"} {
		p, err := s.QueryAnalytics(filter, 0)
		if err != nil {
			t.Fatal(err)
		}
		if p.TotalSessions != 1 || p.ProjectFilter != filter || len(p.Projects) != 2 {
			t.Fatalf("filter %q: %+v", filter, p)
		}
		if p.VerificationRate != 0 || p.VerifiedSessions != 0 || p.MutatingSessions != 1 {
			t.Fatalf("filter %q rates: %+v", filter, p)
		}
	}
}

func TestVerificationRateEdgeCases(t *testing.T) {
	s := openStore(t)
	d, err := s.QueryAnalytics("", 0)
	if err != nil || d.VerificationRate != 0 || d.TotalSessions != 0 || d.Projects == nil {
		t.Fatalf("empty store: %+v err %v", d, err)
	}
	r := readOnlyFixture()
	o := newOpener(r)
	if _, err := s.SyncSessions(summaries(r), o.open); err != nil {
		t.Fatal(err)
	}
	d, _ = s.QueryAnalytics("", 0)
	if d.VerificationRate != 1.0 || d.MutatingSessions != 0 {
		t.Fatalf("no mutating sessions should yield 1.0: %+v", d)
	}
}

func TestIndexOneAndRebuild(t *testing.T) {
	s := openStore(t)
	v, u := verifiedFixture(), unverifiedFixture()
	o := newOpener(v, u)

	digest, eval, err := s.IndexOne(v.sess, v.sum)
	if err != nil {
		t.Fatal(err)
	}
	if digest.FilesModified != 1 || eval.RiskLevel != "p0" {
		t.Fatalf("digest %+v eval %s", digest, eval.RiskLevel)
	}
	// IndexOne leaves the row warm so a following sync does not reparse.
	if _, err := s.SyncSessions(summaries(v), o.open); err != nil {
		t.Fatal(err)
	}
	if o.calls[v.sum.Path] != 0 {
		t.Fatalf("IndexOne should warm the cache: %v", o.calls)
	}

	if _, err := s.SaveRule(guardrails.Rule{Name: "自定义", Severity: "p2", Enabled: true, Target: "command_regex", Pattern: "foo"}); err != nil {
		t.Fatal(err)
	}
	st, err := s.Rebuild(summaries(v, u), o.open)
	if err != nil {
		t.Fatal(err)
	}
	if st.IndexedSessions != 2 || o.calls[v.sum.Path] != 1 || o.calls[u.sum.Path] != 1 {
		t.Fatalf("rebuild status %+v calls %v", st, o.calls)
	}
	rules, _ := s.ListRules()
	if len(rules) != len(guardrails.DefaultRules())+1 {
		t.Fatal("rebuild must keep guardrail_rules intact")
	}
}

func TestConcurrentSyncAndReadsNeverBusy(t *testing.T) {
	s := openStore(t)
	v, u := verifiedFixture(), unverifiedFixture()
	o := newOpener(v, u)
	var wg sync.WaitGroup
	errs := make(chan error, 64)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				if _, err := s.SyncSessions(summaries(v, u), o.open); err != nil {
					errs <- err
				}
				if _, err := s.QueryAnalytics("", 0); err != nil {
					errs <- err
				}
				if _, err := s.ListRules(); err != nil {
					errs <- err
				}
				if _, _, err := s.IndexOne(v.sess, v.sum); err != nil {
					errs <- err
				}
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}

func TestSyncSessionsReportsFailedProgressWhenWriteCannotCommit(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	closed := false
	t.Cleanup(func() {
		if !closed {
			_ = s.Close()
		}
	})
	type call struct {
		done, total     int
		running, failed bool
	}
	var calls []call
	s.SetProgressHandler(func(done, total int, running, failed bool) {
		calls = append(calls, call{done, total, running, failed})
	})
	_, err = s.SyncSessions([]session.Summary{{
		Path: "missing.jsonl", ID: "s", UpdatedAt: time.Now(),
	}}, func(path string) (model.Session, error) {
		if closeErr := s.Close(); closeErr != nil {
			t.Errorf("close: %v", closeErr)
		}
		closed = true
		return model.Session{Path: path, Agent: "codex", ID: "s"}, nil
	})
	if err == nil {
		t.Fatal("expected the commit to fail after the database was closed")
	}
	if len(calls) == 0 {
		t.Fatal("expected progress callbacks")
	}
	last := calls[len(calls)-1]
	if last.running || !last.failed {
		t.Fatalf("failed batch reported as finished: %+v", calls)
	}
}

func TestClearDropsSessionsAndKeepsRules(t *testing.T) {
	s := openStore(t)
	v := verifiedFixture()
	o := newOpener(v)
	if _, err := s.SyncSessions(summaries(v), o.open); err != nil {
		t.Fatal(err)
	}
	rules, err := s.ListRules()
	if err != nil || len(rules) == 0 {
		t.Fatalf("rules before clear: %d %v", len(rules), err)
	}
	if err := s.Clear(); err != nil {
		t.Fatal(err)
	}
	st, err := s.Status()
	if err != nil || st.IndexedSessions != 0 || st.TotalFindings != 0 {
		t.Fatalf("after clear: %+v %v", st, err)
	}
	kept, err := s.ListRules()
	if err != nil || len(kept) != len(rules) {
		t.Fatalf("rules after clear: %d %v", len(kept), err)
	}
}

func rank(sev string) int {
	switch sev {
	case "p0":
		return 0
	case "p1":
		return 1
	}
	return 2
}
