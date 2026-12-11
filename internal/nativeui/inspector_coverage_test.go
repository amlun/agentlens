package nativeui

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

func TestInspectorCoverageShowsUnknownItemsAndDegradationReasons(t *testing.T) {
	for _, width := range []int{240, 340} {
		t.Run(fmt.Sprintf("width-%d", width), func(t *testing.T) {
			app := &App{session: &bindings.SessionView{
				Summary:  bindings.SessionSummary{IndexStatus: "partial", IndexError: "合成索引降级原因"},
				Coverage: bindings.Coverage{Records: 2, Ignored: 3, Unknown: 5, UnknownTypes: []string{"assistant/synthetic-block"}},
				Warnings: []string{"line 2: synthetic invalid JSON"},
			}}
			before, _ := json.Marshal(app.session)
			tt := ui.NewTester(func(c *ui.Context) {
				ui.Column(c).Fill().Children(func() { app.inspectorOverviewChecks(c, app.session) })
			}, width, 900)
			label := "部分解析 · 统计仅覆盖已识别的会话证据"
			if tt.HasText("assistant/synthetic-block") {
				t.Fatal("parsing details should initially be collapsed")
			}
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
			for _, text := range []string{"已扫描记录", "已忽略项", "未识别项", "未支持类型 · assistant/synthetic-block", "合成索引降级原因", "line 2: synthetic invalid JSON", "未识别项和忽略项按记录或内容块计数"} {
				if !tt.HasText(text) {
					t.Errorf("missing parsing context %q", text)
				}
			}
			for _, info := range tt.AccessAll() {
				if info.Role == ui.RoleText && !info.Offscreen && (info.Bounds.X < -.5 || info.Bounds.X+info.Bounds.W > float32(width)+.5) {
					t.Fatalf("parsing content escapes the narrow inspector: %+v", info)
				}
			}
			after, _ := json.Marshal(app.session)
			if string(before) != string(after) {
				t.Fatal("parsing presentation changed source counters or warnings")
			}
		})
	}
}
