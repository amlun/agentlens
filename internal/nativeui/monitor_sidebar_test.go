package nativeui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

func TestSessionSidebarLongListStaysInsideViewport(t *testing.T) {
	for _, width := range []int{200, 272} {
		for _, scale := range []float32{1, 1.5} {
			t.Run(fmt.Sprintf("width=%d/scale=%g", width, scale), func(t *testing.T) {
				app := monitorFixture()
				app.sessions = nil
				for i := range 40 {
					app.sessions = append(app.sessions, bindings.SessionSummary{
						ID: fmt.Sprintf("sidebar-%02d", i), Path: fmt.Sprintf("/sanitized/sidebar-%02d.jsonl", i),
						CWD:       "/sanitized/" + strings.Repeat("long-project-name-", 8),
						Objective: fmt.Sprintf("会话 %02d %s", i, strings.Repeat("合成长标题", 20)),
						UpdatedAt: time.Date(2026, time.December, 1, 12, i, 0, 0, time.UTC).Format(time.RFC3339),
						Activity:  "completed", RiskLevel: "p1",
					})
				}
				app.selected = app.sessions[len(app.sessions)-1].Path
				tester := ui.NewTester(func(c *ui.Context) {
					app.applyWorkbenchTheme(c)
					app.renderSessionSidebar(c)
				}, width, 420)
				tester.SetPreferences(ui.Preferences{TextScale: scale, ReduceMotion: true})
				tester.Move(float32(width-1), 0)
				tester.Advance(time.Second)
				header, _ := tester.Find("选择日志来源")
				viewport := monitorAssertRect(t, tester, "会话列表", float32(width))
				if viewport.Y <= header.Y+header.H || viewport.Y+viewport.H > 420.5 || viewport.H < 40 {
					t.Fatalf("list escaped the available sidebar height: header=%+v viewport=%+v", header, viewport)
				}
				first := monitorWorkbenchCompactReach(t, tester, "会话列表", "打开会话 sidebar-39")
				title := monitorAssertRect(t, tester, shortSessionTitle(app.sessions[39]), float32(width))
				if title.X < first.X || title.X+title.W > first.X+first.W {
					t.Fatalf("long session title escaped its row: title=%+v row=%+v", title, first)
				}
				calmSnapshot(t, tester, fmt.Sprintf("session-sidebar-%d-scale-%g", width, scale))
				monitorWorkbenchCompactReach(t, tester, "会话列表", "展开另外 35 条历史会话")
				monitorWorkbenchCompactClick(t, tester, "展开另外 35 条历史会话")
				tester.Scroll(viewport.X+viewport.W/2, viewport.Y+viewport.H/2, 0, 100000)
				tester.Advance(time.Second)
				last := monitorWorkbenchCompactReach(t, tester, "会话列表", "打开会话 sidebar-00")
				if last.H < first.H-.5 {
					t.Fatalf("expanding history compressed session rows: first=%+v last=%+v", first, last)
				}
				if after, _ := tester.Find("选择日志来源"); after != header {
					t.Fatalf("scrolling sessions moved the fixed header: before=%+v after=%+v", header, after)
				}
				calmSnapshot(t, tester, fmt.Sprintf("session-sidebar-%d-scale-%g-expanded", width, scale))
				monitorWorkbenchCompactReach(t, tester, "会话列表", "收起历史会话")
				monitorWorkbenchCompactClick(t, tester, "收起历史会话")
				monitorWorkbenchCompactReach(t, tester, "会话列表", "打开会话 sidebar-39")
				if _, ok := tester.Find("打开会话 sidebar-00"); ok {
					t.Fatal("collapsing history retained hidden session rows")
				}
			})
		}
	}
}

func TestSessionSidebarMultipleProjectsRemainReachableAfterResize(t *testing.T) {
	app := monitorFixture()
	app.sessions = nil
	for i := range 24 {
		app.sessions = append(app.sessions, bindings.SessionSummary{
			ID: fmt.Sprintf("project-%02d", i), Path: fmt.Sprintf("/sanitized/project-%02d/session.jsonl", i),
			CWD:       fmt.Sprintf("/sanitized/project-%02d-%s", i, strings.Repeat("long-name-", 8)),
			Objective: fmt.Sprintf("合成项目 %02d 会话摘要", i), Activity: "completed", RiskLevel: "p1",
			UpdatedAt: time.Date(2026, time.December, 1, 12, i, 0, 0, time.UTC).Format(time.RFC3339),
		})
	}
	app.selected = app.sessions[23].Path
	tester := ui.NewTester(func(c *ui.Context) {
		app.applyWorkbenchTheme(c)
		app.renderSessionSidebar(c)
	}, 272, 700)
	tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	tester.Move(271, 0)
	tester.Advance(time.Second)
	header, _ := tester.Find("选择日志来源")
	for _, size := range [][2]int{{272, 700}, {200, 420}, {272, 700}} {
		tester.SetSize(size[0], size[1])
		viewport := monitorAssertRect(t, tester, "会话列表", float32(size[0]))
		if viewport.Y+viewport.H > float32(size[1])+.5 {
			t.Fatalf("resizing left the list outside the window: size=%v viewport=%+v", size, viewport)
		}
		tester.Scroll(viewport.X+viewport.W/2, viewport.Y+viewport.H/2, 0, 100000)
		tester.Advance(time.Second)
		last := monitorWorkbenchCompactReach(t, tester, "会话列表", "打开会话 project-00")
		if last.H < 50 || last.X < viewport.X || last.X+last.W > viewport.X+viewport.W {
			t.Fatalf("last project is clipped after resizing: size=%v row=%+v viewport=%+v", size, last, viewport)
		}
		group := groupSessions(app.sessions)[23]
		monitorWorkbenchCompactReach(t, tester, "会话列表", group.Label)
		monitorWorkbenchCompactClick(t, tester, group.Label)
		if _, ok := tester.Find("打开会话 project-00"); ok {
			t.Fatal("last project could not be collapsed through the scrolled viewport")
		}
		monitorWorkbenchCompactClick(t, tester, group.Label)
		tester.Scroll(viewport.X+viewport.W/2, viewport.Y+viewport.H/2, 0, -100000)
		tester.Advance(time.Second)
		monitorWorkbenchCompactReach(t, tester, "会话列表", "打开会话 project-23")
		if after, _ := tester.Find("选择日志来源"); after.Y != header.Y || after.H != header.H {
			t.Fatalf("project navigation moved the fixed header: before=%+v after=%+v", header, after)
		}
		if app.selected != app.sessions[23].Path {
			t.Fatal("resizing or collapsing a project changed the selected session")
		}
	}
}
