package nativeui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/amlun/agentlens/internal/attention"
	"github.com/amlun/agentlens/internal/guardrails"
)

type fakeNotificationPermissionBackend struct {
	starts  int
	resolve func(notificationPermissionStatus)
}

func (f *fakeNotificationPermissionBackend) Start(resolve func(notificationPermissionStatus)) {
	f.starts++
	f.resolve = resolve
}

func TestPermissionRequestStartsWithoutAttention(t *testing.T) {
	backend := &fakeNotificationPermissionBackend{}
	manager := newNotificationPermissionManager(backend, nil)
	manager.Start()
	if backend.starts != 1 {
		t.Fatalf("startup checks=%d, want one request without a note", backend.starts)
	}
	if manager.CanDeliver() {
		t.Fatal("delivery was allowed before permission resolved")
	}
	backend.resolve(notificationPermissionAuthorized)
	if !manager.CanDeliver() {
		t.Fatal("authorized permission did not enable delivery")
	}
}

func TestAuthorizedPermissionClearsPersistedDenial(t *testing.T) {
	ledger := filepath.Join(t.TempDir(), "attention.json")
	observer, err := attention.NewObserver(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if err := observer.MarkDenied(); err != nil {
		t.Fatal(err)
	}
	app := &App{attention: observer}
	backend := &fakeNotificationPermissionBackend{}
	app.notificationPermission = newNotificationPermissionManager(backend, app.notificationPermissionChanged)
	app.notificationPermission.Start()
	backend.resolve(notificationPermissionAuthorized)
	if observer.Preferences().Denied {
		t.Fatal("system authorization did not clear persisted denial")
	}
	reloaded, err := attention.NewObserver(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Preferences().Denied {
		t.Fatal("cleared denial was not persisted")
	}
}

func TestPermissionWaitingKeepsAttentionForRetry(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "codex.jsonl")
	ledger := filepath.Join(dir, "attention.json")
	observer, err := attention.NewObserver(ledger)
	if err != nil {
		t.Fatal(err)
	}
	rules := guardrails.DefaultRules()
	if _, err := observer.Scan(nil, rules); err != nil {
		t.Fatal(err)
	}
	rows := "{\"type\":\"turn_context\",\"payload\":{\"turn_id\":\"running\"}}\n" +
		"{\"type\":\"event_msg\",\"payload\":{\"type\":\"task_started\",\"turn_id\":\"running\"}}\n" +
		"{\"type\":\"token_usage_record\",\"payload\":{\"thread_token_usage\":{\"input_tokens\":1000000,\"output_tokens\":0}}}\n"
	if err := os.WriteFile(path, []byte(rows), 0600); err != nil {
		t.Fatal(err)
	}
	notes, err := observer.Scan([]string{path}, rules)
	if err != nil || len(notes) != 1 {
		t.Fatalf("new attention=%+v err=%v", notes, err)
	}
	app := &App{attention: observer}
	backend := &fakeNotificationPermissionBackend{}
	app.notificationPermission = newNotificationPermissionManager(backend, app.notificationPermissionChanged)
	app.notificationPermission.Start()
	if app.notificationPermission.CanDeliver() {
		t.Fatal("notification sent before system authorization")
	}
	if retry, err := observer.Scan([]string{path}, rules); err != nil || len(retry) != 1 || retry[0].ID != notes[0].ID {
		t.Fatalf("waiting permission lost its note: %+v err=%v", retry, err)
	}
	backend.resolve(notificationPermissionAuthorized)
	if !app.notificationPermission.CanDeliver() {
		t.Fatal("authorized permission did not release the pending note")
	}
}
