package attention

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amlun/agentlens/internal/adapter"
	"github.com/amlun/agentlens/internal/guardrails"
	"github.com/amlun/agentlens/internal/model"
)

func appendLog(t *testing.T, path string, rows ...string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.WriteString(strings.Join(rows, "\n") + "\n"); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
}
func request(id string) string {
	return fmt.Sprintf(`{"type":"user","uuid":%q,"sessionId":"synthetic","message":{"content":"SYNTHETIC_PRIVATE_PROMPT"}}`, id)
}
func complete(id string) string {
	return fmt.Sprintf(`{"type":"assistant","uuid":%q,"message":{"content":[{"type":"text","text":"SYNTHETIC_PRIVATE_RESULT"}],"stop_reason":"end_turn"}}`, id)
}
func observer(t *testing.T, path string) *Observer {
	t.Helper()
	o, err := NewObserver(path)
	if err != nil {
		t.Fatal(err)
	}
	return o
}
func scan(t *testing.T, o *Observer, paths []string, rules []guardrails.Rule) []Attention {
	t.Helper()
	n, err := o.Scan(paths, rules)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestStartupMultipleEndsAndPersistentClickTargets(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "synthetic.jsonl")
	ledger := filepath.Join(dir, "attention.json")
	appendLog(t, path, request("old"), complete("old-result"))
	o := observer(t, ledger)
	rules := guardrails.DefaultRules()
	if n := scan(t, o, []string{path}, rules); len(n) != 0 {
		t.Fatal("replayed history", n)
	}
	appendLog(t, path, request("one"), complete("one-result"), request("two"), complete("two-result"), request("three"))
	notes := scan(t, o, []string{path}, rules)
	if len(notes) != 2 || notes[0].TurnID != "one" || notes[1].TurnID != "two" {
		t.Fatalf("lost short turns before running snapshot: %+v", notes)
	}
	for _, n := range notes {
		if strings.Contains(n.Body, "PRIVATE") || strings.Contains(n.Body, path) || !strings.Contains(n.Body, "无法判断") {
			t.Fatalf("unsafe/inaccurate body: %q", n.Body)
		}
		if err := o.CompleteDelivery(n.ID); err != nil {
			t.Fatal(err)
		}
	}
	if n := scan(t, o, []string{path}, rules); len(n) != 0 {
		t.Fatal("duplicate poll", n)
	}
	o = observer(t, ledger)
	for _, n := range notes {
		target, ok := o.Lookup(n.ID)
		if !ok || target.EventID == "" || target.Path != path {
			t.Fatal("lost cold-start click mapping")
		}
		s, err := adapter.ParseFile(path)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, e := range s.Events {
			if e.ID == target.EventID && e.TurnID == target.TurnID {
				found = true
			}
		}
		if !found {
			t.Fatal("target is not original evidence")
		}
	}
	if n := scan(t, o, []string{path}, rules); len(n) != 0 {
		t.Fatal("restart duplicate", n)
	}
	appendLog(t, path, complete("three-result"))
	if n := scan(t, o, []string{path}, rules); len(n) != 1 || n[0].TurnID != "three" {
		t.Fatal("did not follow after restart", n)
	}
	info, err := os.Stat(ledger)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("private ledger mode", err)
	}
}

func TestNoEOFImplicitBoundaryOrPartialRecordCompletion(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "codex.jsonl")
	o := observer(t, filepath.Join(dir, "ledger"))
	rules := guardrails.DefaultRules()
	scan(t, o, nil, rules)
	appendLog(t, path, `{"type":"turn_context","payload":{"turn_id":"first"}}`, `{"type":"turn_context","payload":{"turn_id":"second"}}`)
	if n := scan(t, o, []string{path}, rules); len(n) != 0 {
		t.Fatal("implicit end is not explicit", n)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(`{"type":"event_msg","payload":{"type":"task_complete","turn_id":"second"}}`)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if n := scan(t, o, []string{path}, rules); len(n) != 0 {
		t.Fatal("partial record was completed", n)
	}
	appendLog(t, path, "")
	if n := scan(t, o, []string{path}, rules); len(n) != 1 || n[0].TurnID != "second" {
		t.Fatal("lost explicit complete record", n)
	}
}

