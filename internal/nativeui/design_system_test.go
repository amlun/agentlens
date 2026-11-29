package nativeui

import (
	"math"
	"testing"
	"time"

	"github.com/amlun/agentlens/assets"
	"github.com/egoist/mygo/ui"
)

func opticalContrast(a, b ui.Color) float64 {
	linear := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= .04045 {
			return x / 12.92
		}
		return math.Pow((x+.055)/1.055, 2.4)
	}
	lum := func(c ui.Color) float64 { return .2126*linear(c.R) + .7152*linear(c.G) + .0722*linear(c.B) }
	x, y := lum(a), lum(b)
	if x < y {
		x, y = y, x
	}
	return (x + .05) / (y + .05)
}

func TestOpticalTextContrast(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, high := range []bool{false, true} {
			theme := workbenchTheme(dark, ui.Preferences{HighContrast: high})
			for _, pair := range [][2]ui.Color{{theme.Text, theme.Background}, {theme.TextMuted, theme.Background}, {theme.TextMuted, theme.Surface}, {theme.AccentText, theme.Accent}, {theme.Accent, theme.Selection}} {
				if ratio := opticalContrast(pair[0], pair[1]); ratio < 4.5 {
					t.Errorf("dark=%v high=%v text contrast %.2f below 4.5: %+v", dark, high, ratio, pair)
				}
			}
		}
	}
}

func TestOpticalAssetsBundledAndValid(t *testing.T) {
	for _, name := range []string{"brand/agentlens-mark.svg", "brand/agentlens-icon.svg"} {
		data, err := assets.Visuals.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		svg, err := ui.ParseSVG(data)
		if err != nil {
			t.Fatal(err)
		}
		w, h := ui.ImageSize(svg)
		if w <= 0 || h <= 0 {
			t.Fatalf("missing dimensions: %s", name)
		}
	}
	for _, name := range []string{"session-focus", "analysis-observatory", "local-rules"} {
		for _, suffix := range []string{"", "-dark"} {
			data, err := assets.Visuals.ReadFile("illustrations/" + name + suffix + ".png")
			if err != nil {
				t.Fatal(err)
			}
			bitmap, err := ui.DecodeBitmapScaled(data, 640)
			if err != nil {
				t.Fatal(err)
			}
			w, h := ui.ImageSize(bitmap)
			if math.Abs(float64(w/h)-1.5) > .01 {
				t.Errorf("composition changed: %s %.0fx%.0f", name, w, h)
			}
		}
	}
}

func TestOpticalMotionSettlesAndHonorsPreferences(t *testing.T) {
	for _, prefs := range []ui.Preferences{{}, {ReduceMotion: true}, {HighContrast: true}} {
		test := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(workbenchTheme(false, c.Preferences()))
			ui.Column(c).Fill().Children(func() {
				button := ui.Button(c.Key("motion-button"), "motion").Size(120, 40)
				if button.Hovered() {
					button.Background(c.Theme().Selection)
				}
				designFeedback(c, button)
			})
		}, 240, 120)
		test.SetPreferences(prefs)
		test.Move(230, 110)
		test.Advance(time.Second)
		test.Move(20, 20)
		if !prefs.ReduceMotion && !prefs.HighContrast && !test.FramePending() {
			t.Fatal("hover color transition did not request a finite animation")
		}
		test.Advance(time.Second)
		if test.FramePending() {
			t.Fatalf("stationary hover keeps requesting frames: %+v", prefs)
		}
		test.Move(230, 110)
		test.Advance(time.Second)
		if test.FramePending() {
			t.Fatalf("motion did not settle: %+v", prefs)
		}
	}
}

func TestOpticalThemeSwitchSettles(t *testing.T) {
	app := screenshotApp()
	test := ui.NewTester(app.viewContent, 980, 700)
	app.theme = "dark"
	test.Frame()
	test.Advance(time.Second)
	if test.FramePending() {
		t.Fatal("theme switch leaves a decorative animation running")
	}
	test.SetPreferences(ui.Preferences{ReduceMotion: true, HighContrast: true, ReduceTransparency: true})
	test.Advance(time.Second)
	for _, label := range []string{"监控", "统计", "设置"} {
		if !test.HasText(label) {
			t.Errorf("accessible navigation missing %s", label)
		}
	}
	if test.FramePending() {
		t.Fatal("reduced motion leaves a decorative animation running")
	}
}

func TestOpticalDefaultWorkbenchProportions(t *testing.T) {
	for _, width := range []float32{980, 1280, 1440} {
		left, center := monitorPaneWidths(width, true, true, 272, 0)
		right := width - left - center - 2
		if left != 272 || center < 340 || right < 280 || right > 344.01 {
			t.Fatalf("default panes %.0f: %.0f / %.0f / %.0f", width, left, center, right)
		}
		_, explicit := monitorPaneWidths(width, true, true, 272, 620)
		if explicit != min(float32(620), width-272-2-280) {
			t.Fatal("default layout overwrote explicit splitter preference")
		}
	}
	app := screenshotApp()
	tester := ui.NewTester(app.viewContent, 1440, 900)
	pane, ok := tester.Find("会话时间线")
	if !ok || pane.W < 800 {
		t.Fatalf("wide default workbench did not prioritize the timeline: %+v", pane)
	}
	if app.centerWidth != 0 {
		t.Fatal("rendering wrote a calculated default into the user preference")
	}
}
