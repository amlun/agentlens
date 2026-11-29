package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestListReadsHeaderAndTailWithoutFullParse(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "2026", "11", "13", "rollout.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	var body strings.Builder
	body.WriteString("{\"type\":\"session_meta\",\"payload\":{\"session_id\":\"s1\",\"cwd\":\"/tmp/fixture\",\"cli_version\":\"0.164.0\"}}\n")
	body.WriteString("{\"type\":\"event_msg\",\"payload\":{\"type\":\"task_started\"}}\n")
	padding := strings.Repeat("{\"type\":\"response_item\",\"payload\":{\"type\":\"message\",\"role\":\"user\",\"content\":\"x\"}}\n", 20)
	body.WriteString(padding)
	body.WriteString("{\"type\":\"event_msg\",\"payload\":{\"type\":\"task_complete\"}}\n")
	if err := os.WriteFile(path, []byte(body.String()), 0600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}

	result, err := List(root, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Sessions) != 1 {
		t.Fatalf("sessions: %#v", result.Sessions)
	}
	got := result.Sessions[0]
	if got.ID != "s1" || got.CWD != "/tmp/fixture" || got.Version != "0.164.0" {
		t.Fatalf("meta: %#v", got)
	}
	if got.Freshness != "idle" || got.Activity != "ended" || got.Evidence != "task_complete" {
		t.Fatalf("status: %#v", got)
	}
	if got.Objective != "x" {
		t.Fatalf("objective: %q", got.Objective)
	}
}

func listOne(t *testing.T, body string) Summary {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "rollout.jsonl"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	result, err := List(root, time.Now())
	if err != nil || len(result.Sessions) != 1 {
		t.Fatalf("list: %v %#v", err, result.Sessions)
	}
	return result.Sessions[0]
}

func TestListObjectiveSkipsDeveloperAndInjectedContext(t *testing.T) {
	body := strings.Join([]string{
		`{"type":"session_meta","payload":{"session_id":"s","cwd":"/tmp/p"}}`,
		`{"type":"response_item","payload":{"type":"message","role":"developer","content":"SECRET POLICY do not leak"}}`,
		`{"type":"response_item","payload":{"type":"message","role":"system","content":"system prompt"}}`,
		`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context>\n<cwd>/tmp/p</cwd>\n</environment_context>"}]}}`,
		`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"  修复订单退款\n并发锁   并补充单测 "}]}}`,
		`{"type":"response_item","payload":{"type":"message","role":"user","content":"second prompt"}}`,
		"",
	}, "\n")
	got := listOne(t, body)
	if got.Objective != "修复订单退款 并发锁 并补充单测" || got.ID != "s" {
		t.Fatalf("summary: %#v", got)
	}
	if strings.Contains(got.Objective, "POLICY") {
		t.Fatalf("leaked developer message: %q", got.Objective)
	}
}

func TestListObjectiveFromItemCompletedUserMessage(t *testing.T) {
	body := strings.Join([]string{
		`{"type":"session_meta","payload":{"session_id":"meta","cwd":"/tmp/p","cli_version":"1"}}`,
		`{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","id":"u","content":[{"type":"text","text":"add retry to client"}]}}}`,
		"",
	}, "\n")
	got := listOne(t, body)
	if got.Objective != "add retry to client" || got.ID != "meta" || got.CWD != "/tmp/p" {
		t.Fatalf("summary: %#v", got)
	}
}

func TestListObjectiveClippedTo90Runes(t *testing.T) {
	body := `{"type":"session_meta","payload":{"session_id":"s"}}` + "\n" +
		`{"type":"response_item","payload":{"type":"message","role":"user","content":"` + strings.Repeat("长", 200) + `"}}` + "\n"
	got := listOne(t, body)
	if n := utf8.RuneCountInString(got.Objective); n != 90 || !strings.HasSuffix(got.Objective, "…") {
		t.Fatalf("objective %d runes: %q", n, got.Objective)
	}
}

func TestListObjectiveEmptyWithoutUserPrompt(t *testing.T) {
	got := listOne(t, `{"type":"session_meta","payload":{"session_id":"s"}}`+"\n")
	if got.Objective != "" || got.ID != "s" {
		t.Fatalf("summary: %#v", got)
	}
}

