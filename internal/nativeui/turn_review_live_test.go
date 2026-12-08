package nativeui

import (
	"fmt"
	"image"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

func turnReviewLiveFixture() *App {
	app := monitorLongReadingFixture()
	app.session.Current = "turn-2"
	app.session.Turns[0].Review = bindings.TurnReview{MessageCount: 32, Status: "verified", Summary: "合成历史任务已有验证证据"}
	app.session.Turns[1].Review = bindings.TurnReview{MessageCount: 32, Status: "waiting", Summary: "合成最新任务等待结果"}
	return app
}

func turnReviewLivePush(app *App, index int, status, summary string) {
	snapshot := *app.session
	snapshot.Turns = append([]bindings.Turn(nil), app.session.Turns...)
	snapshot.Turns[1].Review = bindings.TurnReview{MessageCount: 33 + index, Status: status, Summary: summary}
	snapshot.Usage.Output++
	app.applyTimelinePush(bindings.TimelinePush{
		Path: app.selected, Session: &snapshot,
		Events: []bindings.Event{{ID: fmt.Sprintf("review-live-%d", index), TurnID: "turn-2", Sequence: uint64(65 + index), Line: uint64(65 + index), Type: "assistant", Text: fmt.Sprintf("合成尾部追加消息 %d", index)}},
	})
}

func TestInspectorOverviewLivePushPreservesHistoricalReadingAndFocus(t *testing.T) {
	for _, width := range []int{580, 960} {
		t.Run(fmt.Sprintf("width-%d", width), func(t *testing.T) {
			app := turnReviewLiveFixture()
			inspectorWidth := float32(240)
			if width > 580 {
				inspectorWidth = 340
			}
			tt := ui.NewTesterWith(func(c *ui.Context) {
				app.applyWorkbenchTheme(c)
				ui.Row(c).Fill().Children(func() {
					ui.Column(c.Key("review-live-timeline")).Grow(1).MinWidth(0).FillHeight().Children(func() { app.renderTimeline(c) })
					ui.Scroll(c.Key("review-live-overview")).Label("合成总览阅读区").Width(inspectorWidth).FillHeight().Padding(12).Children(func() { app.renderInspectorOverview(c, app.session) })
				})
			}, width, 640, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
			turnReviewTabTo(t, tt, "定位任务 T1：Review a sanitized example")
			tt.Key(0, ui.KeyEnter)
			tt.Advance(time.Second)
			if app.selectedID != "reading-00" || app.detail == nil || app.detail.TurnID != "turn-1" {
				t.Fatal("keyboard did not select the historical task")
			}
			area, ok := tt.AccessByRole(ui.RoleListBox, "时间线阅读区")
			if !ok || area.Offscreen {
				t.Fatal("missing visible timeline reading area")
			}
			tt.Scroll(area.Bounds.X+area.Bounds.W/2, area.Bounds.Y+area.Bounds.H/2, 0, 180)
			tt.Advance(time.Second)
			if err := tt.Click("搜索事件"); err != nil {
				t.Fatal(err)
			}
			tt.Advance(time.Second)
			search, ok := tt.Access("搜索事件")
			if !ok || !search.Focused || !search.Focusable || search.Offscreen || !tt.Focused("搜索事件") || !app.timelinePaused || app.timelineScroll.Y <= 0 {
				t.Fatalf("fixture did not establish focused historical reading: focus=%+v scroll=%+v paused=%t", search, app.timelineScroll, app.timelinePaused)
			}
			if app.timelineScroll.Y >= app.timelineScroll.MaxY/2 {
				t.Fatalf("fixture is reading the tail instead of historical messages: %+v", app.timelineScroll)
			}
			y, selected, detail := app.timelineScroll.Y, app.selectedID, *app.detail
			beforeImage := tt.Image()
			before := image.NewRGBA(beforeImage.Bounds())
			copy(before.Pix, beforeImage.Pix)
			for index, status := range []string{"waiting", "failed", "verified"} {
				latestSummary := fmt.Sprintf("合成最新任务更新 %d", index)
				turnReviewLivePush(app, index, status, latestSummary)
				tt.Frame()
				tt.Advance(time.Second)
				if tt.HasText("当前任务审查") || tt.HasText("合成历史任务已有验证证据") || tt.HasText(latestSummary) {
					t.Fatal("live update restored the removed task review")
				}
				search, ok = tt.Access("搜索事件")
				if !ok || !search.Focused || !tt.Focused("搜索事件") || math.Abs(float64(app.timelineScroll.Y-y)) > .5 || app.selectedID != selected || !reflect.DeepEqual(app.detail, &detail) || !app.timelinePaused {
					t.Fatalf("live update disturbed focused reading: focus=%+v y=%g/%g selected=%q detail=%+v", search, y, app.timelineScroll.Y, app.selectedID, app.detail)
				}
				// The scrollbar reflects the longer log, and the footer counts new
				// messages. Pixels inside the historical reading area stay stable.
				after := tt.Image()
				for py := int(area.Bounds.Y + 4); py < int(area.Bounds.Y+area.Bounds.H-4); py++ {
					for px := int(area.Bounds.X + 4); px < int(area.Bounds.X+area.Bounds.W-14); px++ {
						if before.RGBAAt(px, py) != after.RGBAAt(px, py) {
							t.Fatalf("live update repainted historical reading at %d,%d: before=%+v after=%+v", px, py, before.RGBAAt(px, py), after.RGBAAt(px, py))
						}
					}
				}
				if tt.FramePending() {
					t.Fatal("live review update left repeated frames pending")
				}
			}
		})
	}
}

func TestInspectorOverviewLivePushUpdatesSessionMetricsWithoutTurnReview(t *testing.T) {
	for _, width := range []int{240, 340} {
		t.Run(fmt.Sprintf("width-%d", width), func(t *testing.T) {
			app := turnReviewLiveFixture()
			app.session.Usage = bindings.Usage{Input: 120, Output: 30, Basis: "synthetic_snapshot"}
			tt := inspectorOverviewTester(app, width, 640, ui.Preferences{ReduceMotion: true})
			inspectorOverviewRequireText(t, tt, "150")
			for index, status := range []string{"failed", "waiting", "verified"} {
				summary := fmt.Sprintf("合成最新任务结论 %d", index)
				turnReviewLivePush(app, index, status, summary)
				tt.Frame()
				tt.Advance(time.Second)
				inspectorOverviewRequireText(t, tt, "关键指标", "Token 总量", fmt.Sprint(151+index))
				if app.selectedID != "" || app.detail != nil || tt.HasText("当前任务审查") || tt.HasText(summary) || tt.HasText("合成历史任务已有验证证据") {
					t.Fatal("live session metrics restored task review or changed selection")
				}
				if tt.FramePending() {
					t.Fatal("latest review update left repeated frames pending")
				}
			}
		})
	}
}
