package nativeui

import (
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

func sourceFilterFixture() *App {
	a := monitorFixture()
	claude := a.sessions[0]
	claude.ID, claude.Path, claude.Agent, claude.Objective = "claude-demo", "/sanitized/claude.jsonl", "claude", "Claude source task"
	a.sessions[0].Agent, a.sessions[0].Objective = "codex", "Codex source task"
	cursor := a.sessions[0]
	cursor.ID, cursor.Path, cursor.Agent, cursor.Objective = "cursor-demo", "/sanitized/cursor.jsonl", "cursor", "Cursor source task"
	a.sessions = append(a.sessions, claude, cursor)
	return a
}

func TestSessionSourceFilterPreservesSelectionAndOtherFilters(t *testing.T) {
	a := sourceFilterFixture()
	a.query, a.listFilter = "source task", "risk"
	selected, events := a.selected, append([]bindings.Event(nil), a.events...)
	tester := ui.NewTester(a.renderSessionSidebar, 272, 700)
	for _, text := range tester.Texts() {
		if text == "来源" {
			t.Fatal("source picker still has a redundant visible label")
		}
	}
	if !tester.HasText("Codex source task") || !tester.HasText("Claude source task") {
		t.Fatal("all sources should initially be visible")
	}
	if err := tester.Click("选择日志来源"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("Cursor") {
		t.Fatal("Cursor source is not selectable")
	}
	if err := tester.Click("Cursor"); err != nil {
		t.Fatal(err)
	}
	if a.listSource != "cursor" || tester.HasText("Claude source task") || !tester.HasText("Cursor source task") {
		t.Fatalf("Cursor filter failed: state %q texts %q", a.listSource, tester.Texts())
	}
	if err := tester.Click("选择日志来源"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Claude Code"); err != nil {
		t.Fatal(err)
	}
	if a.listSource != "claude" || tester.HasText("Codex source task") || !tester.HasText("Claude source task") || !tester.HasText("1 条会话 · 1 个项目") {
		t.Fatalf("source filter failed: state %q texts %q", a.listSource, tester.Texts())
	}
	if a.selected != selected || !reflect.DeepEqual(events, a.events) || a.query != "source task" || a.listFilter != "risk" {
		t.Fatal("source filtering changed the monitored session or another filter")
	}
	if err := tester.Click("选择日志来源"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("全部来源"); err != nil {
		t.Fatal(err)
	}
	if a.listSource != "" || !tester.HasText("Codex source task") || !tester.HasText("Claude source task") || !tester.HasText("Cursor source task") {
		t.Fatal("all sources not restored")
	}
	tester.Advance(time.Second)
	if tester.FramePending() {
		t.Fatal("source picker kept repainting")
	}
}

func TestSessionSourceEmptyStateClearsAllFilters(t *testing.T) {
	a := sourceFilterFixture()
	a.listSource, a.query, a.listFilter = "claude", "absent", "recent"
	tester := ui.NewTester(a.renderSessionSidebar, 272, 700)
	if !tester.HasText("没有找到匹配的会话") {
		t.Fatal("missing filter empty state")
	}
	if err := tester.Click("显示全部会话"); err != nil {
		t.Fatal(err)
	}
	if a.listSource != "" || a.query != "" || a.listFilter != "all" || !tester.HasText("3 条会话 · 1 个项目") {
		t.Fatal("clear filters retained source selection")
	}
	if a.selected != a.sessions[0].Path {
		t.Fatal("clearing filters changed the monitored session")
	}
}

func TestAgentSupportSettingsBrowseSource(t *testing.T) {
	for _, width := range []int{760, 980} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			a := sanitizedSettingsApp()
			a.view, a.settingsPage = viewSettings, settingsIndex
			a.query, a.listFilter = "absent", "risk"
			tester := ui.NewTester(a.renderSettings, width, 1000)
			for _, label := range []string{"日志来源", "Codex", "Claude Code", "Cursor", "3 个已接入", "查看 Codex 会话", "查看 Claude Code 会话", "查看 Cursor 会话"} {
				assertNativeControlWithinWindow(t, tester, label, float32(width), 1000)
			}
			if tester.HasText("OpenClaw") {
				t.Fatal("unimplemented source details should start collapsed")
			}
			if err := tester.Click("更多来源"); err != nil {
				t.Fatal(err)
			}
			for _, label := range []string{"OpenClaw", "Dsh", "Hermes", "Gemini CLI", "未接入"} {
				if !tester.HasText(label) {
					t.Fatalf("missing source support label %q", label)
				}
			}
			if err := tester.Click("查看 Claude Code 会话"); err != nil {
				t.Fatal(err)
			}
			if a.view != viewMonitor || a.listSource != "claude" || a.query != "" || a.listFilter != "all" || !a.showSessions {
				t.Fatalf("settings source navigation failed: view %d source %q", a.view, a.listSource)
			}
		})
	}
}

