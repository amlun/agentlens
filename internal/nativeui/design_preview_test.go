package nativeui

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/store"
	"github.com/egoist/mygo/ui"
)

// Opt-in previews are built from the actual native views and synthetic data.
// There is no connection to session discovery or a real on-disk index.
func TestExportOpticalDesignPreviews(t *testing.T) {
	dir := os.Getenv("AGENTLENS_DESIGN_PREVIEW_DIR")
	if dir == "" {
		t.Skip("set AGENTLENS_DESIGN_PREVIEW_DIR for synthetic optical previews")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []string{"light", "dark"} {
		for _, page := range []string{"empty-monitor", "empty-analytics", "empty-rules", "appearance", "monitor-narrow", "command-palette", "monitor-high-contrast"} {
			app := screenshotApp()
			app.theme = theme
			width, height := 1440, 900
			prefs := ui.Preferences{}
			switch page {
			case "empty-monitor":
				app.sessions = nil
				app.session = nil
				app.events = nil
				app.detail = nil
				app.selected = ""
				app.selectedID = ""
			case "empty-analytics":
				app.view = viewAnalytics
				app.analytics = &store.AnalyticsDashboard{}
			case "empty-rules":
				app.view, app.settingsPage = viewSettings, settingsRules
				app.rules = nil
			case "appearance":
				app.view = viewSettings
				app.settingsPage = settingsAppearance
			case "monitor-narrow":
				width, height = 980, 700
			case "command-palette":
				app.commandOpen = true
			case "monitor-high-contrast":
				prefs = ui.Preferences{ReduceMotion: true, HighContrast: true, ReduceTransparency: true}
			}
			tester := ui.NewTester(app.viewContent, width, height)
			tester.SetPreferences(prefs)
			tester.Advance(time.Second)
			path := filepath.Join(dir, page+"-"+theme+".png")
			f, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			err = png.Encode(f, tester.Image())
			closeErr := f.Close()
			if err != nil {
				t.Fatal(err)
			}
			if closeErr != nil {
				t.Fatal(closeErr)
			}
		}
	}
}
