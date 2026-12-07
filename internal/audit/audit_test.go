package audit

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/analyze"
	"github.com/amlun/agentlens/internal/guardrails"
	"github.com/amlun/agentlens/internal/model"
	"github.com/amlun/agentlens/internal/session"
	"github.com/amlun/agentlens/internal/store"
)

func TestProjectReportExplainsIncompleteCoverageAndRedactsResourceIdentity(t *testing.T) {
	d := store.AnalyticsDashboard{TotalSessions: 2, PartialSessions: 1, FailedSessions: 1,
		Projects: []store.ProjectOption{{CWD: "/Users/alice/proj"}},
		Hotspots: []store.HotspotFile{{ResourceKey: "file:/Users/alice/proj/.env", ResolvedPath: "/Users/alice/proj/.env", Path: ".env"}},
	}
	report := BuildProjectReport(d, true)
	if !strings.Contains(report.Markdown, "无完整变更会话可评估") || !strings.Contains(report.Markdown, "不能据此判断无风险") {
		t.Fatalf("missing coverage qualification: %s", report.Markdown)
	}
	if strings.Contains(report.JSON, "/Users/alice") || strings.Contains(report.JSON, ".env") {
		t.Fatalf("new identity fields leaked raw paths: %s", report.JSON)
	}
	if d.Hotspots[0].ResourceKey != "file:/Users/alice/proj/.env" {
		t.Fatal("redaction mutated raw identity")
	}
}

func TestSessionReportCannotClaimVerificationWithIncompleteEvidence(t *testing.T) {
	for _, source := range []string{"unknown record", "parse warning"} {
		t.Run(source, func(t *testing.T) {
			s, sum := fixtureSession("/work", toolEvent("w", 1, "Write", "main.go", model.PathWrite))
			s.Usage = model.Usage{}
			if source == "unknown record" {
				s.Coverage.Unknown = 1
			} else {
				s.Events = append(s.Events, model.Event{ID: "bad", Type: model.ParseWarning})
			}
			s.Events = append(s.Events, model.Event{ID: "v", Type: model.ToolEvent, Source: model.SourceReference{Line: 2}, Tool: &model.ToolOperation{Name: "shell", Input: `{"command":"go test ./..."}`, State: model.Succeeded, StateEvidence: "exit_code 0"}})
			d, eval := evaluate(s, sum)
			r := BuildSessionReport(s, sum, d, eval, false)
			if strings.Contains(r.Markdown, "✅ 已形成验证闭环") || strings.Contains(r.Markdown, "✅ 未触发任何风控红线") || !strings.Contains(r.Markdown, "日志未完整解析") {
				t.Fatalf("partial evidence reported as clean: %s", r.Markdown)
			}
			var payload struct {
				Coverage     struct{ Status string }
				Verification struct {
					Status           string
					EvidenceComplete bool
					VerifyPassed     int
				}
				Risk struct{ Level string }
			}
			if err := json.Unmarshal([]byte(r.JSON), &payload); err != nil {
				t.Fatal(err)
			}
			if payload.Coverage.Status != "partial" || payload.Verification.Status != "unknown" || payload.Verification.EvidenceComplete || payload.Verification.VerifyPassed != 1 || payload.Risk.Level != "unknown" {
				t.Fatalf("JSON conclusions or observed counts are wrong: %s", r.JSON)
			}
		})
	}
}

func toolEvent(id string, line uint64, name, path string, dir model.PathDirection) model.Event {
	input, _ := json.Marshal(map[string]string{"path": path})
	return model.Event{
		ID: id, Type: model.ToolEvent, TurnID: "t1",
		Source: model.SourceReference{Line: line},
		Tool: &model.ToolOperation{
			Name: name, Input: string(input), State: model.Succeeded,
			Paths: []model.PathTouch{{Path: path, Direction: dir}},
		},
	}
}

func fixtureSession(cwd string, events ...model.Event) (model.Session, session.Summary) {
	s := model.Session{
		ID: "sess-1234567890", Agent: "codex", Path: cwd + "/.codex/log.jsonl", CWD: cwd, Version: "0.164.0",
		Usage:  model.Usage{Input: 1_000_000, CachedInput: 600_000, Output: 100_000},
		Events: events,
	}
	sum := session.Summary{
		ID: s.ID, Agent: s.Agent, Path: s.Path, CWD: cwd, Version: s.Version, Objective: "修复登录 | 回归",
		UpdatedAt: time.Now(), Activity: "ended",
	}
	return s, sum
}

