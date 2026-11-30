package nativeui

import "github.com/egoist/mygo/ui"

const (
	workbenchTitleBarHeight = 48
	workbenchFont           = workbenchUIFontFamily
	workbenchMonoFont       = "monospace, SFMono-Regular, Menlo, sans-serif"
)

// workbenchTheme is the Optical Workbench identity. Native accessibility
// preferences are applied last; decorative helpers must never bypass them.
func workbenchTheme(dark bool, preferences ui.Preferences) *ui.Theme {
	t := ui.LightTheme()
	if dark {
		t = ui.DarkTheme()
		t.Background = ui.Hex("#0E1B18")
		t.Surface = ui.Hex("#172B25")
		t.SurfaceHover = ui.Hex("#28463B")
		t.SurfacePressed = ui.Hex("#355A4C")
		t.Text = ui.Hex("#EDF0F3")
		t.TextMuted = ui.Hex("#B8CCC4")
		t.Border = ui.Hex("#2A463C")
		t.Accent = ui.Hex("#A2D0BC")
		t.AccentText = ui.Hex("#13271E")
		t.Selection = ui.Hex("#2E584A")
		t.Danger = ui.Hex("#E6948D")
		t.Warning = ui.Hex("#DCBC84")
		t.Success = ui.Hex("#8AC6A4")
	} else {
		t.Background = ui.Hex("#EDF4F1")
		t.Surface = ui.Hex("#FFFFFF")
		t.SurfaceHover = ui.Hex("#BBDCCC")
		t.SurfacePressed = ui.Hex("#A9CABB")
		t.Text = ui.Hex("#21312B")
		t.TextMuted = ui.Hex("#556961")
		t.Border = ui.Hex("#C8DDD4")
		t.Accent = ui.Hex("#326C63")
		t.AccentText = ui.Hex("#FFFFFF")
		t.Selection = ui.Hex("#CBE7DB")
		t.Danger = ui.Hex("#B7453D")
		t.Warning = ui.Hex("#896020")
		t.Success = ui.Hex("#32704A")
	}
	t.AccentHover = t.Accent.Mix(t.Text, .08)
	t.AccentPressed = t.Accent.Mix(t.Text, .16)
	t.Focus = t.Accent.Alpha(.7)
	t.Font = workbenchFont
	t.Radius, t.Spacing, t.FontSize = 10, 3.5, 14
	preferences.Accent = ui.Transparent
	return t.WithPreferences(preferences)
}

func (a *App) applyWorkbenchTheme(c *ui.Context) {
	a.mu.RLock()
	source := a.theme
	a.mu.RUnlock()
	dark := c.Theme().Dark
	if source == "dark" {
		dark = true
	} else if source == "light" {
		dark = false
	}
	c.SetTheme(workbenchTheme(dark, c.Preferences()))
}

// Explicit reading sizes must follow the same preference as the theme font.
func workbenchTextSize(c *ui.Context, size float32) float32 {
	if scale := c.Preferences().TextScale; scale > 0 {
		return size * scale
	}
	return size
}

func toolbarIconButton(c *ui.Context, key, icon, label string, active bool, onClick func()) {
	t := c.Theme()
	button := ui.Button(c.Key(key), "").Size(32, 32).Padding(7).Label(label).Tooltip(label).Radius(9).Border(0, ui.Transparent).Background(ui.Transparent).OnClick(onClick)
	color := t.TextMuted
	if active {
		color = t.Accent
		if key == "focus-reading" {
			button.Background(t.Selection)
		}
	}
	if button.Hovered() || button.Pressed() {
		button.Background(t.SurfaceHover)
	}
	button = designFeedback(c, button)
	button.Children(func() { designGlyph(c, icon, 18, color) })
}
