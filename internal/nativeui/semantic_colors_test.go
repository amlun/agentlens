package nativeui

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/store"
	"github.com/egoist/mygo/ui"
)

var semanticCategories = []string{"request", "assistant", "reasoning", "command", "file-read", "file-write", "file-delete", "git", "verify", "warning", "permission", "usage", "unknown"}

func TestSemanticCategoryTextContrast(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, high := range []bool{false, true} {
			for _, system := range []bool{false, true} {
				t.Run(fmt.Sprintf("dark=%v/high=%v/system=%v", dark, high, system), func(t *testing.T) {
					ui.NewTesterWith(func(c *ui.Context) {
						if !system {
							c.SetTheme(workbenchTheme(dark, c.Preferences()))
						}
						p := designPalette(c)
						for _, category := range semanticCategories {
							color := designSemanticColor(c, category)
							if color.A != 255 {
								t.Errorf("%s category ink must be opaque", category)
							}
							for _, background := range []ui.Color{p.Canvas, p.Card, p.Sidebar, c.Theme().SurfaceHover, c.Theme().Selection.Over(p.Card)} {
								if ratio := opticalContrast(color, background); ratio < 4.5 {
									t.Errorf("%s contrast %.2f below 4.5: %+v on %+v", category, ratio, color, background)
								}
							}
						}
						ui.Box(c).Fill().Background(p.Canvas)
					}, 160, 80, ui.TesterOptions{Dark: dark, Preferences: ui.Preferences{HighContrast: high}})
				})
			}
		}
	}
}

func TestSemanticCategoryIntentAndHighContrast(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, high := range []bool{false, true} {
			ui.NewTesterWith(func(c *ui.Context) {
				c.SetTheme(workbenchTheme(dark, c.Preferences()))
				theme := c.Theme()
				color := func(category string) ui.Color { return designSemanticColor(c, category) }
				if color("request") != color("file-read") || color("verify") != color("file-read") {
					t.Error("requests, reads and unproven verification calls must share steel-blue ink")
				}
				if color("verify") == theme.Success {
					t.Error("verification category must not imply observed success")
				}
				if color("file-write") == color("warning") || color("file-write") == color("file-delete") {
					t.Error("ordinary write category must not look like a warning or deletion")
				}
				if color("unknown") != color("unrecognized-category") {
					t.Error("unsupported categories must use neutral fallback")
				}
				if high {
					for _, category := range []string{"request", "reasoning", "command", "file-read", "file-write", "git", "permission", "usage"} {
						if color(category) != theme.Text {
							t.Errorf("high contrast %s bypassed readable system-theme ink", category)
						}
					}
				} else {
					read, write, reasoning := color("file-read"), color("file-write"), color("reasoning")
					if !(read.B > read.G && read.G > read.R) || !(write.R > write.G && write.G > write.B) || !(reasoning.B > reasoning.R && reasoning.R > reasoning.G) {
						t.Errorf("expected steel blue, sand, violet-gray families: %+v / %+v / %+v", read, write, reasoning)
					}
				}
				ui.Box(c).Fill()
			}, 160, 80, ui.TesterOptions{Preferences: ui.Preferences{HighContrast: high}})
		}
	}
}

func semanticColorDistance(a, b ui.Color) float64 {
	x, y, z := float64(a.R)-float64(b.R), float64(a.G)-float64(b.G), float64(a.B)-float64(b.B)
	return math.Sqrt(x*x + y*y + z*z)
}

