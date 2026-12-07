package nativeui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

func reviewEvidenceNavigationTester(app *App, width int) *ui.Tester {
	return ui.NewTesterWith(func(c *ui.Context) {
		app.applyWorkbenchTheme(c)
		app.renderInspector(c)
	}, width, 560, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
}

func requireReviewSourceInView(t *testing.T, tt *ui.Tester, line uint64) {
	t.Helper()
	tt.Frame()
	area, ok := tt.Find("检查器阅读区")
	if !ok {
		t.Fatal("missing inspector reading area")
	}
	ref, ok := tt.Find(fmt.Sprintf("原始证据 · 第 %d 行", line))
	if !ok || ref.Y < area.Y-1 || ref.Y >= area.Y+area.H {
		t.Fatalf("source line %d outside viewport: source=%+v area=%+v", line, ref, area)
	}
}

func TestReviewResultLinksOpenCanonicalOwnerAndRevealSourceLine(t *testing.T) {
	for _, width := range []int{240, 340} {
		for _, line := range []uint64{5, 6} {
			t.Run(fmt.Sprintf("width-%d-line-%d", width, line), func(t *testing.T) {
				app := messageInspectorSyntheticApp()
				owner := &app.events[0]
				owner.Tool.Output = strings.Repeat("synthetic output before proof\n", 60)
				app.session.Current = owner.TurnID
				app.session.Turns[0].Review = bindings.TurnReview{
					Status: "failed", VerificationCount: 1,
					Verifications: []bindings.TurnReviewVerification{{Command: "go test ./synthetic", Status: "failed", Evidence: bindings.TurnReviewEvidence{EventID: owner.ID, Line: owner.Line}, ResultEvidence: []bindings.TurnReviewEvidence{{EventID: "folded-result-not-in-timeline", Line: line}}}},
				}
				app.inspectorTab = inspectorOverview
				tt := reviewEvidenceNavigationTester(app, width)
				messageInspectorClick(t, tt, "验证记录", width, 560)
				label := fmt.Sprintf("查看验证结果 · 第 %d 行", line)
				if line == 6 {
					turnReviewTabTo(t, tt, label)
					tt.Key(0, ui.KeyEnter)
				} else {
					messageInspectorClick(t, tt, label, width, 560)
				}
				if app.selectedID != owner.ID || app.inspectorTab != inspectorMessage || app.errorText != "" {
					t.Fatalf("result did not open canonical call: selected=%q tab=%d error=%q", app.selectedID, app.inspectorTab, app.errorText)
				}
				requireReviewSourceInView(t, tt, line)
				if app.reviewEvidenceLocation.Pending {
					t.Fatal("source reveal should be consumed once")
				}
				area, _ := tt.Find("检查器阅读区")
				tt.Scroll(area.X+area.W/2, area.Y+area.H/2, 0, -180)
				tt.Advance(time.Second)
				before, _ := tt.Find(fmt.Sprintf("原始证据 · 第 %d 行", line))
				tt.Frame()
				after, _ := tt.Find(fmt.Sprintf("原始证据 · 第 %d 行", line))
				if before.Y != after.Y {
					t.Fatal("completed reveal keeps pulling the user's scroll")
				}
			})
		}
	}
}

func TestReviewResultRevealWaitsForFullDetailsAndDoesNotLeakAcrossSessions(t *testing.T) {
	app := messageInspectorSyntheticApp()
	complete := *app.detail
	app.events[0].RawLine, app.events[0].ResultRawLine, app.events[0].EvidenceRawLines = "", "", nil
	app.jumpToReviewResult(complete.ID, 6)
	tt := reviewEvidenceNavigationTester(app, 240)
	if !app.reviewEvidenceLocation.Pending {
		t.Fatal("unloaded proof consumed reveal")
	}
	app.detail = &complete
	tt.Frame()
	requireReviewSourceInView(t, tt, 6)
	app.jumpToReviewResult(complete.ID, 6)
	app.selected = "/synthetic/another-session.jsonl"
	if location := app.reviewSourceLocation(complete.ID); location.Pending {
		t.Fatal("source request leaked into another session")
	}
	app.selected = app.session.Summary.Path
	app.selectTimelineEvent(app.events[1])
	app.selectTimelineEvent(app.events[0])
	if location := app.reviewSourceLocation(complete.ID); location.Pending {
		t.Fatal("normal selection reused an abandoned source request")
	}
}
