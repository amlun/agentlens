package nativeui

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

// All previews are synthetic. No bindings initialization or disk log discovery.
func TestExportCalmReadingPreviews(t *testing.T) {
	dir := os.Getenv("AGENTLENS_CALM_PREVIEW_DIR")
	if dir == "" {
		t.Skip("set AGENTLENS_CALM_PREVIEW_DIR for synthetic reading previews")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []string{"light", "dark"} {
		for _, mode := range []string{"monitor-narrow", "focus", "follow-active", "follow-paused"} {
			app, width := screenshotApp(), 1440
			if mode == "monitor-narrow" {
				width = 980
			}
			if mode == "focus" {
				app.toggleFocusMode()
			}
			if mode == "follow-active" || mode == "follow-paused" {
				app = followFixture()
				if mode == "follow-paused" {
					app.timelinePaused = true
					app.timelineScroll.Y = 150
					app.applyTimelinePush(bindings.TimelinePush{Path: app.selected, Events: []bindings.Event{{ID: "preview-new-1", TurnID: "demo-turn", Type: "assistant", Sequence: 41, Line: 41, Text: "新增的合成日志"}, {ID: "preview-new-2", TurnID: "demo-turn", Type: "assistant", Sequence: 42, Line: 42, Text: "第二条合成更新"}}})
				}
			}
			app.theme = theme
			tt := ui.NewTester(app.viewContent, width, 900)
			tt.Advance(time.Second)
			file, err := os.Create(filepath.Join(dir, mode+"-"+theme+".png"))
			if err != nil {
				t.Fatal(err)
			}
			err = png.Encode(file, tt.Image())
			cerr := file.Close()
			if err != nil {
				t.Fatal(err)
			}
			if cerr != nil {
				t.Fatal(cerr)
			}
		}
	}
}
