package nativeui

import (
	"github.com/amlun/agentlens/internal/i18n"
	"time"

	"github.com/egoist/mygo/ui"
)

const auditRailWidth = 212

// auditPageFrame mirrors the monitor's structure: a full-height quiet rail on
// the sidebar tone, and a reading column with its own toolbar row. heading is
// the current module's name; the page title lives at the top of the rail.
func auditPageFrame(c *ui.Context, title, heading, moduleKey string, header, navigation, content, footer func()) {
	p := designPalette(c)
	width, _ := c.Size()
	wide := width >= 900
	reading := func() {
		ui.Column(c).Grow(1).MinWidth(0).FillHeight().MinHeight(0).Background(p.Canvas).Children(func() {
			ui.Row(c.Key("audit-toolbar")).FillWidth().MinWidth(0).Padding(14, 28, 12).Gap(14).AlignItems(ui.Center).Children(func() {
				if heading != "" {
					ui.Text(c, heading).Shrink(0).SingleLine().FontWeight(600).FontSize(16).TextColor(p.Text)
				}
				ui.Row(c).Grow(1).MinWidth(0).Justify(ui.End).Children(header)
			})
			ui.Box(c).FillWidth().Height(1).Background(p.Rim)
			ui.Scroll(c.Key("audit-page-content-" + title + "-" + moduleKey)).Grow(1).FillWidth().MinWidth(0).MinHeight(0).Children(func() {
				ui.Row(c).FillWidth().Justify(ui.Center).Children(func() {
					designEntrance(c, ui.Column(c).FillWidth().MaxWidth(auditContentMax).MinWidth(0).Gap(18).Padding(22, 28, 28), "audit-module-"+title+"-"+moduleKey).Children(content)
				})
			})
		})
	}
	if !wide {
		ui.Column(c).Grow(1).FillWidth().MinHeight(0).Background(p.Canvas).Children(func() {
			ui.Column(c.Key("audit-rail")).FillWidth().Padding(14, 20, 12).Gap(12).Background(p.Sidebar).Children(func() {
				ui.Text(c, title).FontWeight(600).FontSize(18).TextColor(p.Text)
				navigation()
			})
			ui.Box(c).FillWidth().Height(1).Background(p.Rim)
			reading()
		})
		return
	}
	ui.Row(c).Grow(1).FillWidth().MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		ui.Column(c.Key("audit-rail")).Width(auditRailWidth).Shrink(0).FillHeight().Padding(18, 12, 12).Gap(14).Background(p.Sidebar).Children(func() {
			ui.Text(c, title).Padding(0, 6).FontWeight(600).FontSize(18).TextColor(p.Text)
			navigation()
			ui.Spacer(c)
			footer()
		})
		ui.Box(c).Width(1).FillHeight().Background(p.Rim)
		reading()
	})
}

const auditContentMax = 1000

// auditContentWidth is the usable width of the reading column.
func auditContentWidth(c *ui.Context) float32 {
	width, _ := c.Size()
	if width >= 900 {
		width -= auditRailWidth + 1
	}
	return max(0, min(width, auditContentMax)-56)
}

type auditPageModule struct{ label, description, icon string }

