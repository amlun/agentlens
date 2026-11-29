package nativeui

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/amlun/agentlens/internal/guardrails"
	"github.com/egoist/mygo/ui"
)

// Every value is constructed; no backend or real session logs are used.
func inspectorStatePreviewApp(theme string) *App {
	app := screenshotApp()
	app.theme = theme
	for index, item := range []struct{ id, command, state, output string }{
		{"demo-failed", "go test ./internal/api/...", "failed", "--- FAIL: TestValidate (0.00s)\n    api_test.go:42: synthetic failure: expected valid input\nFAIL\texample.test/atlas/internal/api\t0.012s"},
		{"demo-pending", "go build ./cmd/demo", "pending", ""},
		{"demo-unknown", "inspect synthetic environment", "unknown", "partial output; completion not recorded"},
	} {
		category := "other"
		if index == 0 {
			category = "verify"
		}
		app.events = append(app.events, bindings.Event{ID: item.id, Type: "tool", TurnID: "demo-turn", Sequence: uint64(6 + index), Line: uint64(40 + index*4), Time: time.Date(2026, 11, 28, 10, 55+index, 0, 0, time.UTC).Format(time.RFC3339), Tool: &bindings.Tool{Name: "exec", Input: item.command, State: item.state, Output: item.output, Category: category}})
	}
	app.session.Digest.TotalTools = 6
	app.session.Turns[0].Tools, app.session.Turns[0].Failed = 6, 1
	app.session.Digest.VerifyRuns, app.session.Digest.VerifyPassed = 2, 1
	app.session.Digest.UnresolvedFailures = 1
	app.session.Digest.Phases = bindings.PhaseCounts{Explore: 1, Mutate: 1, Verify: 2, Other: 2}
	app.session.Digest.Failures = []bindings.FailureDiagnostic{{EventID: "demo-failed", TurnID: "demo-turn", Command: "go test ./internal/api/...", ToolName: "exec", Evidence: "synthetic failure: expected valid input", Line: 40}}
	app.session.Risk.RiskLevel, app.session.Risk.FindingCount, app.session.Risk.RiskScore = "p1", 2, 46
	app.session.Risk.Findings = []guardrails.Finding{
		{ID: "demo-f1", Severity: "p1", Title: "变更后缺少验证", WhyItMatters: "最后一次变更之后没有观察到通过的验证记录。", Count: 1, EvidenceIDs: []string{"demo-failed"}, ActionCmd: "go test ./..."},
		{ID: "demo-f2", Severity: "p2", Title: "连续重复调用", WhyItMatters: "同一输入的多次调用需回查上下文。", Count: 2, EvidenceIDs: []string{"demo-read"}},
	}
	app.session.Coverage = bindings.Coverage{Records: 48, Ignored: 6}
	return app
}

func TestExportInspectorStatePreviews(t *testing.T) {
	if os.Getenv("AGENTLENS_COMPACT_PREVIEW") != "1" {
		t.Skip("opt-in synthetic native state previews")
	}
	dir := filepath.Join("..", "..", ".work", "previews", "right-v3")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	save := func(name string, tt *ui.Tester) {
		file, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(file, tt.Image())
		closeErr := file.Close()
		if err != nil {
			t.Fatal(err)
		}
		if closeErr != nil {
			t.Fatal(closeErr)
		}
	}
	for _, theme := range []string{"light", "dark"} {
		for _, view := range []struct {
			name     string
			tab      int
			selected string
		}{{"overview", inspectorOverview, "demo-test"}, {"message", inspectorMessage, "demo-failed"}, {"message-ok", inspectorMessage, "demo-test"}, {"risk", inspectorRisk, "demo-test"}} {
			for _, width := range []int{1440, 980} {
				app := inspectorStatePreviewApp(theme)
				app.inspectorTab, app.selectedID = view.tab, view.selected
				for index := range app.events {
					if app.events[index].ID == view.selected {
						app.detail = &app.events[index]
					}
				}
				tt := ui.NewTester(app.viewContent, width, 900)
				tt.Advance(time.Second)
				if tt.FramePending() {
					t.Fatal("synthetic preview did not settle")
				}
				suffix := ""
				if width != 1440 {
					suffix = "-980"
				}
				save(view.name+"-"+theme+suffix, tt)
			}
		}
	}
	app := inspectorStatePreviewApp("light")
	app.inspectorTab = inspectorOverview
	tt := ui.NewTester(app.viewContent, 1440, 900)
	row, ok := tt.Find("打开会话 " + app.sessions[0].ID)
	if !ok {
		t.Fatal("synthetic session row missing")
	}
	tt.Move(row.X+row.W/2, row.Y+row.H/2)
	tt.Advance(time.Second)
	if _, ok = tt.Find("会话简览"); !ok {
		t.Fatal("synthetic compact tooltip missing")
	}
	save("session-tooltip", tt)
}
