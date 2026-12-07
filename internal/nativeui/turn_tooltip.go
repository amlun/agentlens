package nativeui

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// Keep long task goals inside the narrowest inspector-sized viewport. The
// anchor exposes the unabridged goal independently of a visual hover bubble.
func monitorTurnTooltip(c *ui.Context, anchor ui.Element, objective string) {
	if strings.TrimSpace(objective) == "" {
		return
	}
	anchor.Description(objective)
	p := designPalette(c)
	ui.TooltipBase(c, anchor, func(tip ui.Element) {
		tip.MaxWidth(232).Padding(5, 8).Background(p.Card).Border(1, p.Rim).Radius(6).TextColor(p.Text)
		if !c.Preferences().HighContrast && !c.Preferences().ReduceTransparency {
			tip.Shadow(0, 2, 8, 0, ui.RGBA(8, 19, 16, .16))
		}
		tip.Children(func() { ui.Text(c, objective).FillWidth().Wrap().FontSize(11) })
	})
}