func TestDestructionCostAndDisabledRules(t *testing.T) {
	s := model.Session{Agent: "codex", Usage: model.Usage{Input: 1_000_000}, Turns: []model.Turn{{ID: "turn", Status: "running"}}, Events: []model.Event{{ID: "danger", TurnID: "turn", Type: model.ToolEvent, Tool: &model.ToolOperation{Name: "exec_command", Input: `{"cmd":"rm -rf /tmp/SYNTHETIC_PRIVATE"}`, State: model.Pending}}}}
	rules := guardrails.DefaultRules()
	notes := attentionCandidates("private-path", s, rules, false)
	if len(notes) != 2 {
		t.Fatalf("expected immediate destruction and cost: %+v", notes)
	}
	for _, n := range notes {
		if strings.Contains(n.Body, "PRIVATE") || strings.Contains(n.Body, "rm -rf") || strings.Contains(n.Body, "private-path") {
			t.Fatal("leak", n)
		}
	}
	costID := notes[1].ID
	s.Events = append(s.Events, model.Event{ID: "later", TurnID: "turn", Type: model.AssistantMessage})
	later := attentionCandidates("private-path", s, rules, false)
	if later[1].ID != costID {
		t.Fatal("cost dedupe changed with evidence")
	}
	for i := range rules {
		rules[i].Enabled = false
	}
	if n := attentionCandidates("p", s, rules, false); len(n) != 0 {
		t.Fatal("disabled rules", n)
	}
}

func TestSettingsSuppressionAndDeniedSurviveRestart(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "claude.jsonl")
	ledger := filepath.Join(dir, "ledger")
	o := observer(t, ledger)
	rules := guardrails.DefaultRules()
	scan(t, o, nil, rules)
	p := o.Preferences()
	if !p.Enabled || p.NotifyEnd || p.Denied {
		t.Fatal("defaults", p)
	}
	p.Enabled = false
	if err := o.SetPreferences(p); err != nil {
		t.Fatal(err)
	}
	appendLog(t, path, request("disabled"), complete("disabled-result"))
	if n := scan(t, o, []string{path}, rules); len(n) != 0 {
		t.Fatal(n)
	}
	p.Enabled = true
	if err := o.SetPreferences(p); err != nil {
		t.Fatal(err)
	}
	appendLog(t, path, request("running"))
	if n := scan(t, o, []string{path}, rules); len(n) != 0 {
		t.Fatal("replayed suppressed end", n)
	}
	if err := o.MarkDenied(); err != nil {
		t.Fatal(err)
	}
	o = observer(t, ledger)
	if !o.Preferences().Denied {
		t.Fatal("denial lost")
	}
	scan(t, o, []string{path}, rules)
	appendLog(t, path, complete("running-result"))
	if n := scan(t, o, []string{path}, rules); len(n) != 0 {
		t.Fatal("denied", n)
	}
}

