package nativeui

import (
	"encoding/xml"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amlun/agentlens/assets/icons"
	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

var requiredDesignGlyphs = strings.Fields("overview monitor chart files file findings rules settings search refresh left right copy terminal user assistant reasoning warning check pending stop layers target back git sun moon system export download local info chevron-right chevron-down loader result-success result-failure")

func TestDesignGlyphSources(t *testing.T) {
	if len(designGlyphs) != len(requiredDesignGlyphs) {
		t.Fatalf("glyph coverage: got %d, want %d", len(designGlyphs), len(requiredDesignGlyphs))
	}
	allowed := map[string]bool{"svg": true, "path": true, "circle": true, "rect": true, "line": true, "ellipse": true, "polygon": true, "polyline": true, "g": true}
	for _, name := range requiredDesignGlyphs {
		t.Run(name, func(t *testing.T) {
			glyph, ok := designGlyphs[name]
			if !ok {
				t.Fatal("required glyph is missing")
			}
			for _, variant := range []*ui.SVG{glyph, designContrastGlyphs[name]} {
				if variant == nil {
					t.Fatal("missing native variant")
				}
				if w, h := variant.Size(); w != 24 || h != 24 {
					t.Errorf("native size = %v×%v, want 24×24", w, h)
				}
				if unsupported := variant.Unsupported(); len(unsupported) != 0 {
					t.Errorf("unsupported native SVG features: %v", unsupported)
				}
			}
			data, err := icons.Sources.ReadFile(name + ".svg")
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(data), `fill-opacity=".15"`) {
				t.Error("glyph has no secondary tint plane")
			}
			decoder := xml.NewDecoder(strings.NewReader(string(data)))
			for {
				token, err := decoder.Token()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				node, ok := token.(xml.StartElement)
				if !ok {
					continue
				}
				if !allowed[node.Name.Local] {
					t.Errorf("non-basic SVG element %q", node.Name.Local)
				}
				attrs := map[string]string{}
				for _, attr := range node.Attr {
					attrs[attr.Name.Local] = attr.Value
					if strings.Contains(attr.Value, "url(") || strings.Contains(attr.Name.Local, "font") || attr.Name.Local == "filter" {
						t.Errorf("unsupported/external attribute: %+v", attr)
					}
					if (attr.Name.Local == "stroke" || attr.Name.Local == "fill") && attr.Value != "currentColor" && attr.Value != "none" {
						t.Errorf("hardcoded, non-tint color %q", attr.Value)
					}
				}
				if node.Name.Local == "svg" {
					for key, want := range map[string]string{"width": "24", "height": "24", "viewBox": "0 0 24 24", "stroke-width": "1.6", "stroke-linecap": "round", "stroke-linejoin": "round"} {
						if attrs[key] != want {
							t.Errorf("%s = %q, want %q", key, attrs[key], want)
						}
					}
				}
				if node.Name.Local == "rect" && attrs["rx"] != "3" {
					t.Errorf("instrument rectangle radius = %q, want 3", attrs["rx"])
				}
				if node.Name.Local == "path" {
					if _, err := ui.ParsePath(attrs["d"]); err != nil {
						t.Errorf("invalid path data: %v", err)
					}
				}
			}
		})
	}
	if designGlyphSource("folder") != designGlyphs["files"] || designGlyphSource("lens") != designGlyphs["overview"] {
		t.Error("toolbar aliases must use the same parsed sources")
	}
	if designGlyphSource("unknown-future-name") != designGlyphs["info"] {
		t.Error("unknown names must retain a visible fallback")
	}
}