// auditPageModules is a vertical source list in the rail (icon tile, name and
// one quiet line) and a segmented control when the window is narrow.
func auditPageModules(c *ui.Context, key string, modules []auditPageModule, selected int, choose func(int)) {
	p := designPalette(c)
	width, _ := c.Size()
	if width < 900 {
		ui.Row(c).FillWidth().Gap(2).Padding(2).Background(p.Rim.Alpha(.45).Over(p.Sidebar)).Radius(9).Children(func() {
			for index, module := range modules {
				monitorSegment(c.Key(key+module.label), module.label, index == selected).Label(module.label).OnClick(func() { choose(index) })
			}
		})
		return
	}
	ui.Column(c).FillWidth().Gap(2).Children(func() {
		for index, module := range modules {
			active := index == selected
			button := monitorQuietButton(c.Key(key+module.label), "").Label(module.label).FillWidth().MinWidth(0).Padding(7, 8).Radius(9).OnClick(func() { choose(index) })
			if active {
				button.Background(p.Card).Border(1, p.Rim)
			}
			button.Children(func() {
				ui.Row(c).FillWidth().MinWidth(0).Gap(10).AlignItems(ui.Center).Children(func() {
					tile := ui.Row(c).Size(28, 28).Shrink(0).Radius(7).AlignItems(ui.Center).Justify(ui.Center)
					ink := p.Muted
					if active {
						ink = p.Accent
						tile.Background(p.Accent.Alpha(.13).Over(p.Card))
					} else {
						tile.Background(p.Rim.Alpha(.5).Over(p.Sidebar))
					}
					tile.Children(func() { designGlyph(c, module.icon, 15, ink) })
					ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
						ui.Text(c, module.label).SingleLine().FontWeight(map[bool]int{true: 600, false: 500}[active]).FontSize(13).TextColor(colorWhen(active, p.Text, p.Text.Alpha(.86)))
						if module.description != "" {
							ui.Text(c, module.description).SingleLine().FontSize(11).TextColor(p.Muted)
						}
					})
				})
			})
		}
	})
}

func auditTextButton(c *ui.Context, key, label string) ui.Element {
	t := c.Theme()
	button := ui.Button(c.Key(key), label).Background(ui.Transparent).Border(0, ui.Transparent).Radius(9).Padding(6, 10)
	if button.Hovered() {
		button = button.Background(t.SurfaceHover)
	}
	return designFeedback(c, button)
}

// DialogBase remains the actual native focus/input boundary. Its panel's
// finite keyframe handles first mount (a new backdrop cannot supply Enter's
// previous layout), while Transition gives subsequent color changes a curve.
func auditDialog(c *ui.Context, key string, open *bool, width, height float32, content func()) ui.Element {
	p := designPalette(c)
	windowWidth, windowHeight := c.Size()
	return ui.DialogBase(c.Key(key), open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(8, 19, 16, 0.38))
		panel.Width(min(width, max(0, windowWidth-40))).MaxHeight(max(0, windowHeight-40)).Padding(22).Gap(16).
			Background(p.Card).Border(1, p.Rim).Radius(16)
		if !c.Preferences().HighContrast && !c.Preferences().ReduceTransparency {
			panel.Shadow(0, 12, 38, 0, ui.RGBA(8, 19, 16, 0.22))
		}
		if !c.Preferences().ReduceMotion && !c.Preferences().HighContrast {
			panel.Transition(ui.ElementTransition{Duration: 180 * time.Millisecond, Colors: true, Enter: &ui.Motion{Opacity: 0, Scale: .98}})
			phase := panel.Keyframes("audit-dialog-enter", []ui.Keyframe{{Value: 0}, {Value: 1, At: 180 * time.Millisecond, Ease: ui.EaseOut}})
			panel.Opacity(phase).Scale(.98+.02*phase, .98+.02*phase)
		}
		if height > 0 {
			panel.Height(min(height, max(0, windowHeight-40)))
		}
		content()
	})
}

func (a *App) auditPageFooter(c *ui.Context) {
	p := designPalette(c)
	auditTextButton(c, "audit-page-command", i18n.T("search_commands_k")).FillWidth().TextColor(p.Muted).FontSize(12).OnClick(func() {
		a.mu.Lock()
		a.commandOpen, a.commandQuery = true, ""
		a.mu.Unlock()
	})
}

// auditSection is a caption above a grouped card, the same grammar as the
// inspector and macOS settings forms.
func auditSection(c *ui.Context, key, title, trailing string, content func()) {
	ui.Column(c.Key("audit-section-" + key)).FillWidth().MinWidth(0).Gap(8).Children(func() {
		if title != "" {
			p := designPalette(c)
			ui.Row(c).FillWidth().MinWidth(0).Padding(0, 4).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, title).Grow(1).MinWidth(0).SingleLine().FontWeight(600).FontSize(12).TextColor(p.Muted)
				if trailing != "" {
					ui.Text(c, trailing).Shrink(0).SingleLine().FontSize(12).TextColor(p.Muted)
				}
			})
		}
		auditCard(c, key).Children(content)
	})
}

