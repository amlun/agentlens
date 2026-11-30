package nativeui

import (
	"math"

	"github.com/egoist/mygo/ui"
)

// opticalPalette separates navigation, paper, and evidence surfaces. Theme
// colors remain authoritative so OS contrast preferences cannot be bypassed.
type opticalPalette struct {
	Canvas, Sidebar, Card, Rim, Accent, Tint, Text, Muted ui.Color
	Blue, Mint, Amber, Rose, Violet, Sand, Terra          ui.Color
}

func designPalette(c *ui.Context) opticalPalette {
	t := c.Theme()
	p := opticalPalette{Canvas: t.Background, Card: t.Surface, Rim: t.Border, Accent: t.Accent, Tint: t.Selection, Text: t.Text, Muted: t.TextMuted, Mint: t.Success, Amber: t.Warning, Rose: t.Danger}
	if t.Dark {
		p.Sidebar, p.Blue, p.Violet = ui.Hex("#10251F"), ui.Hex("#9BBED5"), ui.Hex("#BCB1D1")
		p.Sand, p.Terra = ui.Hex("#C9B28F"), ui.Hex("#CCA591")
	} else {
		p.Sidebar, p.Blue, p.Violet = ui.Hex("#E3EFEB"), ui.Hex("#3B647A"), ui.Hex("#736387")
		p.Sand, p.Terra = ui.Hex("#796349"), ui.Hex("#845B4C")
	}
	if c.Preferences().HighContrast {
		p.Sidebar = t.Background
		p.Blue, p.Violet, p.Sand, p.Terra = t.Text, t.Text, t.Text, t.Text
	}
	p.Muted = designReadableColor(p.Muted, p.Text, p.Canvas, p.Card, p.Sidebar, p.Tint.Over(p.Sidebar), t.SurfaceHover, t.SurfacePressed)
	return p
}

// designSemanticColor is category ink, not an inferred result state. Callers
// must retain readable category labels, and override verify/warning only when
// the log supplies an explicit result or severity. In particular a verification
// tool call alone is blue, never success green; ordinary writes are sand, not
// warning amber or deletion red.
func designSemanticColor(c *ui.Context, semantic string) ui.Color {
	p := designPalette(c)
	color := p.Muted
	switch semantic {
	case "request", "file-read", "verify":
		color = p.Blue
	case "assistant":
		color = p.Accent
	case "reasoning", "command", "permission", "git", "usage":
		color = p.Violet
	case "file-write":
		color = p.Sand
	case "file-delete":
		color = p.Rose
	case "warning":
		color = p.Amber
	}
	t := c.Theme()
	return designReadableColor(color, p.Text, p.Canvas, p.Card, p.Sidebar, t.Selection.Over(p.Card), t.SurfaceHover, t.SurfacePressed)
}

// designReadableColor keeps small text at WCAG AA on its actual opaque
// surfaces. Mixing toward theme text preserves the hue where possible and
// respects the system's high-contrast ink instead of hardcoding black/white.
func designReadableColor(color, fallback ui.Color, backgrounds ...ui.Color) ui.Color {
	readable := func(ink ui.Color) bool {
		for _, background := range backgrounds {
			if designColorContrast(ink.Over(background), background) < 4.5 {
				return false
			}
		}
		return true
	}
	if readable(color) {
		return color
	}
	for step := 1; step <= 20; step++ {
		ink := color.Mix(fallback, float32(step)/20)
		if readable(ink) {
			return ink
		}
	}
	return fallback
}

func designColorContrast(a, b ui.Color) float64 {
	linear := func(value uint8) float64 {
		x := float64(value) / 255
		if x <= .04045 {
			return x / 12.92
		}
		return math.Pow((x+.055)/1.055, 2.4)
	}
	luminance := func(color ui.Color) float64 {
		return .2126*linear(color.R) + .7152*linear(color.G) + .0722*linear(color.B)
	}
	x, y := luminance(a), luminance(b)
	return (max(x, y) + .05) / (min(x, y) + .05)
}

func designPanel(c *ui.Context, e ui.Element) ui.Element {
	p := designPalette(c)
	e = e.Background(p.Card).Border(1, p.Rim).Radius(12)
	if !c.Preferences().HighContrast && !c.Preferences().ReduceTransparency {
		e = e.Shadow(0, 2, 7, 0, p.Text.Alpha(.035))
	}
	return e
}