func TestAgentSourcesBelongToIndexMaintenance(t *testing.T) {
	a := sanitizedSettingsApp()
	a.settingsPage = settingsAppearance
	tester := ui.NewTester(a.renderSettings, 980, 850)
	if _, shown := tester.Find("查看 Claude Code 会话"); shown {
		t.Fatal("agent sources remain on the appearance page")
	}
	if err := tester.Click("索引维护"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("日志来源") || !tester.HasText("Claude Code") || !tester.HasText("本机索引") {
		t.Fatal("index maintenance lost agent sources or existing index controls")
	}
}

func TestSessionSourceRejectsUnsupportedAgents(t *testing.T) {
	a := sourceFilterFixture()
	a.setSessionSource("claude")
	a.setSessionSource("cursor")
	if a.listSource != "cursor" {
		t.Fatal("implemented source was rejected")
	}
	a.setSessionSource("claude")
	for _, id := range []string{"not-a-source", "openclaw"} {
		a.setSessionSource(id)
		if a.listSource != "claude" {
			t.Fatal("unsupported source was accepted")
		}
		a.view = viewSettings
		a.browseAgentSessions(id)
		if a.view != viewSettings || a.listSource != "claude" {
			t.Fatal("unsupported source changed navigation")
		}
	}
	if !matchesSessionSource(bindings.SessionSummary{Agent: "Codex"}, "codex") {
		t.Fatal("source matching should accept display capitalization")
	}
}

// Opt-in visual checks use only generated session metadata and message text.
func TestAgentSourcesAndReadableTimeSnapshots(t *testing.T) {
	if os.Getenv("AGENTLENS_CALM_PANELS_SNAPSHOT_DIR") == "" {
		t.Skip("set AGENTLENS_CALM_PANELS_SNAPSHOT_DIR for synthetic UI snapshots")
	}
	for _, theme := range []string{"light", "dark"} {
		a := sourceFilterFixture()
		a.theme = theme
		now := time.Now()
		for i := range a.events {
			a.events[i].Time = now.Add(time.Duration(i-len(a.events)+1) * 7 * time.Minute).Format(time.RFC3339)
		}
		for i := range a.sessions {
			a.sessions[i].UpdatedAt = now.Add(-time.Duration(i+1) * 2 * time.Hour).Format(time.RFC3339)
		}
		tester := ui.NewTester(a.viewContent, 1440, 900)
		tester.Advance(time.Second)
		calmSnapshot(t, tester, "sources-monitor-"+theme)
		for _, width := range []int{760, 980} {
			settings := sanitizedSettingsApp()
			settings.settingsPage, settings.theme = settingsIndex, theme
			panel := ui.NewTester(func(c *ui.Context) { settings.applyWorkbenchTheme(c); settings.renderSettings(c) }, width, 850)
			panel.Advance(time.Second)
			calmSnapshot(t, panel, fmt.Sprintf("sources-settings-%s-%d", theme, width))
		}
	}
}