func auditCard(c *ui.Context, key string) ui.Element {
	p := designPalette(c)
	card := ui.Column(c.Key("audit-card-"+key)).FillWidth().MinWidth(0).Clip().Background(p.Card).Border(1, p.Rim).Radius(12)
	if !c.Preferences().HighContrast && !c.Preferences().ReduceTransparency {
		card = card.Shadow(0, 1, 3, 0, p.Text.Alpha(.04))
	}
	return card
}

// auditRow is one form row inside an auditCard: icon tile, title, quiet
// description and a trailing control; below places the control under the
// text (for wide pickers) or when the window is narrow.
func auditRow(c *ui.Context, key, glyph, title, description string, tone ui.Color, below bool, control func()) {
	p := designPalette(c)
	stacked := below || auditContentWidth(c) < 520
	ui.Column(c.Key("audit-row-"+key)).FillWidth().MinWidth(0).Padding(14, 16).Gap(12).Children(func() {
		ui.Row(c).FillWidth().MinWidth(0).Gap(12).AlignItems(ui.Center).Children(func() {
			if glyph != "" {
				ui.Row(c).Size(30, 30).Shrink(0).Radius(8).Background(tone.Alpha(.13).Over(p.Card)).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
					designGlyph(c, glyph, 16, designReadableColor(tone, p.Text, tone.Alpha(.13).Over(p.Card)))
				})
			}
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Text(c, title).FillWidth().SingleLine().FontWeight(600).FontSize(13).TextColor(p.Text)
				if description != "" {
					ui.Text(c, description).FillWidth().Wrap().FontSize(12).LineHeight(1.45).TextColor(p.Muted)
				}
			})
			if !stacked && control != nil {
				ui.Row(c).Shrink(0).Gap(8).AlignItems(ui.Center).Children(control)
			}
		})
		if stacked && control != nil {
			ui.Row(c).FillWidth().MinWidth(0).Wrap().Gap(8).AlignItems(ui.Center).Padding(0, 0, 0, colorWhenFloat(glyph != "", 42, 0)).Children(control)
		}
	})
}

func colorWhenFloat(condition bool, yes, no float32) float32 {
	if condition {
		return yes
	}
	return no
}

// auditStat is a compact figure tile: icon, label, number and one note.
func auditStat(c *ui.Context, key, glyph, label, value, note string, tone ui.Color, extra func()) ui.Element {
	p := designPalette(c)
	card := auditCard(c, "stat-"+key).Padding(14, 16).Gap(10).MinHeight(104)
	return card.Children(func() {
		ui.Row(c).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Size(24, 24).Shrink(0).Radius(6).Background(tone.Alpha(.13).Over(p.Card)).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				designGlyph(c, glyph, 13, designReadableColor(tone, p.Text, tone.Alpha(.13).Over(p.Card)))
			})
			ui.Text(c, label).Grow(1).MinWidth(0).SingleLine().FontWeight(500).FontSize(12).TextColor(p.Muted)
		})
		ink := designReadableColor(tone, p.Text, p.Card, c.Theme().SurfaceHover)
		number := ui.Text(c.Key("analytics-value-"+key), value).SingleLine().FontWeight(650).FontSize(24).TextColor(ink)
		if !c.Preferences().ReduceMotion && !c.Preferences().HighContrast {
			number.ContentTransition(ui.ContentTransition{Numeric: true, Animation: &ui.Animation{Duration: 220 * time.Millisecond, Ease: ui.EaseOut}})
		}
		if extra != nil {
			extra()
		}
		if note != "" {
			ui.Text(c, note).FillWidth().SingleLine().FontSize(11).TextColor(p.Muted).Tooltip(note)
		}
	})
}
