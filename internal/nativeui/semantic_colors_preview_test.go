package nativeui

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Opt-in previews use the actual native views and only generated in-memory
// fixtures. The parent task can rerun this after merging message/inspector work:
// AGENTLENS_SEMANTIC_PREVIEW_DIR="$PWD/.work/previews/semantic" go test
// ./internal/nativeui -run '^TestExportSemanticColorPreviews$' -count=1
// Never write previews to build/, release assets, or a real log directory.
func TestExportSemanticColorPreviews(t *testing.T) {
	dir := os.Getenv("AGENTLENS_SEMANTIC_PREVIEW_DIR")
	if dir == "" {
		t.Skip("set AGENTLENS_SEMANTIC_PREVIEW_DIR to .work/previews/semantic for synthetic previews")
	}
	want, err := filepath.Abs(filepath.Join("..", "..", ".work", "previews", "semantic"))
	if err != nil {
		t.Fatal(err)
	}
	dir, err = filepath.Abs(dir)
	if err != nil || dir != want {
		t.Fatalf("semantic previews must only be written to %s", want)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, width := range []int{980, 1440} {
		for _, theme := range []string{"light", "dark"} {
			for _, mode := range []string{"overview", "token-usage", "hotspots-write", "hotspots-read", "hotspots-sessions", "hotspot-detail", "hotspots-high-contrast", "monitor"} {
				name := fmt.Sprintf("%s-%s-%d", mode, theme, width)
				t.Run(name, func(t *testing.T) {
					app := screenshotApp()
					app.theme, app.view = theme, viewAnalytics
					app.analytics = semanticHotspotDashboard()
					prefs := ui.Preferences{ReduceMotion: true}
					switch mode {
					case "hotspots-write", "hotspots-read", "hotspots-sessions", "hotspot-detail", "hotspots-high-contrast":
						app.analyticsPage = analyticsFiles
					case "monitor":
						app.view = viewMonitor
					}
					if mode == "hotspot-detail" {
						copy := app.analytics.Hotspots[0]
						app.selectedHotspot = &copy
					}
					if mode == "hotspots-high-contrast" {
						prefs.HighContrast, prefs.ReduceTransparency = true, true
					}
					tester := ui.NewTesterWith(app.viewContent, width, 900, ui.TesterOptions{Preferences: prefs})
					switch mode {
					case "hotspots-read":
						err = tester.Click("读取")
					case "hotspots-sessions":
						err = tester.Click("涉及会话")
					case "token-usage":
						err = tester.Click("Token 用量")
					}
					if err != nil {
						t.Fatal(err)
					}
					tester.Advance(time.Second)
					if tester.FramePending() {
						t.Fatal("semantic previews must capture a stationary native view")
					}
					file, err := os.Create(filepath.Join(dir, name+".png"))
					if err != nil {
						t.Fatal(err)
					}
					encodeErr := png.Encode(file, tester.Image())
					closeErr := file.Close()
					if encodeErr != nil {
						t.Fatal(encodeErr)
					}
					if closeErr != nil {
						t.Fatal(closeErr)
					}
				})
			}
		}
	}
}
