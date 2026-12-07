package nativeui

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

// Navigate with real Tab input. Finding a label, including one clipped below a
// scroll viewport, cannot prove that the control can receive the keyboard.
func turnReviewTabTo(t *testing.T, tt *ui.Tester, label string) ui.AccessInfo {
	t.Helper()
	for range 100 {
		if info, ok := tt.AccessByRole(ui.RoleButton, label); ok && info.Focused {
			if !info.Focusable || info.Disabled || info.Offscreen || info.Bounds.W <= 0 || info.Bounds.H <= 0 || !tt.Focused(label) {
				t.Fatalf("keyboard target %q is unavailable: %+v", label, info)
			}
			return info
		}
		tt.Key(0, ui.KeyTab)
		tt.Advance(100 * time.Millisecond)
	}
	t.Fatalf("Tab could not reach %q", label)
	return ui.AccessInfo{}
}

func turnReviewAssertFocusRing(t *testing.T, tt *ui.Tester, info ui.AccessInfo) {
	t.Helper()
	img := tt.Image()
	theme := workbenchTheme(false, ui.Preferences{ReduceMotion: true})
	colors := []ui.Color{theme.Focus.Over(theme.Background), theme.Focus.Over(theme.Surface), theme.Focus.Over(ui.Hex("#E3EFEB"))}
	r := info.Bounds
	matches := 0
	for y := int(math.Floor(float64(r.Y - 4))); y <= int(math.Ceil(float64(r.Y+r.H+4))); y++ {
		for x := int(math.Floor(float64(r.X - 4))); x <= int(math.Ceil(float64(r.X+r.W+4))); x++ {
			if x >= int(r.X)+2 && float32(x) <= r.X+r.W-2 && y >= int(r.Y)+2 && float32(y) <= r.Y+r.H-2 {
				continue
			}
			if x < img.Bounds().Min.X || x >= img.Bounds().Max.X || y < img.Bounds().Min.Y || y >= img.Bounds().Max.Y {
				continue
			}
			pixel := img.RGBAAt(x, y)
			for _, focus := range colors {
				if math.Abs(float64(pixel.R)-float64(focus.R)) <= 8 && math.Abs(float64(pixel.G)-float64(focus.G)) <= 8 && math.Abs(float64(pixel.B)-float64(focus.B)) <= 8 {
					matches++
					break
				}
			}
		}
	}
	if matches < 4 {
		t.Fatalf("focused control %q has no visible theme focus ring: %+v", info.Name, info)
	}
}

func TestTurnJumpKeyboardActivation(t *testing.T) {
	for _, width := range []int{240, 340} {
		t.Run(fmt.Sprintf("width-%d", width), func(t *testing.T) {
			app := monitorFixture()
			tt := ui.NewTesterWith(func(c *ui.Context) {
				app.applyWorkbenchTheme(c)
				app.renderTimeline(c)
			}, width, 720, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
			for _, target := range []struct {
				label, eventID, turnID string
				key                    ui.Key
			}{
				{"定位任务 T2：Summarize evidence", "reply", "turn-2", ui.KeyEnter},
				{"定位任务 T1：Review a sanitized example", "request", "turn-1", ui.KeySpace},
			} {
				info := turnReviewTabTo(t, tt, target.label)
				turnReviewAssertFocusRing(t, tt, info)
				tt.Key(0, target.key)
				if app.selectedID != target.eventID || app.detail == nil || app.detail.ID != target.eventID || app.detail.TurnID != target.turnID || !app.timelinePaused {
					t.Fatalf("keyboard task jump selected wrong evidence: selected=%q detail=%+v paused=%t", app.selectedID, app.detail, app.timelinePaused)
				}
				if current, ok := tt.AccessByRole(ui.RoleButton, target.label); !ok || current.Current != ui.CurrentLocation {
					t.Fatalf("keyboard task jump did not update accessible current location: %+v", current)
				}
			}
		})
	}
}

func TestTurnReviewKeyboardActivation(t *testing.T) {
	for _, width := range []int{240, 340} {
		t.Run(fmt.Sprintf("width-%d", width), func(t *testing.T) {
			app := inspectorOverviewFixture()
			app.session.Current = "turn-new"
			app.session.Turns[1].Review = bindings.TurnReview{
				MessageCount: 2, Status: "missing_evidence", Summary: "合成任务缺少验证结果",
				Checks: []bindings.TurnReviewCheck{{
					ID: "verification", Status: "missing_evidence", Title: "验证", Detail: "合成验证证据", EvidenceCount: 1,
					Evidence: []bindings.TurnReviewEvidence{{EventID: "file-event", Line: 82}},
				}},
			}
			tt := inspectorOverviewTester(app, width, 600, ui.Preferences{ReduceMotion: true})
			for _, target := range []struct {
				label, eventID string
				key            ui.Key
			}{
				{"定位任务", "first-new", ui.KeyEnter},
				{"查看证据 · 第 82 行", "file-event", ui.KeySpace},
			} {
				info := turnReviewTabTo(t, tt, target.label)
				turnReviewAssertFocusRing(t, tt, info)
				tt.Key(0, target.key)
				if app.selectedID != target.eventID || app.detail == nil || app.detail.ID != target.eventID || app.detail.TurnID != "turn-new" || !app.timelinePaused {
					t.Fatalf("keyboard review link selected wrong evidence: selected=%q detail=%+v paused=%t", app.selectedID, app.detail, app.timelinePaused)
				}
			}
		})
	}
}