func evaluate(s model.Session, sum session.Summary) (analyze.Digest, guardrails.Evaluation) {
	digest := analyze.ComputeDigest(s)
	return digest, guardrails.Evaluate(s, digest, sum.Activity, guardrails.DefaultRules())
}

func TestSessionReportMarkdownAndJSON(t *testing.T) {
	s, sum := fixtureSession("/Users/alice/work/proj",
		toolEvent("e1", 11, "Write", "/Users/alice/work/proj/internal/app.go", model.PathWrite),
		toolEvent("e2", 12, "Read", "/Users/alice/work/proj/.env", model.PathRead),
	)
	digest, eval := evaluate(s, sum)
	if eval.RiskLevel != "p0" {
		t.Fatalf("fixture should be p0, got %s", eval.RiskLevel)
	}

	r := BuildSessionReport(s, sum, digest, eval, false)
	if r.Scope != "session" || r.Redacted || r.Title == "" || r.GeneratedAt == "" {
		t.Fatalf("report meta %+v", r)
	}
	for _, want := range []string{
		"## 🛡️ AgentLens AI 变更与安全审计摘要",
		"会话 ID", "sess-1234567890", "codex", "0.164.0", "/Users/alice/work/proj", "修复登录 \\| 回归",
		"综合风控定级", "P0",
		"变更与测试验证闭环", "修改文件数", "未恢复失败", "改后未复测",
		"风控护栏命中明细", "#L12", "git status --ignored -s",
		"变更文件影响清单", "/Users/alice/work/proj/internal/app.go",
		"> 注：本报告基于本地代理会话日志证据自动生成；路径触碰与退出码为观察事实，风控评定为本地启发式规则提示。",
	} {
		if !strings.Contains(r.Markdown, want) {
			t.Errorf("markdown missing %q\n%s", want, r.Markdown)
		}
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(r.JSON), &payload); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, r.JSON)
	}
	risk, ok := payload["risk"].(map[string]any)
	if !ok {
		t.Fatalf("missing risk payload: %s", r.JSON)
	}
	if _, leaked := risk["cacheHitRatio"]; leaked {
		t.Fatalf("shareable report exposes internal cache ratio: %s", r.JSON)
	}
	if payload["scope"] != "session" || payload["redacted"] != false {
		t.Fatalf("json payload %v", payload)
	}
}

func TestSessionReportRedactsHomeAndSensitiveNames(t *testing.T) {
	s, sum := fixtureSession("/Users/alice/work/proj",
		toolEvent("e1", 11, "Write", "/Users/alice/work/proj/internal/app.go", model.PathWrite),
		toolEvent("e2", 12, "Read", "/Users/alice/work/proj/.env", model.PathRead),
		toolEvent("e3", 13, "Write", "/home/bob/other/notes.txt", model.PathWrite),
	)
	digest, eval := evaluate(s, sum)
	r := BuildSessionReport(s, sum, digest, eval, true)
	if !r.Redacted {
		t.Fatal("redacted flag missing")
	}
	for _, out := range []string{r.Markdown, r.JSON} {
		for _, leak := range []string{"/Users/alice", "/home/bob", "alice", "bob", ".env"} {
			if strings.Contains(out, leak) {
				t.Errorf("redacted output leaks %q:\n%s", leak, out)
			}
		}
	}
	if strings.Contains(r.Markdown, "internal/app.go") || !strings.Contains(r.Markdown, "已脱敏") {
		t.Errorf("redacted output must omit all paths and explain omissions:\n%s", r.Markdown)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(r.JSON), &payload); err != nil || payload["redacted"] != true {
		t.Fatalf("json %v err %v", payload, err)
	}
}

func TestSessionReportCleanSession(t *testing.T) {
	s, sum := fixtureSession("/work/clean",
		toolEvent("e1", 2, "Read", "/work/clean/README.md", model.PathRead),
	)
	s.Usage = model.Usage{Input: 100, Output: 10}
	digest, eval := evaluate(s, sum)
	r := BuildSessionReport(s, sum, digest, eval, false)
	if !strings.Contains(r.Markdown, "✅ 未触发任何风控红线") {
		t.Errorf("clean session should declare no findings:\n%s", r.Markdown)
	}
}

func TestSessionReportListsForecasts(t *testing.T) {
	var events []model.Event
	for i := 0; i < 11; i++ {
		events = append(events, toolEvent("w"+string(rune('a'+i)), uint64(2+i), "Write", "/work/big/f"+string(rune('a'+i))+".go", model.PathWrite))
	}
	s, sum := fixtureSession("/work/big", events...)
	digest, eval := evaluate(s, sum)
	if len(eval.Forecasts) == 0 {
		t.Fatal("fixture should raise forecasts")
	}
	r := BuildSessionReport(s, sum, digest, eval, false)
	if !strings.Contains(r.Markdown, "风险趋势预警") || !strings.Contains(r.Markdown, eval.Forecasts[0].Title) {
		t.Errorf("forecast missing:\n%s", r.Markdown)
	}
}

