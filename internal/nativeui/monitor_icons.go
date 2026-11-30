package nativeui

import (
	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

// Compatibility names retain the existing monitor event and control API while
// every vector now comes from the editable Optical Workbench glyph sources.
var (
	monitorChevronRight = designGlyphSource("chevron-right")
	monitorChevronDown  = designGlyphSource("chevron-down")
	monitorRefresh      = designGlyphSource("refresh")
	monitorSearch       = designGlyphSource("search")
	monitorFolder       = designGlyphSource("files")
	monitorTerminal     = designGlyphSource("terminal")
	monitorFile         = designGlyphSource("file")
	monitorMessage      = designGlyphSource("assistant")
	monitorUser         = designGlyphSource("user")
	monitorBrain        = designGlyphSource("reasoning")
	monitorWarning      = designGlyphSource("warning")
	monitorCheck        = designGlyphSource("check")
	monitorCircle       = designGlyphSource("pending")
	monitorStop         = designGlyphSource("stop")
	monitorLayers       = designGlyphSource("layers")
	monitorCopy         = designGlyphSource("copy")
	monitorTarget       = designGlyphSource("target")
	monitorArrowLeft    = designGlyphSource("back")
	// Risk signals annotate evidence; they do not certify safety. Keep the
	// compatibility name but replace its shield silhouette with a finding.
	monitorShield = designGlyphSource("findings")
	monitorGit    = designGlyphSource("git")
)

func monitorIcon(c *ui.Context, icon *ui.SVG, color ui.Color) {
	designGlyphElement(c, icon, 14, color)
}

func monitorEventIcon(event bindings.Event) *ui.SVG {
	return designGlyphSource(monitorMessagePresentation(event).Glyph)
}

// Preserve the evidence-state semantics: unknown is quiet, pending is not
// success, and only explicit completion/failure uses green/red respectively.
func monitorStatusAppearance(t *ui.Theme, status string) (*ui.SVG, ui.Color) {
	switch status {
	case "running", "started", "pending":
		return monitorRefresh, t.Accent
	case "completed", "ended", "succeeded":
		return monitorCheck, t.Success
	case "failed", "aborted":
		return monitorStop, t.Danger
	default:
		return monitorCircle, t.TextMuted
	}
}

func monitorStatus(c *ui.Context, status string) {
	icon, color := monitorStatusAppearance(c.Theme(), status)
	designGlyphElement(c, icon, 12, color)
}

func monitorQuietButton(c *ui.Context, label string) ui.Element {
	t := c.Theme()
	button := ui.Button(c, label).Background(ui.Transparent).Border(0, t.Border).Radius(9).Padding(5, 7).FontSize(11).TextColor(t.TextMuted)
	if button.Hovered() {
		button = button.Background(t.SurfaceHover).TextColor(t.Text)
	}
	if button.Pressed() {
		button = button.Background(t.SurfacePressed).TextColor(t.Text)
	}
	return designFeedback(c, button)
}

// Apply after row defaults so a transparent background cannot erase hover.
// Selection stays green while neutral hover only marks the pointed-at row.
func monitorRowSurface(c *ui.Context, row ui.Element, selected bool) ui.Element {
	t := c.Theme()
	fill := ui.Transparent
	switch {
	case selected:
		fill = t.Selection
	case row.Pressed():
		fill = t.SurfacePressed
	case row.Hovered():
		fill = t.SurfaceHover
	}
	return row.Background(fill).AccessSelected(selected)
}

func monitorIconButton(c *ui.Context, label string, icon *ui.SVG) ui.Element {
	return monitorQuietButton(c, "").Label(label).Tooltip(label).Size(28, 28).Padding(6).Children(func() {
		monitorIcon(c, icon, c.Theme().TextMuted)
	})
}

func monitorSegment(c *ui.Context, label string, selected bool) ui.Element {
	t := c.Theme()
	button := monitorQuietButton(c, label).Checked(selected).Grow(1).Shrink(1).MinWidth(0).Height(27).Padding(3, 5).FontSize(11)
	if selected {
		button = button.Background(t.Selection).TextColor(t.Accent)
		if button.Hovered() || button.Pressed() {
			button = button.Background(t.Selection.Mix(t.Accent, .08)).TextColor(t.Text)
		}
	}
	return button
}
