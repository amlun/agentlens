package nativeui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestTurnTooltipSupportsPointerKeyboardAndScreenReaders(t *testing.T) {
	for _, width := range []int{240, 340} {
		for _, paused := range []bool{false, true} {
			t.Run(fmt.Sprintf("width-%d-paused-%t", width, paused), func(t *testing.T) {
				app := monitorFixture()
				app.timelinePaused = paused
				objective := strings.Repeat("检查合成任务的验证证据，保留未知结果。", 6)
				app.session.Turns[0].Objective = objective
				label := "定位任务 T1：" + objective
				tt := ui.NewTesterWith(func(c *ui.Context) {
					app.applyWorkbenchTheme(c)
					app.renderTimeline(c)
				}, width, 720, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
				tt.Advance(time.Second)
				button, ok := tt.AccessByRole(ui.RoleButton, label)
				if !ok || button.Description != objective || !button.Focusable || button.Offscreen {
					t.Fatalf("task target loses its complete accessible description: %+v", button)
				}
				tt.Move(button.Bounds.X+button.Bounds.W/2, button.Bounds.Y+button.Bounds.H/2)
				tt.Advance(time.Second)
				assertTurnTooltipInsideWindow(t, tt, width, 720, objective)
				tt.Key(0, ui.KeyEscape)
				tt.Advance(time.Second)
				if _, ok := tt.AccessByRole(ui.RoleTooltip, ""); ok {
					t.Fatal("Escape did not dismiss the task tooltip")
				}
				tt.Move(float32(width-2), 718)
				turnReviewTabTo(t, tt, label)
				assertTurnTooltipInsideWindow(t, tt, width, 720, objective)
				tt.Key(0, ui.KeyEnter)
				tt.Advance(time.Second)
				if app.selectedID != "request" || app.detail == nil || app.detail.TurnID != "turn-1" {
					t.Fatal("tooltip prevented keyboard task navigation")
				}
			})
		}
	}
}

func assertTurnTooltipInsideWindow(t *testing.T, tt *ui.Tester, width, height int, objective string) {
	t.Helper()
	tip, ok := tt.AccessByRole(ui.RoleTooltip, "")
	if !ok || tip.Offscreen || tip.Bounds.X < -.5 || tip.Bounds.Y < -.5 || tip.Bounds.X+tip.Bounds.W > float32(width)+.5 || tip.Bounds.Y+tip.Bounds.H > float32(height)+.5 || !tt.HasText(objective) {
		t.Fatalf("complete task tooltip is unavailable or clipped: %+v, exists=%t", tip, ok)
	}
}
