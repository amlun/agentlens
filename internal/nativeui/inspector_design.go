package nativeui

import (
	"github.com/amlun/agentlens/internal/i18n"
	"github.com/egoist/mygo/ui"
)

// The inspector design language: grouped rounded cards on the sidebar tone,
// a consistent 12 DIP inner rhythm, small section captions, and tinted status
// pills whose ink is always checked against the actual pill background.

const (
	inspectorCardRadius  = 10
	inspectorCardPadding = 12
)

func inspectorCard(c *ui.Context, key string) ui.Element {
	p := designPalette(c)
	return ui.Column(c.Key("inspector-card-"+key)).FillWidth().MinWidth(0).Clip().Background(p.Card).Border(1, p.Rim).Radius(inspectorCardRadius)
}

// inspectorCaption is the quiet heading above a group, never a control.
func inspectorCaption(c *ui.Context, title, trailing string) {
	p := designPalette(c)
	ui.Row(c).FillWidth().MinWidth(0).Padding(4, 2, 0).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).Grow(1).MinWidth(0).SingleLine().FontWeight(600).FontSize(11).TextColor(p.Muted)
		if trailing != "" {
			ui.Text(c, trailing).Shrink(0).SingleLine().FontSize(11).TextColor(p.Muted)
		}
	})
}

func inspectorCardDivider(c *ui.Context) {
	ui.Box(c).FillWidth().Height(1).Background(designPalette(c).Rim)
}

// inspectorTone is a status hue resolved for a tinted surface.
type inspectorTone struct{ Ink, Fill ui.Color }

func inspectorToneFor(c *ui.Context, color ui.Color) inspectorTone {
	p := designPalette(c)
	if c.Preferences().HighContrast {
		return inspectorTone{Ink: designReadableColor(color, p.Text, p.Card, p.Sidebar), Fill: ui.Transparent}
	}
	fill := color.Alpha(.14).Over(p.Card)
	return inspectorTone{Ink: designReadableColor(color, p.Text, fill, color.Alpha(.14).Over(p.Sidebar), color.Alpha(.14).Over(p.Tint.Over(p.Canvas))), Fill: fill}
}

func inspectorStateColor(c *ui.Context, state string) ui.Color {
	p, t := designPalette(c), c.Theme()
	switch state {
	case "succeeded":
		return t.Success
	case "failed":
		return t.Danger
	case "pending":
		return p.Amber
	case "permission":
		return p.Violet
	default:
		return p.Muted
	}
}

// inspectorPill is a compact tinted capsule with an optional glyph.
func inspectorPill(c *ui.Context, key, label, glyph string, color ui.Color) ui.Element {
	tone := inspectorToneFor(c, color)
	pill := ui.Row(c.Key(key)).Shrink(0).Height(20).Padding(0, 8).Gap(4).AlignItems(ui.Center).Radius(10).Background(tone.Fill)
	if c.Preferences().HighContrast {
		pill = pill.Border(1, tone.Ink)
	}
	return pill.Children(func() {
		if glyph != "" {
			designGlyphElement(c.Key(key+"-glyph"), designGlyphSource(glyph), 11, tone.Ink)
		}
		ui.Text(c, label).SingleLine().FontWeight(600).FontSize(11).TextColor(tone.Ink)
	})
}

// inspectorKeyValue is one aligned fact row inside a card.
func inspectorKeyValue(c *ui.Context, key, label, value string, ink ui.Color) {
	p := designPalette(c)
	if value == "" {
		value = i18n.T("not_recorded")
	}
	ui.Row(c.Key("kv-"+key)).FillWidth().MinWidth(0).Padding(7, inspectorCardPadding).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).Shrink(0).SingleLine().FontSize(12).TextColor(p.Muted)
		ui.Text(c, value).Grow(1).MinWidth(0).SingleLine().TextAlign(ui.End).FontSize(12).TextColor(ink).Tooltip(value)
	})
}

// inspectorProgress is a static 4 DIP meter; no animation frames.
func inspectorProgress(c *ui.Context, key string, ratio float32, color ui.Color) {
	p := designPalette(c)
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	ui.Row(c.Key("progress-" + key)).FillWidth().Height(4).Radius(2).Clip().Background(p.Rim).Children(func() {
		if ratio > 0 {
			ui.Box(c).Grow(ratio).Height(4).Radius(2).Background(color)
		}
		if ratio < 1 {
			ui.Box(c).Grow(1 - ratio).Height(4)
		}
	})
}

// inspectorDisclosureRow is a list row inside a card that reveals content in
// place. The row keeps title as its accessible label for keyboard and tests.
func inspectorDisclosureRow(c *ui.Context, key, glyph, title, note string, ink ui.Color, content func()) {
	p := designPalette(c)
	box := ui.Column(c.Key("disclosure-" + key)).FillWidth().MinWidth(0)
	open := ui.Local(box, "open", func() bool { return false })
	box.Children(func() {
		row := monitorQuietButton(c.Key("disclosure-toggle-"+key), "").Label(title).FillWidth().MinWidth(0).MinHeight(38).Padding(8, inspectorCardPadding).Radius(0).OnClick(func() { *open = !*open })
		row.Children(func() {
			ui.Row(c).FillWidth().MinWidth(0).Gap(9).AlignItems(ui.Center).Children(func() {
				if glyph != "" {
					designGlyph(c, glyph, 14, ink)
				}
				ui.Text(c, title).Grow(1).MinWidth(0).SingleLine().FontSize(13).TextColor(p.Text)
				if note != "" {
					ui.Text(c, note).Shrink(0).SingleLine().FontSize(11).TextColor(p.Muted)
				}
				icon := monitorChevronRight
				if *open {
					icon = monitorChevronDown
				}
				ui.Icon(c, icon).Size(12, 12).Shrink(0).TextColor(p.Muted)
			})
		})
		if *open {
			ui.Column(c.Key("disclosed-"+key)).FillWidth().MinWidth(0).Padding(2, inspectorCardPadding, inspectorCardPadding).Gap(8).Children(content)
		}
	})
}

// inspectorAccentCard is a neutral card with a separate 3 DIP severity stripe;
// the stripe never tints the whole outline.
func inspectorAccentCard(c *ui.Context, key string, accent ui.Color, content func()) {
	p := designPalette(c)
	ui.Row(c.Key(key)).FillWidth().MinWidth(0).Clip().Background(p.Card).Border(1, p.Rim).Radius(inspectorCardRadius).AlignItems(ui.Stretch).Children(func() {
		ui.Box(c).Width(3).Shrink(0).Background(accent)
		ui.Column(c).Grow(1).MinWidth(0).Padding(inspectorCardPadding).Gap(7).Children(content)
	})
}
