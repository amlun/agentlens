// Package audit renders shareable audit reports: a per-session PR summary and a
// project-level R&D governance report, with offline sharing formats. Reports only
// restate observed log evidence and the local heuristic guardrail verdicts;
// with redaction on they omit source body fields and paths, and anonymize IDs.
package audit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/amlun/agentlens/internal/analyze"
	"github.com/amlun/agentlens/internal/guardrails"
	"github.com/amlun/agentlens/internal/model"
	"github.com/amlun/agentlens/internal/session"
	"github.com/amlun/agentlens/internal/store"
)

type Report struct {
	Title       string `json:"title"`
	GeneratedAt string `json:"generatedAt"`
	Scope       string `json:"scope"` // "session" | "project"
	Redacted    bool   `json:"redacted"`
	Markdown    string `json:"markdown"`
	JSON        string `json:"json"`
	HTML        string `json:"html"`
	Manifest    string `json:"manifest"`
}

const (
	sessionFooter = "> 注：本报告基于本地代理会话日志证据自动生成；路径触碰与退出码为观察事实，风控评定为本地启发式规则提示。"
	projectFooter = "> 注：本报告由本地 SQLite 索引聚合生成，源 JSONL 日志始终是唯一事实源；成本为按参考单价估算值而非账单，风控定级为本地启发式规则提示。"

	maxListedFiles    = 50
	maxEvidenceChips  = 8
	maxLedgerRows     = 30
	maxReportHotspots = 15
)

// ---- redaction ----

var (
	homeRE      = regexp.MustCompile(`(?:/Users|/home)/[^/\s"'` + "`" + `<>|，。；：、）)]+|[A-Za-z]:\\Users\\[^\\\s"'` + "`" + `<>|，。；：、）)]+`)
	absPathRE   = regexp.MustCompile(`(^|[\s"'(=：、，,])(/[^\s"'` + "`" + `<>|，。；：、）)]+)`)
	sensDirRE   = regexp.MustCompile(`(?i)(^|[/\\\s"'(=：、，,])\.(?:ssh|aws|kube)(?:[/\\][^\s"'` + "`" + `<>|，。；：、）)]*)?`)
	sensEnvRE   = regexp.MustCompile(`(?i)(^|[/\\\s"'(=：、，,])\.env(?:\.[A-Za-z0-9_.\-]+)?`)
	sensKeyRE   = regexp.MustCompile(`(?i)\b(?:id_rsa|id_ed25519)[A-Za-z0-9_.\-]*`)
	sensNamedRE = regexp.MustCompile(`(?i)[A-Za-z0-9_.\-]*(?:\.pem|credentials|secret)[A-Za-z0-9_.\-]*`)
)

const (
	maskedFile = "<敏感文件>"
	maskedDir  = "<敏感目录>"
)

// redactor rewrites text for sharing. A disabled redactor is the identity.
type redactor struct {
	on    bool
	roots []string // working directories stripped to repo-relative paths
	home  string
}

