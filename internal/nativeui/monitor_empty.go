package nativeui

import "github.com/egoist/mygo/ui"

func monitorEmptyState(c *ui.Context, title, description string) {
	monitorFocusEmpty(c, title, description, 120)
}

// Only the primary timeline has the focus artwork. Repeating the same scene
// in both companion panes dilutes hierarchy and makes a quiet tool feel busy.
func monitorFocusEmpty(c *ui.Context, title, description string, width float32) {
	p := designPalette(c)
	primary := width >= 200
	box := ui.Column(c.Key("monitor-empty-"+title)).FillWidth().MinWidth(0).Padding(24, 20).Gap(12).AlignItems(ui.Center)
	if primary {
		box = box.Grow(1).MinHeight(0).Justify(ui.Center).Padding(28, 24).Gap(16)
	}
	designEntrance(c, box, "monitor-empty-"+title).Children(func() {
		if primary {
			designIllustration(c, "session-focus", 260)
			ui.Text(c, title).FillWidth().Wrap().Bold().FontSize(20).TextAlign(ui.Center).TextColor(p.Text)
			ui.Text(c, description).FillWidth().MaxWidth(380).Wrap().FontSize(12).LineHeight(1.7).TextAlign(ui.Center).TextColor(p.Muted)
		} else {
			designGlyph(c, "target", 20, p.Muted)
			ui.Text(c, title).FillWidth().Wrap().Bold().FontSize(13).TextColor(p.Text)
			ui.Text(c, description).FillWidth().Wrap().FontSize(12).LineHeight(1.6).TextColor(p.Muted)
		}
	})
}