func TestSemanticHotspotMetricFamiliesAndMonotonicIntensity(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, high := range []bool{false, true} {
			ui.NewTesterWith(func(c *ui.Context) {
				c.SetTheme(workbenchTheme(dark, c.Preferences()))
				p := designPalette(c)
				if !high {
					colors := []ui.Color{analyticsHotspotColor(c, 0, 8, 8), analyticsHotspotColor(c, 1, 8, 8), analyticsHotspotColor(c, 2, 8, 8)}
					if colors[0] == colors[1] || colors[1] == colors[2] || colors[0] == colors[2] {
						t.Errorf("metric 0/1/2 must have distinct color families: %+v", colors)
					}
				}
				for metric := range 3 {
					if analyticsHotspotColor(c, metric, 0, 8) != p.Card || analyticsHotspotColor(c, metric, -1, 0) != p.Card {
						t.Errorf("metric %d zero and missing counts must be neutral", metric)
					}
					previous := 0.0
					for value := 0; value <= 8; value++ {
						background := analyticsHotspotColor(c, metric, value, 8)
						intensity := semanticColorDistance(background, p.Card)
						if value > 0 && intensity <= previous {
							t.Errorf("metric %d intensity is not monotonic at %d: %.2f <= %.2f", metric, value, intensity, previous)
						}
						previous = intensity
						for _, ink := range []ui.Color{p.Text, designReadableColor(p.Muted, p.Text, background), designReadableColor(analyticsHotspotInk(c, metric), p.Text, background)} {
							if ratio := opticalContrast(ink, background); ratio < 4.5 {
								t.Errorf("metric %d value %d foreground contrast %.2f", metric, value, ratio)
							}
						}
						if background.A != 255 {
							t.Error("heat scale must be opaque and independent of compositing")
						}
					}
					if analyticsHotspotColor(c, metric, 99, 8) != analyticsHotspotColor(c, metric, 8, 8) {
						t.Error("heat scale must clamp out-of-range counts")
					}
					for level := range 5 {
						value := analyticsHotspotLegendValue(level, 8)
						if value != level*2 {
							t.Error("legend must use actual integer counts of the selected metric")
						}
					}
				}
				ui.Box(c).Fill()
			}, 160, 80, ui.TesterOptions{Preferences: ui.Preferences{HighContrast: high}})
		}
	}
	for _, maximum := range []int{0, 1, 2, 7, 12} {
		previous := 0
		for level := range 5 {
			value := analyticsHotspotLegendValue(level, maximum)
			if value < previous || value > maximum || level == 0 && value != 0 || level == 4 && value != maximum {
				t.Errorf("legend invalid for maximum %d, level %d: %d", maximum, level, value)
			}
			previous = value
		}
	}
}

func semanticHotspotDashboard() *store.AnalyticsDashboard {
	dash := sanitizedAnalyticsDashboard()
	dash.Hotspots = []store.HotspotFile{
		{ResourceKey: "write", Path: "src/write.go", Project: "demo", TotalWrites: 12, TotalDeletes: 2, TotalReads: 3, SessionsTouched: 2},
		{ResourceKey: "read", Path: "src/read.go", Project: "demo", TotalWrites: 2, TotalReads: 19, SessionsTouched: 3},
		{ResourceKey: "sessions", Path: "src/shared.go", Project: "demo", TotalWrites: 3, TotalReads: 8, SessionsTouched: 8},
		{ResourceKey: "zero", Path: "src/untouched.go", Project: "demo"},
		{ResourceKey: "one", Path: "src/single.go", Project: "demo", TotalWrites: 1, TotalReads: 1, SessionsTouched: 1},
		{ResourceKey: "delete", Path: "src/legacy.go", Project: "demo", TotalDeletes: 5, TotalReads: 4, SessionsTouched: 2},
	}
	return dash
}

