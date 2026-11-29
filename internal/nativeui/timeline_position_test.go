package nativeui

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestTimelinePointerLastRecordKeepsReadingPosition(t *testing.T) {
	for _, width := range []int{980, 1440} {
		for _, inspector := range []bool{false, true} {
			for _, focus := range []bool{false, true} {
				t.Run(fmt.Sprintf("%d/inspector=%v/focus=%v", width, inspector, focus), func(t *testing.T) {
					app := monitorLongReadingFixture()
					app.theme, app.showInspector = "dark", inspector
					if focus {
						app.toggleFocusMode()
					}
					tt := ui.NewTester(app.viewContent, width, 800)
					tt.Advance(time.Second)
					area, ok := tt.Find("时间线阅读区")
					if !ok {
						t.Fatal("missing timeline")
					}
					tt.Scroll(area.X+area.W/2, area.Y+area.H/2, 0, 9000)
					tt.Advance(time.Second)
					before := monitorReadingAssertVisible(t, tt, "reading-63")
					beforeY := app.timelineScroll.Y
					tt.ClickAt(before.X+40, before.Y+before.H/2)
					tt.Advance(time.Second)
					if app.selectedID != "reading-63" || app.detail == nil || app.detail.ID != "reading-63" {
						t.Fatal("last row did not open its own record")
					}
					after, _ := tt.Find("查看事件 reading-63")
					area, _ = tt.Find("时间线阅读区")
					if after.Y < area.Y-.5 || after.Y+after.H > area.Y+area.H+.5 {
						t.Fatalf("last click jumped away: scroll before %.1f after %.1f max %.1f; row %+v area %+v", beforeY, app.timelineScroll.Y, app.timelineScroll.MaxY, after, area)
					}
					stableY := app.timelineScroll.Y
					tt.ClickAt(after.X+40, after.Y+after.H/2)
					tt.Advance(time.Second)
					monitorReadingAssertVisible(t, tt, "reading-63")
					if app.timelineScroll.Y != stableY {
						t.Fatal("repeated inspection changed timeline position")
					}
				})
			}
		}
	}
}

func TestTimelineKeyboardNavigationAfterPointerStillRevealsTarget(t *testing.T) {
	for _, width := range []int{980, 1440} {
		app := monitorLongReadingFixture()
		tt := ui.NewTester(app.viewContent, width, 800)
		tt.Advance(time.Second)
		area, _ := tt.Find("时间线阅读区")
		tt.Scroll(area.X+30, area.Y+30, 0, 9000)
		tt.Advance(time.Second)
		last := monitorReadingAssertVisible(t, tt, "reading-63")
		tt.ClickAt(last.X+40, last.Y+last.H/2)
		tt.Advance(time.Second)
		tt.Key(ui.Cmd, ui.KeyUp)
		tt.Advance(time.Second)
		monitorReadingAssertVisible(t, tt, "reading-00")
		if app.timelinePointerID != "" {
			t.Fatal("keyboard navigation inherited pointer selection")
		}
		area, _ = tt.Find("时间线阅读区")
		tt.Scroll(area.X+30, area.Y+30, 0, 9000)
		tt.Advance(time.Second)
		tt.Key(ui.Cmd, ui.KeyUp)
		tt.Advance(time.Second)
		monitorReadingAssertVisible(t, tt, "reading-00")
		tt.Key(ui.Cmd, ui.KeyDown)
		tt.Advance(time.Second)
		monitorReadingAssertVisible(t, tt, "reading-63")
	}
}
