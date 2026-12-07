package nativeui

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

func turnReviewDetailsFixture() *App {
	app := inspectorOverviewFixture()
	exitCode := int64(1)
	app.session.Current = "turn-new"
	app.session.Turns[1].Review = bindings.TurnReview{
		Status: "failed", Summary: "合成任务验证失败", FileCount: 2, VerificationCount: 1, OperationCount: 2,
		Files:         []bindings.TurnReviewFile{{Path: "synthetic/" + strings.Repeat("long-path/", 12) + "parser.go", Reads: 1, Writes: 2, Deletes: 1, LastModifiedAt: "2026-12-04T10:15:30.123456789+05:30", LastEvidence: bindings.TurnReviewEvidence{EventID: "file-event", Line: 82}}},
		Verifications: []bindings.TurnReviewVerification{{Command: "go test ./synthetic/pkg -run TestBoundary", Status: "failed", ExitCode: &exitCode, CWD: "/tmp/synthetic", Output: "synthetic test failure", Scope: bindings.TurnReviewVerificationScope{Kind: "targets", Targets: []string{"./synthetic/pkg"}, Narrowed: true}, Evidence: bindings.TurnReviewEvidence{EventID: "failed-event", Line: 81}, ResultEvidence: []bindings.TurnReviewEvidence{{EventID: "failed-event", Line: 84}}}},
		Operations:    []bindings.TurnReviewOperation{{ToolName: "shell", Command: "go test ./synthetic/pkg", Category: "verify", State: "failed", Evidence: bindings.TurnReviewEvidence{EventID: "recovered-event", Line: 83}, RetryOf: &bindings.TurnReviewEvidence{EventID: "failed-event", Line: 81}, RecoveredBy: &bindings.TurnReviewEvidence{EventID: "recovery-event", Line: 85}}},
	}
	return app
}

func TestTurnReviewDetailsUseExistingDisclosureAndEvidenceNavigation(t *testing.T) {
	for _, width := range []int{240, 340} {
		t.Run(fmt.Sprintf("width-%d", width), func(t *testing.T) {
			app := turnReviewDetailsFixture()
			before, _ := json.Marshal(app.session)
			tt := inspectorOverviewTester(app, width, 640, ui.Preferences{ReduceMotion: true})
			for _, label := range []string{"本任务文件", "验证记录", "调用与重试"} {
				if _, ok := tt.AccessByRole(ui.RoleButton, label); !ok {
					t.Fatalf("missing detail disclosure %q", label)
				}
			}
			if tt.HasText("synthetic test failure") || tt.HasText("目标：./synthetic/pkg") {
				t.Fatal("details should start collapsed")
			}
			inspectorOverviewClick(t, tt, "本任务文件")
			inspectorOverviewRequireText(t, tt, "读 1 · 写 2 · 删 1", "最后确认修改：", "另有 1 个文件")
			inspectorOverviewClick(t, tt, "查看文件记录 · 第 82 行")
			if app.selectedID != "file-event" {
				t.Fatalf("file evidence selected %q", app.selectedID)
			}
			inspectorOverviewClick(t, tt, "本任务文件")
			inspectorOverviewClick(t, tt, "验证记录")
			inspectorOverviewRequireText(t, tt, "已失败 · 退出码 1", "目标：./synthetic/pkg · 有筛选条件", "synthetic test failure", "不代表代码覆盖率")
			inspectorOverviewClick(t, tt, "查看验证结果 · 第 84 行")
			if app.selectedID != "failed-event" {
				t.Fatalf("verification evidence selected %q", app.selectedID)
			}
			inspectorOverviewClick(t, tt, "验证记录")
			inspectorOverviewClick(t, tt, "调用与重试")
			inspectorOverviewClick(t, tt, "重试了先前失败 · 第 81 行")
			if app.selectedID != "failed-event" {
				t.Fatalf("retry selected %q", app.selectedID)
			}
			inspectorOverviewClick(t, tt, "查看恢复证据 · 第 85 行")
			if app.selectedID != "recovery-event" {
				t.Fatalf("recovery selected %q", app.selectedID)
			}
			after, _ := json.Marshal(app.session)
			if string(before) != string(after) {
				t.Fatal("detail navigation mutated session DTO")
			}
		})
	}
}

func TestTurnReviewScopeDoesNotClaimMeasuredCoverage(t *testing.T) {
	for _, tc := range []struct {
		kind, want string
	}{{"repository", "命令根目录下的递归目标"}, {"command", "命令未声明具体目标"}, {"unknown", "验证范围未确定"}} {
		if got := turnReviewScopeText(bindings.TurnReviewVerificationScope{Kind: tc.kind}); got != tc.want {
			t.Errorf("scope %q=%q, want %q", tc.kind, got, tc.want)
		}
	}
}
