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

// These previews never initialize bindings or read local logs. The example
// patch and reasoning summary are constructed solely for native UI inspection.
func TestExportMessageReadingPreviews(t *testing.T) {
	dir := os.Getenv("AGENTLENS_MESSAGE_PREVIEW_DIR")
	if dir == "" {
		t.Skip("set AGENTLENS_MESSAGE_PREVIEW_DIR to export synthetic message previews")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []string{"light", "dark"} {
		app := screenshotApp()
		app.theme = theme
		app.events[2].Tool.Input = "*** Begin Patch\n*** Update File: internal/config/load.go\n@@\n- return decode(data)\n+ if len(data) == 0 {\n+     return Config{}, ErrEmptyInput\n+ }\n+ return decode(data)\n*** End Patch"
		app.events[2].Tool.State, app.events[2].Tool.StateEvidence = "succeeded", "补丁应用完成；测试结果见后续验证记录。"
		reasoning := bindings.Event{ID: "demo-reasoning", Type: "reasoning", TurnID: "demo-turn", Line: 20, Text: "先检查配置加载的边界，再补充输入校验；保持默认值与错误返回方式。"}
		app.events = append(app.events[:2], append([]bindings.Event{reasoning}, app.events[2:]...)...)
		for index := range app.events {
			app.events[index].Sequence = uint64(index + 1)
			app.events[index].Time = time.Date(2026, 11, 28, 10, 50+index, 0, 0, time.UTC).Format(time.RFC3339)
		}
		app.inspectTimelineEvent(app.events[3])
		tt := ui.NewTester(app.viewContent, 1440, 1020)
		tt.Advance(time.Second)
		for _, event := range app.events {
			if _, ok := tt.Find("查看事件 " + event.ID); !ok {
				t.Fatal("summary row missing from native preview: " + event.ID)
			}
		}
		if app.inspectorTab != inspectorMessage || !tt.HasText(app.events[3].Tool.Input) || tt.HasText("会话总览") {
			t.Fatal("message tab lost immediate detail or repeated overview")
		}
		if tt.FramePending() {
			t.Fatal("message preview has unbounded decorative motion")
		}
		path := filepath.Join(dir, "monitor-"+theme+".png")
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(f, tt.Image())
		closeErr := f.Close()
		if err != nil {
			t.Fatal(err)
		}
		if closeErr != nil {
			t.Fatal(closeErr)
		}
	}
}
