package nativeui

import (
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

// Content changes only animate after an explicit interaction. Stable element
// keys preserve their identity; no timer or looping repaint is scheduled here.
func monitorContentFade(c *ui.Context, element ui.Element) ui.Element {
	preferences := c.Preferences()
	if preferences.ReduceMotion || preferences.HighContrast {
		return element
	}
	return element.ContentTransition(ui.ContentTransition{Animation: &ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseOut}})
}

func monitorBadge(c *ui.Context, key, label string, color ui.Color) {
	p := designPalette(c)
	ui.Text(c.Key(key), label).SingleLine().FontSize(11).TextColor(color).Padding(2, 6).Background(p.Sidebar).Border(1, p.Rim).Radius(6)
}

func monitorEventKind(event bindings.Event) string {
	return monitorMessagePresentation(event).Label
}