func TestMonitorGlyphCompatibility(t *testing.T) {
	for name, source := range map[string]*ui.SVG{
		"chevron-right": monitorChevronRight, "chevron-down": monitorChevronDown,
		"refresh": monitorRefresh, "search": monitorSearch, "files": monitorFolder,
		"terminal": monitorTerminal, "file": monitorFile, "assistant": monitorMessage,
		"user": monitorUser, "reasoning": monitorBrain, "warning": monitorWarning,
		"check": monitorCheck, "pending": monitorCircle, "stop": monitorStop,
		"layers": monitorLayers, "copy": monitorCopy, "target": monitorTarget,
		"back": monitorArrowLeft, "findings": monitorShield, "git": monitorGit,
	} {
		if source != designGlyphs[name] {
			t.Errorf("monitor %s does not share the parsed glyph", name)
		}
	}
	cases := []struct {
		event bindings.Event
		name  string
	}{
		{bindings.Event{Type: "parse_warning", Tool: &bindings.Tool{Category: "mutate"}}, "warning"},
		{bindings.Event{Type: "user"}, "user"},
		{bindings.Event{Type: "assistant"}, "assistant"},
		{bindings.Event{Type: "reasoning"}, "reasoning"},
		{bindings.Event{Type: "lifecycle"}, "system"},
		{bindings.Event{}, "info"},
		{bindings.Event{Type: "tool", Tool: &bindings.Tool{Category: "mutate"}}, "file"},
		{bindings.Event{Type: "tool", Tool: &bindings.Tool{Category: "git"}}, "git"},
		{bindings.Event{Type: "tool", Tool: &bindings.Tool{Category: "explore", Paths: []bindings.PathTouch{{Path: "demo.go", Direction: "read"}}}}, "search"},
		{bindings.Event{Type: "tool", Tool: &bindings.Tool{Category: "verify"}}, "check"},
		{bindings.Event{Type: "tool", Tool: &bindings.Tool{Category: "other"}}, "terminal"},
		{bindings.Event{Type: "assistant", Tool: &bindings.Tool{}}, "assistant"},
	}
	for _, test := range cases {
		if got := monitorEventIcon(test.event); got != designGlyphs[test.name] {
			t.Errorf("event type %q/category %+v = %p, want %s", test.event.Type, test.event.Tool, got, test.name)
		}
	}
}

func TestMonitorGlyphStatusEvidence(t *testing.T) {
	for _, theme := range []*ui.Theme{ui.LightTheme(), ui.DarkTheme()} {
		for _, group := range []struct {
			states string
			icon   *ui.SVG
			color  ui.Color
		}{
			{"running started pending", monitorRefresh, theme.Accent},
			{"completed ended succeeded", monitorCheck, theme.Success},
			{"failed aborted", monitorStop, theme.Danger},
			{"unknown missing_result possible-risk", monitorCircle, theme.TextMuted},
		} {
			for _, status := range strings.Fields(group.states) {
				icon, tint := monitorStatusAppearance(theme, status)
				if icon != group.icon || tint != group.color {
					t.Errorf("status %q changes evidence/color semantics", status)
				}
			}
		}
		icon, tint := monitorStatusAppearance(theme, "")
		if icon != monitorCircle || tint != theme.TextMuted {
			t.Error("empty status must not imply success")
		}
	}
}

func glyphCatalogView(c *ui.Context) {
	c.SetTheme(workbenchTheme(c.Theme().Dark, c.Preferences()))
	p := designPalette(c)
	ui.Column(c.Key("glyph-catalog")).Fill().Padding(16).Gap(8).Background(p.Canvas).Children(func() {
		ui.Text(c, "Optical Workbench · 原生图标").FontSize(24).Bold().TextColor(p.Text)
		ui.Text(c, "24 × 24  /  1.6px 圆端  /  单色描边 + 15% tint  /  静态证据，不表示安全认证").FontSize(11).TextColor(p.Muted)
		for start := 0; start < len(requiredDesignGlyphs); start += 7 {
			ui.Row(c.Key(start)).Gap(8).Children(func() {
				for _, name := range requiredDesignGlyphs[start:min(start+7, len(requiredDesignGlyphs))] {
					ui.Column(c.Key(name)).Width(126).Height(72).Padding(10).Gap(6).Background(p.Card).Border(1, p.Rim).Radius(12).Children(func() {
						designGlyph(c.Key("face"), name, 24, p.Accent).Label("glyph:" + name)
						ui.Text(c, name).FontSize(11).TextColor(p.Muted)
					})
				}
			})
		}
	})
}