func TestListOrdersRecentlyWrittenFirst(t *testing.T) {
	root := t.TempDir()
	older := filepath.Join(root, "older.jsonl")
	newer := filepath.Join(root, "newer.jsonl")
	body := "{\"type\":\"session_meta\",\"payload\":{\"session_id\":\"s\",\"cwd\":\"/tmp/fixture\"}}\n"
	if err := os.WriteFile(older, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newer, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(older, past, past); err != nil {
		t.Fatal(err)
	}
	result, err := List(root, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Sessions) != 2 || result.Sessions[0].Path != newer {
		t.Fatalf("order: %#v", result.Sessions)
	}
}

func TestListReportsRecentWriteSeparatelyFromLogActivity(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "rollout.jsonl")
	body := "{\"type\":\"session_meta\",\"payload\":{\"session_id\":\"s\"}}\n{\"type\":\"event_msg\",\"payload\":{\"type\":\"task_started\"}}\n"
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	result, err := List(root, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	got := result.Sessions[0]
	if got.Freshness != "recent" || got.Activity != "started" || got.Evidence != "task_started" {
		t.Fatalf("status: %#v", got)
	}
}

func TestListReadsTaskStartedFromHeadWhenTailHasNoLifecycle(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "rollout.jsonl")
	var body strings.Builder
	body.WriteString("{\"type\":\"session_meta\",\"payload\":{\"session_id\":\"s\"}}\n")
	body.WriteString("{\"type\":\"event_msg\",\"payload\":{\"type\":\"task_started\"}}\n")
	filler := "{\"type\":\"response_item\",\"payload\":{\"type\":\"message\",\"role\":\"assistant\",\"content\":\"x\"}}\n"
	for body.Len() < 300*1024 {
		body.WriteString(filler)
	}
	if err := os.WriteFile(path, []byte(body.String()), 0600); err != nil {
		t.Fatal(err)
	}
	result, err := List(root, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	got := result.Sessions[0]
	if got.Activity != "started" || got.Evidence != "task_started" {
		t.Fatalf("head lifecycle: %#v", got)
	}
}

func TestListMiddleTaskCompleteBeatsHeadStarted(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "rollout.jsonl")
	var body strings.Builder
	body.WriteString("{\"type\":\"session_meta\",\"payload\":{\"session_id\":\"s\"}}\n")
	body.WriteString("{\"type\":\"event_msg\",\"payload\":{\"type\":\"task_started\"}}\n")
	filler := "{\"type\":\"response_item\",\"payload\":{\"type\":\"message\",\"role\":\"assistant\",\"content\":\"x\"}}\n"
	for body.Len() < 80*1024 {
		body.WriteString(filler)
	}
	body.WriteString("{\"type\":\"event_msg\",\"payload\":{\"type\":\"task_complete\"}}\n")
	completeAt := body.Len()
	for body.Len() < completeAt+tailBytes+32*1024 {
		body.WriteString(filler)
	}
	if completeAt <= headBytes || completeAt >= body.Len()-tailBytes {
		t.Fatalf("fixture did not place task_complete between head and tail: at %d size %d", completeAt, body.Len())
	}
	if err := os.WriteFile(path, []byte(body.String()), 0600); err != nil {
		t.Fatal(err)
	}
	result, err := List(root, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	got := result.Sessions[0]
	if got.Activity != "ended" || got.Evidence != "task_complete" {
		t.Fatalf("middle lifecycle: %#v", got)
	}
}

func TestListKeepsSummaryUntilSizeOrMtimeChanges(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "rollout.jsonl")
	write := func(marker string) {
		t.Helper()
		meta := `{"type":"session_meta","payload":{"session_id":"s1","cwd":"/tmp/fixture","cli_version":"0.164.0"}}`
		line := `{"type":"event_msg","payload":{"type":"` + marker + `"}}`
		if len(line) > 80 {
			t.Fatalf("line is %d bytes", len(line))
		}
		body := meta + "\n" + line + strings.Repeat(" ", 80-len(line)) + "\n"
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("task_complete")
	stamp := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	first, err := List(root, stamp.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Sessions) != 1 || first.Sessions[0].Activity != "ended" || first.Sessions[0].Freshness != "recent" {
		t.Fatalf("first: %#v", first.Sessions)
	}
	write("task_started")
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	cached, err := List(root, stamp.Add(3*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if cached.Sessions[0].Activity != "ended" || cached.Sessions[0].Evidence != "task_complete" {
		t.Fatalf("unchanged file was reread: %#v", cached.Sessions[0])
	}
	if cached.Sessions[0].Freshness != "idle" {
		t.Fatalf("freshness should follow now, got %q", cached.Sessions[0].Freshness)
	}
	if err := os.Chtimes(path, stamp.Add(time.Second), stamp.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	reread, err := List(root, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if reread.Sessions[0].Activity != "started" || reread.Sessions[0].Evidence != "task_started" {
		t.Fatalf("changed file kept the old summary: %#v", reread.Sessions[0])
	}
}

func TestOpenAnalyzesFixture(t *testing.T) {
	session, err := Open("../testdata/codex/runtime.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if session.Version != "0.164.0" || len(session.Signals) == 0 {
		t.Fatalf("session: %+v signals=%d", session.Usage, len(session.Signals))
	}
}