func TestCursorUnknownAndVerifiedEndOptIn(t *testing.T) {
	rows := strings.Join([]string{`{"role":"user","message":{"content":"<user_query>synthetic</user_query>"}}`, `{"role":"assistant","message":{"content":[{"type":"tool_use","name":"shell","input":{"command":"go test ./..."}}]}}`, `{"type":"turn_ended","status":"success"}`}, "\n")
	s, err := adapter.Parse(strings.NewReader(rows), "cursor.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	n := attentionCandidates("cursor.jsonl", s, guardrails.DefaultRules(), false)
	if len(n) != 1 || strings.Contains(n[0].Body, "已验证") || strings.Contains(n[0].Body, "已失败") {
		t.Fatalf("invented cursor tool outcome: %+v", n)
	}
	s = model.Session{Agent: "codex", Turns: []model.Turn{{ID: "verified", Status: "completed"}}, Events: []model.Event{{ID: "test", TurnID: "verified", Type: model.ToolEvent, Tool: &model.ToolOperation{Name: "exec_command", Input: `{"cmd":"go test ./..."}`, State: model.Succeeded}}, {ID: "end", TurnID: "verified", Type: model.Lifecycle, Text: "task_complete"}}}
	if n := attentionCandidates("p", s, guardrails.DefaultRules(), false); len(n) != 0 {
		t.Fatal("verified should be silent", n)
	}
	if n := attentionCandidates("p", s, guardrails.DefaultRules(), true); len(n) != 1 || !strings.Contains(n[0].Body, "已验证") {
		t.Fatal("end opt-in", n)
	}
}

func TestRunningHistoricalDangerIsSeenAndNewEvidenceIsNotCollapsed(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "codex.jsonl")
	o := observer(t, filepath.Join(dir, "ledger"))
	rules := guardrails.DefaultRules()
	danger := func(id string) string {
		return fmt.Sprintf(`{"type":"response_item","payload":{"type":"function_call","name":"exec_command","call_id":%q,"arguments":"{\"cmd\":\"rm -rf /tmp/SYNTHETIC\"}"}}`, id)
	}
	appendLog(t, path, `{"type":"turn_context","payload":{"turn_id":"running"}}`, danger("old"))
	if n := scan(t, o, []string{path}, rules); len(n) != 0 {
		t.Fatal("startup running danger was replayed", n)
	}
	appendLog(t, path, danger("new-one"), danger("new-two"))
	if n := scan(t, o, []string{path}, rules); len(n) != 2 {
		t.Fatal("distinct evidence in same task was collapsed", n)
	} else {
		for _, note := range n {
			if err := o.CompleteDelivery(note.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	for i := range rules {
		if rules[i].ID == guardrails.RuleDestructiveCommand {
			rules[i].Enabled = false
		}
	}
	appendLog(t, path, danger("disabled"))
	if n := scan(t, o, []string{path}, rules); len(n) != 0 {
		t.Fatal("disabled destructive rule", n)
	}
	for i := range rules {
		rules[i].Enabled = true
	}
	appendLog(t, path, `{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"synthetic"}]}}`)
	if n := scan(t, o, []string{path}, rules); len(n) != 0 {
		t.Fatal("re-enabled rule replayed old evidence", n)
	}
}

func TestUnknownFailedAndUnverifiedEnds(t *testing.T) {
	for _, status := range []string{"unknown", "failed", "aborted"} {
		s := model.Session{Agent: "cursor", Turns: []model.Turn{{ID: "t", Status: status}}, Events: []model.Event{{ID: "end", TurnID: "t", Type: model.Lifecycle, Text: "task_ended", Source: model.SourceReference{Record: "turn_ended"}}}}
		n := attentionCandidates("p", s, guardrails.DefaultRules(), false)
		if len(n) != 1 || strings.Contains(n[0].Body, "已验证") {
			t.Fatalf("%s: %+v", status, n)
		}
	}
	s := model.Session{Agent: "codex", Turns: []model.Turn{{ID: "t", Status: "completed"}}, Events: []model.Event{{ID: "edit", TurnID: "t", Type: model.ToolEvent, Tool: &model.ToolOperation{Name: "apply_patch", Input: "synthetic", State: model.Succeeded, Paths: []model.PathTouch{{Path: "synthetic.go", Direction: model.PathWrite}}}}, {ID: "end", TurnID: "t", Type: model.Lifecycle, Text: "task_complete"}}}
	rules := guardrails.DefaultRules()
	n := attentionCandidates("p", s, rules, false)
	if len(n) != 1 || !strings.Contains(n[0].Body, "未验证改动") {
		t.Fatal("unverified end missing", n)
	}
	for i := range rules {
		if rules[i].ID == guardrails.RuleUnverifiedChanges {
			rules[i].Enabled = false
		}
	}
	if n := attentionCandidates("p", s, rules, false); len(n) != 0 {
		t.Fatal("disabled unverified rule", n)
	}
}

func TestLedgerFailureNeverReturnsDeliverableNotes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "synthetic.jsonl")
	o := observer(t, filepath.Join(dir, "ledger"))
	scan(t, o, nil, guardrails.DefaultRules())
	o.path = dir // An atomic rename onto a directory must fail.
	appendLog(t, path, request("t"), complete("r"))
	notes, err := o.Scan([]string{path}, guardrails.DefaultRules())
	if err == nil || len(notes) != 0 {
		t.Fatalf("delivered without persistent mapping: %+v %v", notes, err)
	}
	if err := o.MarkDenied(); err == nil || !o.Preferences().Denied {
		t.Fatal("failed disk must not retry denied authorization")
	}
}

func TestUsageOnlyAppendAlertsBeforeEndAndCostDeduplicates(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "codex.jsonl")
	o := observer(t, filepath.Join(dir, "ledger"))
	rules := guardrails.DefaultRules()
	appendLog(t, path, `{"type":"turn_context","payload":{"turn_id":"running"}}`, `{"type":"event_msg","payload":{"type":"task_started","turn_id":"running"}}`)
	scan(t, o, []string{path}, rules)
	usage := `{"type":"token_usage_record","payload":{"thread_token_usage":{"input_tokens":1000000,"output_tokens":0}}}`
	appendLog(t, path, usage)
	n := scan(t, o, []string{path}, rules)
	if len(n) != 1 || !strings.Contains(n[0].Body, "估算") || n[0].TurnID != "running" {
		t.Fatal("usage-only cost did not alert running turn", n)
	}
	if err := o.CompleteDelivery(n[0].ID); err != nil {
		t.Fatal(err)
	}
	appendLog(t, path, usage)
	if n := scan(t, o, []string{path}, rules); len(n) != 0 {
		t.Fatal("cost replay", n)
	}
}