func TestDesignGlyphNativeThemes(t *testing.T) {
	for _, mode := range []struct {
		name string
		dark bool
		hc   bool
	}{
		{"light", false, false}, {"dark", true, false},
		{"light-high-contrast", false, true}, {"dark-high-contrast", true, true},
	} {
		t.Run(mode.name, func(t *testing.T) {
			tester := ui.NewTesterWith(glyphCatalogView, 980, 600, ui.TesterOptions{Dark: mode.dark, Preferences: ui.Preferences{HighContrast: mode.hc, ReduceMotion: mode.hc}})
			tester.Advance(time.Second)
			img := tester.Image()
			for _, name := range requiredDesignGlyphs {
				r, ok := tester.Find("glyph:" + name)
				if !ok || r.W != 24 || r.H != 24 {
					t.Fatalf("glyph %s footprint = %+v, found %v", name, r, ok)
				}
				if r.X < 0 || r.Y < 0 || r.X+r.W > 980 || r.Y+r.H > 600 {
					t.Errorf("glyph %s overflows catalog: %+v", name, r)
				}
				background := img.RGBAAt(int(r.X)-2, int(r.Y)-2)
				changed := 0
				for y := int(r.Y); y < int(r.Y+r.H); y++ {
					for x := int(r.X); x < int(r.X+r.W); x++ {
						if img.RGBAAt(x, y) != background {
							changed++
						}
					}
				}
				if changed < 10 {
					t.Errorf("glyph %s is not visibly rendered (%d pixels)", name, changed)
				}
			}
			if tester.FramePending() {
				t.Error("static glyph catalog must settle without continuous frames")
			}
		})
	}
}

func TestDesignGlyphTintAndSizing(t *testing.T) {
	red := ui.RGB(180, 42, 62)
	tester := ui.NewTester(func(c *ui.Context) {
		ui.Row(c).Padding(8).Gap(8).Background(ui.RGB(255, 255, 255)).Children(func() {
			designGlyph(c.Key("small"), "file", 14, red).Label("small")
			designGlyph(c.Key("large"), "file", 48, red).Label("large")
		})
	}, 100, 70)
	for label, size := range map[string]float32{"small": 14, "large": 48} {
		r, ok := tester.Find(label)
		if !ok || r.W != size || r.H != size {
			t.Errorf("%s size = %+v", label, r)
		}
	}
	img := tester.Image()
	r, _ := tester.Find("large")
	foundTint := false
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := int(r.X); x < int(r.X+r.W); x++ {
			if img.RGBAAt(x, y) == (color.RGBA{R: red.R, G: red.G, B: red.B, A: 255}) {
				foundTint = true
			}
		}
	}
	if !foundTint {
		t.Error("native glyph did not inherit the supplied currentColor tint")
	}
}

func TestMonitorGlyphControlsRemainInteractiveAndFinite(t *testing.T) {
	for _, prefs := range []ui.Preferences{{}, {ReduceMotion: true}, {HighContrast: true}} {
		clicks := 0
		tester := ui.NewTesterWith(func(c *ui.Context) {
			ui.Row(c).Padding(8).Gap(8).Children(func() {
				monitorQuietButton(c.Key("quiet"), "复制证据").OnClick(func() { clicks++ })
				monitorSegment(c.Key("selected"), "全部", true).OnClick(func() { clicks++ })
				monitorIconButton(c.Key("search"), "搜索会话", monitorSearch).OnClick(func() { clicks++ })
			})
		}, 360, 70, ui.TesterOptions{Preferences: prefs})
		for _, label := range []string{"复制证据", "全部", "搜索会话"} {
			if err := tester.Click(label); err != nil {
				t.Fatal(err)
			}
		}
		if clicks != 3 {
			t.Errorf("control callbacks = %d, want 3", clicks)
		}
		r, _ := tester.Find("复制证据")
		tester.Move(r.X+r.W/2, r.Y+r.H/2)
		tester.Press(r.X+r.W/2, r.Y+r.H/2)
		tester.Advance(200 * time.Millisecond)
		tester.Release(r.X+r.W/2, r.Y+r.H/2)
		tester.Move(350, 65)
		tester.Advance(2 * time.Second)
		if tester.FramePending() {
			t.Error("feedback must finish after hover/press ends")
		}
	}
}

func TestDesignGlyphSnapshot(t *testing.T) {
	path := os.Getenv("AGENTLENS_GLYPH_SNAPSHOT")
	if path == "" {
		t.Skip("set AGENTLENS_GLYPH_SNAPSHOT to capture the sanitized native catalog")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	tester := ui.NewTester(glyphCatalogView, 980, 510)
	// Check the source catalog's deterministic order independently of map order.
	names := make([]string, 0, len(designGlyphs))
	for name := range designGlyphs {
		names = append(names, name)
	}
	slices.Sort(names)
	if len(names) != len(requiredDesignGlyphs) || tester.Image().Bounds() != image.Rect(0, 0, 980, 510) {
		t.Fatal("incomplete native catalog snapshot")
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, tester.Image()); err != nil {
		t.Fatal(err)
	}
}
