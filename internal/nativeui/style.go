package nativeui

import "github.com/egoist/mygo/ui"

const (
	workbenchFont     = "system-ui, PingFang SC, sans-serif"
	workbenchMonoFont = "monospace, PingFang SC, sans-serif"
)

// workbenchTheme is the Optical Workbench identity. Native accessibility
// preferences are applied last; decorative helpers must never bypass them.
func workbenchTheme(dark bool, preferences ui.Preferences) *ui.Theme {
	t := ui.LightTheme()
	if dark {
		t = ui.DarkTheme()
		t.Background = ui.Hex("#111A19")
		t.Surface = ui.Hex("#1B2926")
		t.SurfaceHover = ui.Hex("#2B3638")
		t.SurfacePressed = ui.Hex("#354448")
		t.Text = ui.Hex("#EDF0F3")
		t.TextMuted = ui.Hex("#C0CBD2")
		t.Border = ui.Hex("#2E4038")
		t.Accent = ui.Hex("#A2D0BC")
		t.AccentText = ui.Hex("#13271E")
		t.Selection = ui.Hex("#35584B")
		t.Danger = ui.Hex("#E6948D")
		t.Warning = ui.Hex("#DCBC84")
		t.Success = ui.Hex("#8AC6A4")
	} else {
		t.Background = ui.Hex("#F5F6F2")
		t.Surface = ui.Hex("#FFFFFF")
		t.SurfaceHover = ui.Hex("#E0E5E8")
		t.SurfacePressed = ui.Hex("#D6DFDC")
		t.Text = ui.Hex("#22292F")
		t.TextMuted = ui.Hex("#59636B")
		t.Border = ui.Hex("#DCE3DC")
		t.Accent = ui.Hex("#326C63")
		t.AccentText = ui.Hex("#FFFFFF")
		t.Selection = ui.Hex("#CFE4DC")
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
