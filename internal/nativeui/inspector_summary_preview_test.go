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

// Opt-in exports use only screenshotApp's in-memory synthetic session, never
// discovery, real logs, bindings initialization or external services.
func TestExportInspectorSummaryPreviews(t *testing.T) {
	if os.Getenv("AGENTLENS_COMPACT_PREVIEW") != "1" {
		t.Skip("set AGENTLENS_COMPACT_PREVIEW=1 for synthetic compact previews")
	}
	dir, err := filepath.Abs(filepath.Join("..", "..", ".work", "previews", "right-v2"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, width := range []int{980, 1440} {
		for _, theme := range []string{"light", "dark"} {
			for _, reduce := range []bool{false, true} {
				for _, mode := range []string{"overview", "detail", "hints", "empty"} {
					name := fmt.Sprintf("inspector-%s-%s-%d-reduce-%t", mode, theme, width, reduce)
					t.Run(name, func(t *testing.T) {
						app := screenshotApp()
						app.theme = theme
						app.inspectorTab = inspectorOverview
						if mode == "detail" {
							app.inspectorTab = inspectorMessage
						}
						if mode == "hints" {
							app.inspectorTab = inspectorRisk
						}
						if mode == "empty" {
							app.sessions, app.session, app.events, app.detail, app.selectedID = nil, nil, nil, nil, ""
						}
						tt := ui.NewTesterWith(app.viewContent, width, 900, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: reduce}})
						if mode == "detail" {
							compactInspectorClick(t, tt, "消息详情", width, 900)
						}
						tt.Advance(time.Second)
						if tt.FramePending() {
							t.Fatal("compact preview must be stationary")
						}
						file, err := os.Create(filepath.Join(dir, name+".png"))
						if err != nil {
							t.Fatal(err)
						}
						encodeErr, closeErr := png.Encode(file, tt.Image()), file.Close()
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
}