func TestUndeliveredAttentionRetriesUntilAcceptedOrDisabled(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "codex.jsonl")
	ledger := filepath.Join(dir, "ledger")
	o := observer(t, ledger)
	rules := guardrails.DefaultRules()
	appendLog(t, path, `{"type":"turn_context","payload":{"turn_id":"running"}}`, `{"type":"event_msg","payload":{"type":"task_started","turn_id":"running"}}`)
	scan(t, o, []string{path}, rules)
	appendLog(t, path, `{"type":"token_usage_record","payload":{"thread_token_usage":{"input_tokens":1000000,"output_tokens":0}}}`)
	notes := scan(t, o, []string{path}, rules)
	if len(notes) != 1 {
		t.Fatalf("new attention missing: %+v", notes)
	}
	// Simulate a transient system notification failure: no delivery acknowledgement.
	if retry := scan(t, o, []string{path}, rules); len(retry) != 1 || retry[0].ID != notes[0].ID {
		t.Fatalf("undelivered note was not retried: %+v", retry)
	}
	restarted := observer(t, ledger)
	if retry := scan(t, restarted, []string{path}, rules); len(retry) != 1 || retry[0].ID != notes[0].ID {
		t.Fatalf("undelivered note did not survive restart: %+v", retry)
	}
	if err := restarted.CompleteDelivery(notes[0].ID); err != nil {
		t.Fatal(err)
	}
	if retry := scan(t, restarted, []string{path}, rules); len(retry) != 0 {
		t.Fatalf("accepted note was retried: %+v", retry)
	}

	// A separate undelivered note is discarded when reminders are disabled.
	appendLog(t, path, `{"type":"turn_context","payload":{"turn_id":"next"}}`, `{"type":"event_msg","payload":{"type":"task_started","turn_id":"next"}}`, `{"type":"token_usage_record","payload":{"thread_token_usage":{"input_tokens":2000000,"output_tokens":0}}}`)
	disabled := scan(t, restarted, []string{path}, rules)
	if len(disabled) != 1 {
		t.Fatalf("second attention missing: %+v", disabled)
	}
	if err := restarted.UpdatePreferences(func(p *AttentionPreferences) { p.Enabled = false }); err != nil {
		t.Fatal(err)
	}
	if err := restarted.UpdatePreferences(func(p *AttentionPreferences) { p.Enabled = true }); err != nil {
		t.Fatal(err)
	}
	if retry := scan(t, restarted, []string{path}, rules); len(retry) != 0 {
		t.Fatalf("disabled reminder was replayed: %+v", retry)
	}
}

func TestUnreadableSourceDoesNotBlockOtherSessions(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "claude.jsonl")
	bad := filepath.Join(dir, "not-a-log")
	o := observer(t, filepath.Join(dir, "ledger"))
	rules := guardrails.DefaultRules()
	scan(t, o, nil, rules)
	appendLog(t, good, request("t"), complete("r"))
	if err := os.Mkdir(bad, 0700); err != nil {
		t.Fatal(err)
	}
	n, err := o.Scan([]string{bad, good}, rules)
	if err == nil || len(n) != 1 {
		t.Fatalf("source failure blocked healthy session: %+v %v", n, err)
	}
	if _, ok := observer(t, filepath.Join(dir, "ledger")).Lookup(n[0].ID); !ok {
		t.Fatal("healthy mapping not persisted")
	}
}

func TestPreferenceUpdatePreservesDenial(t *testing.T) {
	o := observer(t, filepath.Join(t.TempDir(), "ledger"))
	if err := o.MarkDenied(); err != nil {
		t.Fatal(err)
	}
	if err := o.UpdatePreferences(func(p *AttentionPreferences) { p.NotifyEnd = true }); err != nil {
		t.Fatal(err)
	}
	if !o.Preferences().Denied || !o.Preferences().NotifyEnd {
		t.Fatal("preference change overwrote permission state")
	}
}
