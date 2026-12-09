package nativeui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/amlun/agentlens/internal/attention"
	"github.com/amlun/agentlens/internal/bindings"
	"github.com/amlun/agentlens/internal/guardrails"
	"github.com/egoist/mygo/ui"
)

func TestNotificationColdClickRoutesToStoredEvidence(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "synthetic.jsonl")
	ledger := filepath.Join(dir, "attention.json")
	observer, err := attention.NewObserver(ledger)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = observer.Scan(nil, guardrails.DefaultRules()); err != nil {
		t.Fatal(err)
	}
	data := []byte("{\"type\":\"user\",\"uuid\":\"synthetic-task\",\"sessionId\":\"synthetic\",\"message\":{\"content\":\"synthetic\"}}\n{\"type\":\"assistant\",\"uuid\":\"synthetic-reply\",\"sessionId\":\"synthetic\",\"message\":{\"content\":[{\"type\":\"text\",\"text\":\"synthetic\"}],\"stop_reason\":\"end_turn\"}}\n")
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	notes, err := observer.Scan([]string{path}, guardrails.DefaultRules())
	if err != nil || len(notes) != 1 {
		t.Fatalf("notes=%+v err=%v", notes, err)
	}
	observer, err = attention.NewObserver(ledger)
	if err != nil {
		t.Fatal(err)
	}
	app := &App{attention: observer, backend: bindings.NewApp(nil)}
	defer app.Close()
	app.notificationClick(notes[0].ID)
	if app.pendingNotification != notes[0].ID {
		t.Fatal("launch click was lost before window ready")
	}
	shown := false
	routeNotification(observer, app.pendingNotification, func() { shown = true }, func(path, id string) {
		// Exercise the same evidence-loading path used by openSessionAt.
		app.openSessionAt(path, id)
		if app.selected != path || app.selectedID != id || !app.timelinePaused || app.inspectorTab != inspectorEvent {
			t.Fatal("notification did not select the exact evidence")
		}
		page, event, err, valid := app.readWatchedSession(path, id, app.selectionTicket)
		if err != nil || !valid || event.ID != notes[0].EventID || len(page.Events) == 0 {
			t.Fatalf("could not locate evidence: %+v %v %v", event, err, valid)
		}
	})
	if !shown {
		t.Fatal("notification did not reveal the window")
	}
	routeNotification(observer, "unknown", func() { t.Fatal("unknown ID opened window") }, func(string, string) { t.Fatal("unknown ID opened session") })
}

func TestAttentionSettingsNarrowAndPersistent(t *testing.T) {
	ledger := filepath.Join(t.TempDir(), "ledger")
	observer, err := attention.NewObserver(ledger)
	if err != nil {
		t.Fatal(err)
	}
	app := &App{attention: observer}
	for _, width := range []float32{360, 760} {
		tester := ui.NewTester(app.renderAttentionSettings, int(width), 800)
		for _, label := range []string{"发送事中提醒", "任务结束时也提醒"} {
			assertNativeControlWithinWindow(t, tester, label, width, 800)
		}
		if err := tester.Click("任务结束时也提醒"); err != nil {
			t.Fatal(err)
		}
		next, err := attention.NewObserver(ledger)
		if err != nil {
			t.Fatal(err)
		}
		if next.Preferences().NotifyEnd != observer.Preferences().NotifyEnd {
			t.Fatal("setting was not persisted")
		}
	}
	if err := observer.MarkDenied(); err != nil {
		t.Fatal(err)
	}
	tester := ui.NewTester(app.renderAttentionSettings, 760, 800)
	if !tester.HasText("已在系统设置允许通知") {
		t.Fatal("permission denial recovery missing")
	}
}

func TestAttentionSettingsKeyboard(t *testing.T) {
	observer, err := attention.NewObserver(filepath.Join(t.TempDir(), "ledger"))
	if err != nil {
		t.Fatal(err)
	}
	app := &App{attention: observer}
	tester := ui.NewTester(app.renderAttentionSettings, 760, 800)
	tester.Key(0, ui.KeyTab)
	tester.Key(0, ui.KeySpace)
	if observer.Preferences().Enabled {
		t.Fatal("focused notification switch did not respond to Space")
	}
	tester.Key(0, ui.KeyTab)
	tester.Key(0, ui.KeySpace)
	if !observer.Preferences().NotifyEnd {
		t.Fatal("end switch was not reachable by Tab")
	}
}