func dashboard() store.AnalyticsDashboard {
	return store.AnalyticsDashboard{
		DaysFilter:       30,
		Projects:         []store.ProjectOption{{Project: "proj", CWD: "/Users/alice/work/proj", Sessions: 3}},
		TotalSessions:    3,
		MutatingSessions: 2,
		VerifiedSessions: 1,
		VerificationRate: 0.5,
		TotalInputTokens: 2_000_000, TotalCachedTokens: 1_000_000, TotalOutputTokens: 50_000, CacheHitRatio: 0.5,
		EstimatedCostUSD: 4.25, CacheSavedUSD: 2.25,
		P0Sessions: 1, P1Sessions: 1, UnresolvedFailures: 2,
		Hotspots: []store.HotspotFile{
			{Path: "/Users/alice/work/proj/internal/app.go", Project: "proj", SessionsTouched: 3, TotalWrites: 5, AssociatedFailures: 2, LatestSessionPath: "/Users/alice/.codex/s.jsonl", LatestLine: 9},
			{Path: "/Users/alice/work/proj/.env", Project: "proj", SessionsTouched: 1, TotalReads: 2, Sensitive: true, LatestSessionPath: "/Users/alice/.codex/s.jsonl"},
		},
		Findings: []store.AuditFindingRow{
			{SessionPath: "/Users/alice/.codex/s.jsonl", SessionID: "s1", Project: "proj", UpdatedAt: "2026-11-14T10:00:00+08:00", RuleID: "sensitive_credentials", Severity: "p0", Title: "触碰敏感凭据路径：/Users/alice/work/proj/.env", Message: "msg", ActionCmd: "git status --ignored -s", FirstLine: 12, Count: 1},
			{SessionPath: "/Users/alice/.codex/s2.jsonl", SessionID: "s2", Project: "proj", UpdatedAt: "2026-11-13T10:00:00+08:00", RuleID: "external_network", Severity: "p1", Title: "调用外部网络命令：curl", Message: "msg", FirstLine: 4, Count: 2},
			{SessionPath: "/Users/alice/.codex/s3.jsonl", SessionID: "s3", Project: "proj", UpdatedAt: "2026-11-12T10:00:00+08:00", RuleID: "cost_budget", Severity: "p2", Title: "估算成本超预算", Message: "msg", Count: 1},
		},
	}
}

func TestProjectReport(t *testing.T) {
	r := BuildProjectReport(dashboard(), false)
	if r.Scope != "project" || r.Redacted || r.Title == "" {
		t.Fatalf("meta %+v", r)
	}
	for _, want := range []string{
		"AgentLens", "近 30 天", "会话总数", "验证闭环率", "50%", "$4.25", "P0", "P1",
		"触碰敏感凭据路径", "调用外部网络命令", "#L12", "高频变更与脆弱文件", "internal/app.go",
	} {
		if !strings.Contains(r.Markdown, want) {
			t.Errorf("project markdown missing %q\n%s", want, r.Markdown)
		}
	}
	if strings.Contains(r.Markdown, "估算成本超预算") {
		t.Errorf("p2 findings must not appear in the P0/P1 ledger:\n%s", r.Markdown)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(r.JSON), &payload); err != nil || payload["scope"] != "project" {
		t.Fatalf("json %v err %v", payload, err)
	}
}

func TestProjectReportRedaction(t *testing.T) {
	r := BuildProjectReport(dashboard(), true)
	if !r.Redacted {
		t.Fatal("redacted flag")
	}
	for _, out := range []string{r.Markdown, r.JSON} {
		for _, leak := range []string{"/Users/alice", "alice", ".env"} {
			if strings.Contains(out, leak) {
				t.Errorf("project report leaks %q:\n%s", leak, out)
			}
		}
	}
	if strings.Contains(r.Markdown, "internal/app.go") || !strings.Contains(r.Markdown, "已脱敏") {
		t.Errorf("redacted report exposed a hotspot path:\n%s", r.Markdown)
	}
	// Original dashboard must stay untouched.
	if d := dashboard(); d.Hotspots[0].Path != "/Users/alice/work/proj/internal/app.go" {
		t.Fatal("dashboard mutated")
	}
}