func newRedactor(on bool, roots ...string) redactor {
	r := redactor{on: on}
	if !on {
		return r
	}
	if home, err := os.UserHomeDir(); err == nil && len(home) > 1 {
		r.home = strings.TrimRight(home, `/\`)
	}
	seen := map[string]bool{}
	for _, root := range roots {
		root = strings.TrimRight(strings.TrimSpace(root), `/\`)
		if len(root) > 1 && !seen[root] {
			seen[root] = true
			r.roots = append(r.roots, root)
		}
	}
	sort.Slice(r.roots, func(i, j int) bool { return len(r.roots[i]) > len(r.roots[j]) })
	return r
}

func (r redactor) text(s string) string {
	if !r.on || s == "" {
		return s
	}
	for _, root := range r.roots {
		s = strings.ReplaceAll(s, root+"/", "")
	}
	if r.home != "" {
		s = strings.ReplaceAll(s, r.home, "~")
	}
	s = homeRE.ReplaceAllString(s, "~")
	s = absPathRE.ReplaceAllStringFunc(s, func(m string) string {
		sub := absPathRE.FindStringSubmatch(m)
		prefix, path := sub[1], sub[2]
		segments := strings.Split(strings.Trim(path, "/"), "/")
		if len(segments) < 2 {
			return m
		}
		return prefix + "/…/" + segments[len(segments)-1]
	})
	s = sensDirRE.ReplaceAllString(s, "${1}"+maskedDir)
	s = sensEnvRE.ReplaceAllString(s, "${1}"+maskedFile)
	s = sensKeyRE.ReplaceAllString(s, maskedFile)
	s = sensNamedRE.ReplaceAllString(s, maskedFile)
	return s
}

func (r redactor) texts(in []string) []string {
	if in == nil {
		return nil
	}
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = r.text(s)
	}
	return out
}

// ---- formatting helpers ----

func cell(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	return strings.ReplaceAll(s, "|", `\|`)
}

func code(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if strings.Contains(s, "`") {
		return "`` " + s + " ``"
	}
	return "`" + s + "`"
}

func riskLabel(level string) string {
	if level == "unknown" {
		return "未完成评估"
	}
	switch level {
	case guardrails.SeverityP0:
		return "🔴 高危 P0"
	case guardrails.SeverityP1:
		return "🟠 关注 P1"
	case guardrails.SeverityP2:
		return "🟡 提示 P2"
	default:
		return "🟢 正常"
	}
}

func severityTag(sev string) string {
	return "P" + strings.TrimPrefix(strings.ToLower(sev), "p")
}

func marshal(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return "{}"
	}
	return strings.TrimRight(buf.String(), "\n")
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

func shortID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// ---- session report ----

type jsonFinding struct {
	RuleID      string   `json:"ruleId"`
	Severity    string   `json:"severity"`
	Title       string   `json:"title"`
	Why         string   `json:"whyItMatters"`
	ActionCmd   string   `json:"actionCmd,omitempty"`
	EvidenceIDs []string `json:"evidenceIds,omitempty"`
	Lines       []uint64 `json:"evidenceLines,omitempty"`
	Count       int      `json:"count"`
}

type jsonForecast struct {
	ID         string `json:"id"`
	Level      string `json:"level"`
	Title      string `json:"title"`
	Prediction string `json:"prediction"`
	Trigger    string `json:"trigger"`
	Suggestion string `json:"suggestion"`
	ActionCmd  string `json:"actionCmd,omitempty"`
}

type jsonFile struct {
	Path      string `json:"path"`
	Writes    int    `json:"writes"`
	Deletes   int    `json:"deletes"`
	Sensitive bool   `json:"sensitive,omitempty"`
}

// BuildSessionReport renders a PR-ready Chinese audit summary of one session.
func buildSessionReport(s model.Session, summary session.Summary, digest analyze.Digest, eval guardrails.Evaluation, redact bool) Report {
	cwd := s.CWD
	if strings.TrimSpace(cwd) == "" {
		cwd = summary.CWD
	}
	rd := newRedactor(redact, cwd)
	id := s.ID
	if id == "" {
		id = summary.ID
	}
	agent := s.Agent
	if agent == "" {
		agent = summary.Agent
	}
	version := s.Version
	if version == "" {
		version = summary.Version
	}
	objective := summary.Objective
	if objective == "" {
		objective = digest.Objective
	}
	level := eval.RiskLevel
	if level == "" {
		level = guardrails.SeverityNone
	}
	indexStatus := store.SessionIndexStatus(s)
	complete := indexStatus == store.IndexReady
	if !complete && level == guardrails.SeverityNone {
		level = "unknown"
	}
	now := time.Now()
	title := "AgentLens AI 变更与安全审计摘要 · " + shortID(id)

	lines := map[string]uint64{}
	for _, e := range s.Events {
		lines[e.ID] = e.Source.Line
	}
	evidenceLines := func(ids []string, first uint64) []uint64 {
		seen := map[uint64]bool{}
		var out []uint64
		add := func(l uint64) {
			if l > 0 && !seen[l] {
				seen[l] = true
				out = append(out, l)
			}
		}
		add(first)
		for _, eid := range ids {
			add(lines[eid])
		}
		sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
		if len(out) > maxEvidenceChips {
			out = out[:maxEvidenceChips]
		}
		return out
	}

	var changed []jsonFile
	for _, f := range digest.Files {
		if f.Writes+f.Deletes > 0 {
			changed = append(changed, jsonFile{Path: rd.text(f.Path), Writes: f.Writes, Deletes: f.Deletes, Sensitive: f.Sensitive})
		}
	}

	closure := "无代码变更"
	verificationStatus := "no_changes"
	switch {
	case !complete:
		verificationStatus = "unknown"
		closure = "⚠️ 日志未完整解析，无法确认验证闭环"
	case digest.FilesModified == 0:
	case digest.VerifyPassed > 0 && !digest.MutatedAfterVerify && digest.UnresolvedFailures == 0:
		verificationStatus = "verified"
		closure = "✅ 已形成验证闭环：改动之后有通过的验证，且没有未恢复的失败"
	default:
		verificationStatus = "unverified"
		closure = "⚠️ 验证闭环未完成：请在合并前补充验证"
	}

	var md strings.Builder
	md.WriteString("## 🛡️ AgentLens AI 变更与安全审计摘要\n\n")
	md.WriteString("| 项目 | 内容 |\n| --- | --- |\n")
	fmt.Fprintf(&md, "| 会话 ID | %s |\n", cell(rd.text(orDash(id))))
	fmt.Fprintf(&md, "| Agent / 版本 | %s / %s |\n", cell(orDash(agent)), cell(orDash(version)))
	fmt.Fprintf(&md, "| 工作目录 | %s |\n", cell(rd.text(orDash(cwd))))
	if !complete {
		md.WriteString("| 解析覆盖 | 部分解析；以下计数仅代表已观察到的记录 |\n")
	}
	fmt.Fprintf(&md, "| 任务目标 | %s |\n", cell(rd.text(orDash(objective))))
	fmt.Fprintf(&md, "| 参考成本 / Cache 命中率 | $%.2f / %.0f%%（按参考单价估算，非账单） |\n", eval.Cost.TotalUSD, eval.Cost.CacheHitRatio*100)
	fmt.Fprintf(&md, "| 综合风控定级 | %s（%d 项命中，风险指数 %d/100） |\n\n", riskLabel(level), eval.FindingCount, eval.RiskScore)

	md.WriteString("### 变更与测试验证闭环结论\n\n")
	fmt.Fprintf(&md, "- 结论：%s\n", closure)
	fmt.Fprintf(&md, "- 修改文件数：%d\n", digest.FilesModified)
	fmt.Fprintf(&md, "- 测试运行 / 通过次数：%d / %d\n", digest.VerifyRuns, digest.VerifyPassed)
	fmt.Fprintf(&md, "- 未恢复失败数：%d（已恢复 %d）\n", digest.UnresolvedFailures, digest.ResolvedFailures)
	if !complete {
		md.WriteString("- 改后未复测提醒：未知（日志未完整解析）\n")
	} else if digest.MutatedAfterVerify {
		md.WriteString("- ⚠️ 改后未复测提醒：最后一次通过验证之后又修改了代码，通过结果可能不再代表最终状态\n")
	} else {
		md.WriteString("- 改后未复测提醒：无\n")
	}

	md.WriteString("\n### 风控护栏命中明细\n\n")
	findings := make([]jsonFinding, 0, len(eval.Findings))
	if len(eval.Findings) == 0 {
		if complete {
			md.WriteString("✅ 未触发任何风控红线\n")
		} else {
			md.WriteString("当前已解析记录中未见风控命中；日志未完整解析，不能据此判断无风险。\n")
		}
	}
	for _, f := range eval.Findings {
		jf := jsonFinding{
			RuleID: f.RuleID, Severity: f.Severity, Title: rd.text(f.Title), Why: rd.text(f.WhyItMatters),
			ActionCmd: rd.text(f.ActionCmd), EvidenceIDs: f.EvidenceIDs, Lines: evidenceLines(f.EvidenceIDs, f.FirstLine), Count: f.Count,
		}
		findings = append(findings, jf)
		fmt.Fprintf(&md, "- **[%s] %s**（命中 %d 次）\n", severityTag(f.Severity), cell(jf.Title), f.Count)
		fmt.Fprintf(&md, "  - 说明：%s\n", cell(jf.Why))
		if len(jf.Lines) > 0 {
			chips := make([]string, len(jf.Lines))
			for i, l := range jf.Lines {
				chips[i] = fmt.Sprintf("`#L%d`", l)
			}
			fmt.Fprintf(&md, "  - 日志证据：%s\n", strings.Join(chips, " "))
		}
		if jf.ActionCmd != "" {
			fmt.Fprintf(&md, "  - 建议核查命令：%s\n", code(jf.ActionCmd))
		}
	}

	md.WriteString("\n### 风险趋势预警\n\n")
	forecasts := make([]jsonForecast, 0, len(eval.Forecasts))
	if len(eval.Forecasts) == 0 {
		md.WriteString("暂无活跃的趋势预警。\n")
	} else {
		md.WriteString("> 以下为趋势预警（Forecast），是基于会话信号的推断，不是已发生的事实。\n\n")
	}
	for _, f := range eval.Forecasts {
		jf := jsonForecast{
			ID: f.ID, Level: f.Level, Title: rd.text(f.Title), Prediction: rd.text(f.Prediction),
			Trigger: rd.text(f.Trigger), Suggestion: rd.text(f.Suggestion), ActionCmd: rd.text(f.ActionCmd),
		}
		forecasts = append(forecasts, jf)
		level := "关注"
		if f.Level == "high" {
			level = "高"
		}
		fmt.Fprintf(&md, "- **%s**（置信度：%s）\n", cell(jf.Title), level)
		fmt.Fprintf(&md, "  - 触发依据：%s\n", cell(jf.Trigger))
		fmt.Fprintf(&md, "  - 预测后果：%s\n", cell(jf.Prediction))
		fmt.Fprintf(&md, "  - 建议动作：%s\n", cell(jf.Suggestion))
		if jf.ActionCmd != "" {
			fmt.Fprintf(&md, "  - 核查命令：%s\n", code(jf.ActionCmd))
		}
	}

	md.WriteString("\n### 变更文件影响清单\n\n")
	if len(changed) == 0 {
		md.WriteString("本会话日志里没有写入或删除记录。\n")
	}
	for i, f := range changed {
		if i >= maxListedFiles {
			fmt.Fprintf(&md, "- …另有 %d 个文件\n", len(changed)-maxListedFiles)
			break
		}
		fmt.Fprintf(&md, "- %s（Writes %d · Deletes %d）\n", code(f.Path), f.Writes, f.Deletes)
	}
	md.WriteString("\n" + sessionFooter + "\n")

	payload := map[string]any{
		"title": title, "generatedAt": now.Format(time.RFC3339), "scope": "session", "redacted": redact,
		"session": map[string]any{
			"id": rd.text(id), "agent": agent, "version": version, "cwd": rd.text(cwd),
			"path": rd.text(s.Path), "objective": rd.text(objective),
		},
		"coverage": map[string]any{"status": indexStatus, "records": s.Coverage.Records, "unknown": s.Coverage.Unknown},
		"risk": map[string]any{
			"level": level, "score": eval.RiskScore, "findingCount": eval.FindingCount,
			"estimatedCostUsd": eval.Cost.TotalUSD,
			"cacheSavedUsd":    eval.Cost.CacheSavedUSD, "pricingNote": eval.Cost.PricingNote,
		},
		"verification": map[string]any{
			"status": verificationStatus, "evidenceComplete": complete,
			"filesModified": digest.FilesModified, "verifyRuns": digest.VerifyRuns, "verifyPassed": digest.VerifyPassed,
			"unresolvedFailures": digest.UnresolvedFailures, "resolvedFailures": digest.ResolvedFailures,
			"mutatedAfterVerify": digest.MutatedAfterVerify,
		},
		"findings":     findings,
		"forecasts":    forecasts,
		"changedFiles": nonNil(changed),
		"disclaimer":   strings.TrimPrefix(sessionFooter, "> "),
	}
	return Report{
		Title: title, GeneratedAt: now.Format(time.RFC3339), Scope: "session", Redacted: redact,
		Markdown: md.String(), JSON: marshal(payload),
	}
}

func nonNil[T any](in []T) []T {
	if in == nil {
		return []T{}
	}
	return in
}

// ---- project report ----

// BuildProjectReport renders the R&D governance report of a dashboard slice.
// The dashboard is never mutated.
func buildProjectReport(dash store.AnalyticsDashboard, redact bool) Report {
	roots := make([]string, 0, len(dash.Projects)+1)
	for _, p := range dash.Projects {
		roots = append(roots, p.CWD)
	}
	roots = append(roots, dash.ProjectFilter)
	rd := newRedactor(redact, roots...)
	d := redactDashboard(dash, rd)

	now := time.Now()
	title := "AgentLens 研发 AI 治理与安全审计报告"
	window := "全部时间"
	if d.DaysFilter > 0 {
		window = fmt.Sprintf("近 %d 天", d.DaysFilter)
	}
	scope := "全部项目"
	if d.ProjectFilter != "" {
		scope = d.ProjectFilter
	}

	var md strings.Builder
	md.WriteString("## 🛡️ AgentLens 研发 AI 治理与安全审计报告\n\n")
	fmt.Fprintf(&md, "- 统计范围：%s · %s\n", cell(scope), window)
	fmt.Fprintf(&md, "- 生成时间：%s\n\n", now.Format("2006-01-02 15:04"))

	md.WriteString("### 核心效能与风控指标\n\n| 指标 | 数值 |\n| --- | --- |\n")
	fmt.Fprintf(&md, "| 会话总数 | %d（涉及 %d 个项目） |\n", d.TotalSessions, len(d.Projects))
	if d.PartialSessions+d.FailedSessions > 0 {
		fmt.Fprintf(&md, "| 索引覆盖 | %d 完整 · %d 部分 · %d 失败；失败会话不计入指标，验证闭环仅计入完整会话 |\n", d.ReadySessions, d.PartialSessions, d.FailedSessions)
	}
	if d.MutatingSessions == 0 && d.PartialSessions+d.FailedSessions > 0 {
		md.WriteString("| 验证闭环率 | —（无完整变更会话可评估） |\n")
	} else {
		fmt.Fprintf(&md, "| 验证闭环率 | %.0f%%（%d / %d 个有代码变更的会话已通过验证） |\n", d.VerificationRate*100, d.VerifiedSessions, d.MutatingSessions)
	}
	fmt.Fprintf(&md, "| 未恢复失败总数 | %d |\n", d.UnresolvedFailures)
	fmt.Fprintf(&md, "| Token 消耗 | 输入 %s · 缓存 %s · 输出 %s |\n", humanInt(d.TotalInputTokens), humanInt(d.TotalCachedTokens), humanInt(d.TotalOutputTokens))
	fmt.Fprintf(&md, "| 参考估算成本 | $%.2f（Cache 命中率 %.0f%%，节省约 $%.2f；按参考单价估算，非账单） |\n", d.EstimatedCostUSD, d.CacheHitRatio*100, d.CacheSavedUSD)
	fmt.Fprintf(&md, "| 风控命中会话 | P0 高危 %d · P1 关注 %d |\n\n", d.P0Sessions, d.P1Sessions)

	md.WriteString("### P0 / P1 风控审计台账\n\n")
	var ledger []store.AuditFindingRow
	for _, f := range d.Findings {
		if f.Severity == guardrails.SeverityP0 || f.Severity == guardrails.SeverityP1 {
			ledger = append(ledger, f)
		}
	}
	if len(ledger) == 0 {
		if d.PartialSessions+d.FailedSessions > 0 {
			md.WriteString("当前已解析证据未列出 P0 / P1 命中；存在未完整解析的会话，不能据此判断无风险。\n")
		} else {
			md.WriteString("✅ 统计范围内没有 P0 / P1 风控命中。\n")
		}
	} else {
		md.WriteString("| 级别 | 项目 | 会话 | 命中事项 | 证据行 | 建议核查 |\n| --- | --- | --- | --- | --- | --- |\n")
		for i, f := range ledger {
			if i >= maxLedgerRows {
				break
			}
			evidence := "-"
			if f.FirstLine > 0 {
				evidence = fmt.Sprintf("`#L%d`", f.FirstLine)
			}
			action := "-"
			if f.ActionCmd != "" {
				action = code(f.ActionCmd)
			}
			fmt.Fprintf(&md, "| %s | %s | %s | %s | %s | %s |\n", severityTag(f.Severity), cell(f.Project), cell(shortID(f.SessionID)), cell(f.Title), evidence, strings.ReplaceAll(action, "|", `\|`))
		}
		if len(ledger) > maxLedgerRows {
			fmt.Fprintf(&md, "\n…另有 %d 条记录未列出。\n", len(ledger)-maxLedgerRows)
		}
	}

	md.WriteString("\n### 高频变更与脆弱文件榜\n\n")
	if len(d.Hotspots) == 0 {
		md.WriteString("统计范围内没有文件触碰记录。\n")
	} else {
		md.WriteString("| 文件 | 项目 | 写入/删除 | 读取 | 关联失败 | 涉及会话 | 标记 |\n| --- | --- | --- | --- | --- | --- | --- |\n")
		for i, h := range d.Hotspots {
			if i >= maxReportHotspots {
				break
			}
			var marks []string
			if h.Sensitive {
				marks = append(marks, "敏感")
			}
			if h.OutsideWorkspace {
				marks = append(marks, "越界")
			}
			fmt.Fprintf(&md, "| %s | %s | %d | %d | %d | %d | %s |\n", cell(code(h.Path)), cell(h.Project),
				h.TotalWrites+h.TotalDeletes, h.TotalReads, h.AssociatedFailures, h.SessionsTouched, orDash(strings.Join(marks, "、")))
		}
	}
	md.WriteString("\n" + projectFooter + "\n")

	payload := map[string]any{
		"title": title, "generatedAt": now.Format(time.RFC3339), "scope": "project", "redacted": redact,
		"dashboard":  d,
		"disclaimer": strings.TrimPrefix(projectFooter, "> "),
	}
	return Report{
		Title: title, GeneratedAt: now.Format(time.RFC3339), Scope: "project", Redacted: redact,
		Markdown: md.String(), JSON: marshal(payload),
	}
}

func redactDashboard(d store.AnalyticsDashboard, rd redactor) store.AnalyticsDashboard {
	out := d
	out.ProjectFilter = rd.text(d.ProjectFilter)
	out.Projects = nonNil(append([]store.ProjectOption(nil), d.Projects...))
	for i := range out.Projects {
		out.Projects[i].CWD = rd.text(out.Projects[i].CWD)
	}
	out.Daily = nonNil(append([]store.DailyBucket(nil), d.Daily...))
	out.Hotspots = nonNil(append([]store.HotspotFile(nil), d.Hotspots...))
	for i := range out.Hotspots {
		if rd.on {
			// Resource keys encode identity, not display text. Give shared
			// reports opaque local identifiers instead of regex-redacting them.
			out.Hotspots[i].ResourceKey = fmt.Sprintf("resource-%d", i+1)
		}
		out.Hotspots[i].ResolvedPath = rd.text(out.Hotspots[i].ResolvedPath)
		out.Hotspots[i].Path = rd.text(out.Hotspots[i].Path)
		out.Hotspots[i].LatestSessionPath = rd.text(out.Hotspots[i].LatestSessionPath)
	}
	out.Findings = nonNil(append([]store.AuditFindingRow(nil), d.Findings...))
	for i := range out.Findings {
		f := &out.Findings[i]
		f.SessionPath = rd.text(f.SessionPath)
		f.Objective = rd.text(f.Objective)
		f.Title = rd.text(f.Title)
		f.Message = rd.text(f.Message)
		f.ActionCmd = rd.text(f.ActionCmd)
		f.EvidenceIDs = rd.texts(f.EvidenceIDs)
	}
	return out
}

func humanInt(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.2fM", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fK", float64(n)/1_000)
	default:
		return fmt.Sprintf("%d", n)
	}
}
