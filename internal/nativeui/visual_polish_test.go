package nativeui

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestMonitorRowsDistinguishHoverFromSelection(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, kind := range []string{"session", "message"} {
			t.Run(fmt.Sprintf("dark=%t/%s", dark, kind), func(t *testing.T) {
				a := screenshotApp()
				labels := []string{"打开会话 " + a.sessions[0].ID, "打开会话 " + a.sessions[1].ID}
				if kind == "message" {
					labels = []string{"查看事件 " + a.events[0].ID, "查看事件 " + a.events[1].ID}
				}
				var background, text, secondary ui.Color
				tester := ui.NewTesterWith(func(c *ui.Context) {
					c.SetTheme(workbenchTheme(dark, c.Preferences()))
					p := designPalette(c)
					background, text, secondary = p.Canvas, p.Text, p.Muted
					if kind == "session" {
						background = p.Sidebar
					}
					ui.Column(c).Fill().Padding(12).Gap(6).Background(background).Children(func() {
						if kind == "session" {
							a.sessionRow(c, a.sessions[0], true)
							a.sessionRow(c, a.sessions[1], false)
						} else {
							a.monitorSummaryEventRow(c, a.events[0], true)
							a.monitorSummaryEventRow(c, a.events[1], false)
						}
					})
				}, 620, 220, ui.TesterOptions{Dark: dark})
				tester.Move(619, 219)
				tester.Advance(time.Second)
				selected, _ := tester.Find(labels[0])
				other, _ := tester.Find(labels[1])
				pixel := func(r ui.Rect) ui.Color {
					rr, g, b, aa := tester.Image().At(int(r.X+r.W/2), int(r.Y+r.H-5)).RGBA()
					return ui.Color{R: uint8(rr >> 8), G: uint8(g >> 8), B: uint8(b >> 8), A: uint8(aa >> 8)}
				}
				idle, selection := pixel(other), pixel(selected)
				tester.Move(other.X+other.W/2, other.Y+other.H-5)
				tester.Advance(250 * time.Millisecond)
				hover := pixel(other)
				if semanticColorDistance(idle, hover) < 12 || semanticColorDistance(hover, selection) < 20 {
					t.Fatalf("row states are indistinct: idle=%+v hover=%+v selection=%+v", idle, hover, selection)
				}
				if pixel(selected) != selection {
					t.Fatal("hovering another row changed the selected row")
				}
				for _, surface := range []ui.Color{idle, hover, selection} {
					for _, ink := range []ui.Color{text, secondary} {
						if ratio := designColorContrast(ink, surface); ratio < 4.5 {
							t.Errorf("text contrast %.2f on %+v", ratio, surface)
						}
					}
				}
				tester.Move(619, 219)
				tester.Advance(time.Second)
				if pixel(other) != idle || tester.FramePending() {
					t.Fatal("hover did not clear and settle")
				}
			})
		}
	}
}

func TestVisualPolishMonitorPreviews(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, width := range []int{980, 1440} {
			a := screenshotApp()
			a.theme = "light"
			if dark {
				a.theme = "dark"
			}
			tester := ui.NewTester(a.viewContent, width, 900)
			tester.Move(float32(width-1), 899)
			tester.Advance(time.Second)
			row, ok := tester.Find("查看事件 " + a.events[1].ID)
			if !ok || row.H < 56 {
				t.Fatalf("message row is too cramped: %+v", row)
			}
			headline, ok := tester.Find(monitorListEventHeadline(a.events[1]))
			if !ok || headline.H < 17 {
				t.Fatalf("message text is too small: %+v", headline)
			}
			tester.Move(row.X+row.W/2, row.Y+row.H-5)
			tester.Advance(250 * time.Millisecond)
			calmSnapshot(t, tester, fmt.Sprintf("monitor-%s-%d-hover", a.theme, width))
		}
	}
}