func TestSemanticHotspotRealCountsSortSelectionAndLegend(t *testing.T) {
	for _, width := range []int{980, 1440} {
		for _, theme := range []string{"light", "dark"} {
			t.Run(fmt.Sprintf("%d/%s", width, theme), func(t *testing.T) {
				dash := semanticHotspotDashboard()
				before, err := json.Marshal(dash)
				if err != nil {
					t.Fatal(err)
				}
				app := &App{theme: theme, analyticsPage: analyticsFiles, analyticsDays: 7, analytics: dash}
				tester := ui.NewTesterWith(func(c *ui.Context) { app.applyWorkbenchTheme(c); app.renderAnalytics(c) }, width, 850, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
				for _, item := range []struct {
					metric    int
					firstFile string
					maximum   int
					unit      string
				}{{0, "write.go", 14, "次触碰"}, {1, "read.go", 19, "次读取"}, {2, "shared.go", 8, "个会话"}} {
					if err := tester.Click(analyticsHotspotMetricLabel(item.metric)); err != nil {
						t.Fatal(err)
					}
					first, ok := tester.Find(item.firstFile)
					if !ok || !tester.HasText(item.unit) {
						t.Fatal("selected metric lost its readable file/count labels")
					}
					for _, other := range []string{"write.go", "read.go", "shared.go", "untouched.go", "single.go", "legacy.go"} {
						rect, ok := tester.Find(other)
						if !ok || rect.Y < first.Y-1 || math.Abs(float64(rect.Y-first.Y)) < 1 && rect.X < first.X-1 {
							t.Errorf("metric %d sort no longer starts with %s before %s", item.metric, item.firstFile, other)
						}
					}
					for level := range 5 {
						value := analyticsHotspotLegendValue(level, item.maximum)
						label := fmt.Sprintf("%s · %d", analyticsHotspotMetricLabel(item.metric), value)
						assertNativeControlWithinWindow(t, tester, label, float32(width), 850)
					}
					if tester.FramePending() {
						t.Fatal("reduced-motion metric selection scheduled decorative frames")
					}
				}
				if err := tester.Click("write.go"); err != nil {
					t.Fatal(err)
				}
				if app.selectedHotspot == nil || !reflect.DeepEqual(*app.selectedHotspot, dash.Hotspots[0]) {
					t.Fatal("color changes lost original file evidence")
				}
				for _, label := range []string{"文件触碰详情", "写入", "删除", "读取", "涉及会话", "关闭"} {
					assertNativeControlWithinWindow(t, tester, label, float32(width), 850)
				}
				tester.Key(0, ui.KeyEscape)
				if app.selectedHotspot != nil {
					t.Fatal("Escape must preserve original modal dismissal")
				}
				after, err := json.Marshal(dash)
				if err != nil || string(before) != string(after) {
					t.Fatal("rendering, sorting and selection changed real analytics data")
				}
			})
		}
	}
}

func TestSemanticAnalyticsPreferencesRemainStatic(t *testing.T) {
	for _, prefs := range []ui.Preferences{{ReduceMotion: true}, {HighContrast: true}, {ReduceMotion: true, HighContrast: true, ReduceTransparency: true}} {
		for _, page := range []int{analyticsOverview, analyticsFiles} {
			app := &App{theme: "dark", analyticsPage: page, analyticsDays: 7, analytics: semanticHotspotDashboard()}
			tester := ui.NewTesterWith(func(c *ui.Context) { app.applyWorkbenchTheme(c); app.renderAnalytics(c) }, 980, 850, ui.TesterOptions{Preferences: prefs})
			if tester.FramePending() {
				t.Fatalf("preferences must suppress entry motion from first frame: %+v / %d", prefs, page)
			}
			if page == analyticsFiles {
				if err := tester.Click("读取"); err != nil {
					t.Fatal(err)
				}
			} else {
				app.analytics.EstimatedCostUSD = .34
				tester.Frame()
				if !tester.HasText("$0.34") {
					t.Fatal("static KPI must still display current synthetic data")
				}
			}
			if tester.FramePending() {
				t.Fatalf("preferences allowed decorative change motion: %+v / %d", prefs, page)
			}
			tester.Advance(time.Second)
			if tester.FramePending() {
				t.Fatal("analytics must remain idle after changes")
			}
		}
	}
}

func TestSemanticHotspotRenderedLegendMatchesCells(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, high := range []bool{false, true} {
			dash := sanitizedAnalyticsDashboard()
			dash.Hotspots = nil
			for level := range 5 {
				value := level * 2
				dash.Hotspots = append(dash.Hotspots, store.HotspotFile{ResourceKey: fmt.Sprint(level), Path: fmt.Sprintf("src/level-%d.go", level), TotalWrites: value, TotalReads: value, SessionsTouched: value})
			}
			app := &App{analytics: dash, analyticsPage: analyticsFiles}
			tester := ui.NewTesterWith(func(c *ui.Context) {
				c.SetTheme(workbenchTheme(dark, c.Preferences()))
				app.renderAnalytics(c)
			}, 980, 850, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true, HighContrast: high}})
			for metric := range 3 {
				if err := tester.Click(analyticsHotspotMetricLabel(metric)); err != nil {
					t.Fatal(err)
				}
				for level := range 5 {
					value := level * 2
					legend, ok := tester.Find(fmt.Sprintf("%s · %d", analyticsHotspotMetricLabel(metric), value))
					if !ok {
						t.Fatal("missing readable legend name")
					}
					cell, ok := tester.Find(fmt.Sprintf("src/level-%d.go · %s %d", level, analyticsHotspotMetricLabel(metric), value))
					if !ok {
						t.Fatal("missing readable cell metric and count")
					}
					image := tester.Image()
					legendPixel := image.RGBAAt(int(legend.X+legend.W/2), int(legend.Y+legend.H/2))
					cellPixel := image.RGBAAt(int(cell.X+5), int(cell.Y+cell.H/2))
					if legendPixel != cellPixel {
						t.Errorf("dark=%v high=%v metric=%d level=%d legend %+v differs from cell %+v", dark, high, metric, level, legendPixel, cellPixel)
					}
				}
			}
		}
	}
}

func TestSemanticVerificationKPIGreenRequiresEvidence(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, item := range []struct {
			mutating, verified int
			value              string
		}{{0, 0, "—"}, {4, 0, "0%"}, {4, 3, "75%"}} {
			dash := sanitizedAnalyticsDashboard()
			dash.MutatingSessions, dash.VerifiedSessions = item.mutating, item.verified
			app := &App{analytics: dash}
			var expected ui.Color
			tester := ui.NewTesterWith(func(c *ui.Context) {
				c.SetTheme(workbenchTheme(dark, c.Preferences()))
				expected = designSemanticColor(c, "verify")
				switch {
				case item.mutating > 0 && item.verified == item.mutating:
					expected = c.Theme().Success
				case item.mutating > 0 && item.verified > 0:
					expected = designPalette(c).Amber
				case item.mutating > 0:
					expected = c.Theme().Danger
				}
				expected = designReadableColor(expected, c.Theme().Text, designPalette(c).Card, c.Theme().SurfaceHover)
				app.renderAnalyticsOverview(c, dash)
			}, 980, 850, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
			rect, ok := tester.Find(item.value)
			if !ok {
				t.Fatal("verification KPI lost the real evidence ratio")
			}
			image := tester.Image()
			matching := 0
			for y := int(rect.Y); y < int(rect.Y+rect.H); y++ {
				for x := int(rect.X); x < int(rect.X+rect.W); x++ {
					pixel := image.RGBAAt(x, y)
					if pixel.R == expected.R && pixel.G == expected.G && pixel.B == expected.B && pixel.A == 255 {
						matching++
					}
				}
			}
			if matching == 0 {
				t.Errorf("dark=%v verified=%d KPI did not render expected evidence ink %+v", dark, item.verified, expected)
			}
		}
	}
}

func TestSemanticMutedTextOnSidebarAndSelection(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, high := range []bool{false, true} {
			ui.NewTesterWith(func(c *ui.Context) {
				c.SetTheme(workbenchTheme(dark, c.Preferences()))
				p := designPalette(c)
				for _, background := range []ui.Color{p.Canvas, p.Card, p.Sidebar, p.Tint.Over(p.Sidebar), c.Theme().SurfaceHover} {
					if ratio := opticalContrast(p.Muted, background); ratio < 4.5 {
						t.Errorf("dark=%v high=%v secondary sidebar ink %.2f below 4.5", dark, high, ratio)
					}
				}
				ui.Box(c).Fill()
			}, 160, 80, ui.TesterOptions{Preferences: ui.Preferences{HighContrast: high}})
		}
	}
}
