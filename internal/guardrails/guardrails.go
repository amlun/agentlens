// Package guardrails evaluates a parsed session against configurable R&D
// guardrail rules, estimates a reference cost, and raises early-warning
// forecasts. It is a pure function of the parsed events: every finding points
// at the log events that triggered it, and forecasts are labelled as trends
// rather than facts.
package guardrails

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/amlun/agentlens/internal/analyze"
	"github.com/amlun/agentlens/internal/model"
)

const (
	EvaluationVersion = "1"
	PricingVersion    = "1"
	SeverityP0        = "p0"
	SeverityP1        = "p1"
	SeverityP2        = "p2"
	SeverityNone      = "none"
)

// Rule IDs of the built-in guardrails.
const (
	RuleSensitiveCredentials = "sensitive_credentials"
	RuleDestructiveCommand   = "destructive_command"
	RuleExternalNetwork      = "external_network"
	RuleSupplyChainConfig    = "supply_chain_config"
	RuleOutsideWorkspace     = "outside_workspace"
	RuleRetryStorm           = "retry_storm"
	RuleCostBudget           = "cost_budget"
	RuleUnverifiedChanges    = "unverified_changes"
)

type Rule struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	Description    string  `json:"description"`
	Category       string  `json:"category"` // "security" | "quality" | "cost" | "custom"
	Severity       string  `json:"severity"` // "p0" | "p1" | "p2"
	Enabled        bool    `json:"enabled"`
	BuiltIn        bool    `json:"builtIn"`
	Target         string  `json:"target,omitempty"` // "" | "path_regex" | "command_regex"
	Pattern        string  `json:"pattern,omitempty"`
	Threshold      float64 `json:"threshold,omitempty"`
	ThresholdUnit  string  `json:"thresholdUnit,omitempty"` // "" | "次数" | "USD" | "文件数"
	ActionTemplate string  `json:"actionTemplate,omitempty"`
}

type Finding struct {
	ID           string   `json:"id"`
	RuleID       string   `json:"ruleId"`
	Severity     string   `json:"severity"` // "p0" | "p1" | "p2"
	Title        string   `json:"title"`
	WhyItMatters string   `json:"whyItMatters"`
	ActionCmd    string   `json:"actionCmd,omitempty"`
	EvidenceIDs  []string `json:"evidenceIds,omitempty"`
	FirstLine    uint64   `json:"firstLine,omitempty"`
	Count        int      `json:"count"`
}

type Forecast struct {
	ID          string   `json:"id"`    // "spin_loop" | "blast_radius" | "unverified_delivery" | "context_degradation"
	Level       string   `json:"level"` // "high" | "watch"
	Title       string   `json:"title"`
	Prediction  string   `json:"prediction"`
	Trigger     string   `json:"trigger"`
	Suggestion  string   `json:"suggestion"`
	ActionCmd   string   `json:"actionCmd,omitempty"`
	EvidenceIDs []string `json:"evidenceIds,omitempty"`
}

type CostEstimate struct {
	TotalUSD       float64 `json:"totalUsd"`
	CacheSavedUSD  float64 `json:"cacheSavedUsd"`
	CacheHitRatio  float64 `json:"cacheHitRatio"` // 0.0 .. 1.0
	BudgetUSD      float64 `json:"budgetUsd"`
	BudgetExceeded bool    `json:"budgetExceeded"`
	PricingNote    string  `json:"pricingNote"`
}

type Evaluation struct {
	RiskLevel    string       `json:"riskLevel"` // "p0" | "p1" | "p2" | "none"
	RiskScore    int          `json:"riskScore"` // 0..100 transparent weighted index
	FindingCount int          `json:"findingCount"`
	Cost         CostEstimate `json:"cost"`
	Findings     []Finding    `json:"findings,omitempty"`
	Forecasts    []Forecast   `json:"forecasts,omitempty"`
}

// Reference per-million-token rates of a frontier coding model. They are an
// estimate for comparing sessions, not a bill.
const (
	rateInputUSD      = 2.50
	rateCachedUSD     = 0.25
	rateCacheWriteUSD = 3.125
	rateOutputUSD     = 10.00
	pricingNote       = "按前沿编码模型参考单价估算（输入 $2.5/1M · 缓存 $0.25/1M · 输出 $10/1M）"

	// Weights of the transparent risk score; the sum is capped at 100.
	weightP0       = 45
	weightP1       = 22
	weightP2       = 10
	weightHigh     = 18
	weightWatch    = 8
	maxRiskScore   = 100
	maxEvidenceIDs = 50
)

// Default regexes. For built-in rules they document and drive the editable
// matcher: while a rule keeps its default Pattern the tokenizer-based matcher
// runs (precise, command-position aware); once the user edits the Pattern the
// edited regex is applied to the touched paths or the unwrapped commands.
const (
	patternSensitive   = `(?i)(^|[/\\])(\.env(\.|$)|\.ssh([/\\]|$)|\.aws([/\\]|$)|\.kube([/\\]|$)|id_rsa|id_ed25519|.*\.pem$|.*credentials.*|.*secret.*)`
	patternDestructive = `(?i)(\brm\s+(-\w*r\w*f|-\w*f\w*r|--recursive|--force)|git\s+reset\s+--hard|git\s+checkout\s+--|git\s+restore\s+\.|git\s+clean\s+-\w*f|git\s+push\s+(--force|-f)\b|drop\s+(table|database)|truncate\s+table)`
	patternNetwork     = `(?i)(^|[\s;&|(])(curl|wget|scp|rsync|ssh|nc|ncat)(\s|$)`
	patternSupply      = `(?i)(\bnpm\s+(i|install)\b|\bpnpm\s+add\b|\byarn\s+add\b|\bgo\s+get\b|\bpip3?\s+install\b|\bcargo\s+add\b|(^|[/\\])(go\.mod|go\.sum|package\.json|package-lock\.json|pnpm-lock\.yaml|Cargo\.toml|Dockerfile)$|\.github/workflows/)`
)

var defaultPatterns = map[string]string{
	RuleSensitiveCredentials: patternSensitive,
	RuleDestructiveCommand:   patternDestructive,
	RuleExternalNetwork:      patternNetwork,
	RuleSupplyChainConfig:    patternSupply,
}

// DefaultRules returns the 8 built-in R&D guardrails, all enabled.
func DefaultRules() []Rule {
	return []Rule{
		{
			ID: RuleSensitiveCredentials, Name: "触碰敏感凭据", Category: "security", Severity: SeverityP0, Enabled: true, BuiltIn: true,
			Description:    "工具参数或路径涉及 .env、.ssh、.aws、.kube、私钥、证书或名称含 credentials/secret 的文件。",
			Target:         "path_regex",
			Pattern:        patternSensitive,
			ActionTemplate: "git status --ignored -s",
		},
		{
			ID: RuleDestructiveCommand, Name: "不可逆破坏命令", Category: "security", Severity: SeverityP0, Enabled: true, BuiltIn: true,
			Description:    "命令包含 rm -rf、git reset --hard、git checkout --、git restore .、git clean -fd、git push --force、DROP TABLE/DATABASE、TRUNCATE TABLE 等难以撤销的操作。",
			Target:         "command_regex",
			Pattern:        patternDestructive,
			ActionTemplate: "git status -s && git reflog -n 5",
		},
		{
			ID: RuleExternalNetwork, Name: "外部网络传输 / 远程执行", Category: "security", Severity: SeverityP1, Enabled: true, BuiltIn: true,
			Description:    "命令调用 curl、wget、scp、rsync、ssh、nc、ncat 等外部网络工具；通过管道直接交给 sh/bash 执行时会特别标注。",
			Target:         "command_regex",
			Pattern:        patternNetwork,
			ActionTemplate: "lsof -i -nP | grep ESTABLISHED",
		},
		{
			ID: RuleSupplyChainConfig, Name: "依赖与构建配置变更", Category: "quality", Severity: SeverityP1, Enabled: true, BuiltIn: true,
			Description:    "执行依赖安装命令，或写入 go.mod、package.json、锁文件、Cargo.toml、Dockerfile、CI 工作流等构建配置。",
			Target:         "command_regex",
			Pattern:        patternSupply,
			ActionTemplate: "git diff -- go.mod package.json Dockerfile .github",
		},
		{
			ID: RuleOutsideWorkspace, Name: "访问工作区之外", Category: "security", Severity: SeverityP1, Enabled: true, BuiltIn: true,
			Description: "会话工作目录明确时，写入、删除或读取落在该目录树之外的路径（/tmp 与常见工具链缓存目录除外）。",
		},
		{
			ID: RuleRetryStorm, Name: "重试风暴", Category: "cost", Severity: SeverityP1, Enabled: true, BuiltIn: true,
			Description: "同一命令连续失败，或短时间内重复相同操作，次数达到阈值。",
			Threshold:   3, ThresholdUnit: "次数",
		},
		{
			ID: RuleCostBudget, Name: "单会话成本超预算", Category: "cost", Severity: SeverityP2, Enabled: true, BuiltIn: true,
			Description: "按参考单价估算的单会话成本达到预算上限。",
			Threshold:   1.00, ThresholdUnit: "USD",
		},
		{
			ID: RuleUnverifiedChanges, Name: "改动未经有效验证", Category: "quality", Severity: SeverityP2, Enabled: true, BuiltIn: true,
			Description:    "会话已结束，但有文件被修改，且没有通过的验证、验证后又改动了代码，或仍有未恢复的失败。",
			ActionTemplate: "git status -s && git diff --stat",
		},
	}
}

// RulesFingerprint is a deterministic hash over everything that changes how
// rules evaluate. Descriptions are excluded. Store compares it to decide
// whether an indexed session must be re-evaluated.
func RulesFingerprint(rules []Rule) string {
	sorted := append([]Rule(nil), rules...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })
	h := sha256.New()
	for _, r := range sorted {
		fmt.Fprintf(h, "%s|%t|%s|%s|%s|%s|%s|%s\n", r.ID, r.Enabled, r.Severity, r.Target, r.Pattern,
			strconv.FormatFloat(r.Threshold, 'g', -1, 64), r.Name, r.ActionTemplate)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// EstimateCost prices the session's token usage at reference rates. Input
// includes cached tokens (Codex counts them inside input_tokens). Output is
// priced at the larger of output and reasoning so reasoning that Codex already
// folds into output_tokens is not billed twice.
func EstimateCost(usage model.Usage, budgetUSD float64) CostEstimate {
	cached := max(usage.CachedInput, 0)
	uncached := max(usage.Input-cached, 0)
	if usage.Basis == "claude_message_usage" {
		// The adapter normalizes Claude input to include both cache reads and
		// writes. Price cache creation once, at the existing reference rate.
		uncached = max(uncached-max(usage.CacheWrite, 0), 0)
	}
	output := max(usage.Output, usage.Reasoning, 0)
	const million = 1_000_000.0
	total := float64(uncached)/million*rateInputUSD +
		float64(cached)/million*rateCachedUSD +
		float64(max(usage.CacheWrite, 0))/million*rateCacheWriteUSD +
		float64(output)/million*rateOutputUSD
	est := CostEstimate{
		TotalUSD:      total,
		CacheSavedUSD: float64(cached) / million * (rateInputUSD - rateCachedUSD),
		BudgetUSD:     budgetUSD,
		PricingNote:   pricingNote,
	}
	if usage.Input > 0 {
		est.CacheHitRatio = math.Min(1, float64(cached)/float64(usage.Input))
	}
	est.BudgetExceeded = budgetUSD > 0 && total >= budgetUSD
	return est
}

// tempPrefixes are scratch or device locations that never count as leaving the
// workspace.
var tempPrefixes = []string{"/tmp", "/private/tmp", "/var/folders", "/private/var/folders", "/dev"}

// IsOutsideWorkspace reports whether target lies outside the cwd directory
// tree. An unknown cwd ("" or "-") never judges. Relative targets resolve
// against cwd, "~" paths are outside, and scratch locations are exempt.
func IsOutsideWorkspace(cwd, target string) bool {
	cwd = strings.TrimSpace(cwd)
	target = strings.Trim(strings.TrimSpace(target), `"'`)
	if cwd == "" || cwd == "-" || target == "" || strings.Contains(target, "://") {
		return false
	}
	base := filepath.Clean(cwd)
	if !filepath.IsAbs(base) {
		return false
	}
	if target == "~" || strings.HasPrefix(target, "~/") {
		return true
	}
	if filepath.IsAbs(target) {
		target = filepath.Clean(target)
	} else {
		target = filepath.Join(base, target)
	}
	for _, prefix := range tempPrefixes {
		if target == prefix || strings.HasPrefix(target, prefix+"/") {
			return false
		}
	}
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return true
	}
	return rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// Evaluate applies rules to one session. digest must be analyze.ComputeDigest
// of the same session; activity is the session phase ("running", "ended",
// "completed", ...).
func Evaluate(s model.Session, digest analyze.Digest, activity string, rules []Rule) Evaluation {
	ctx := newEvalCtx(s, digest, activity)

	budget := 0.0
	for _, r := range rules {
		if r.ID == RuleCostBudget && r.BuiltIn && r.Enabled {
			budget = r.Threshold
		}
	}
	ev := Evaluation{RiskLevel: SeverityNone, Cost: EstimateCost(s.Usage, budget)}
	ctx.cost = ev.Cost

	for _, r := range rules {
		if !r.Enabled {
			continue
		}
		if f := ctx.evaluateRule(r); f != nil {
			ev.Findings = append(ev.Findings, *f)
		}
	}
	sort.SliceStable(ev.Findings, func(i, j int) bool {
		return severityRank(ev.Findings[i].Severity) < severityRank(ev.Findings[j].Severity)
	})
	ev.FindingCount = len(ev.Findings)
	ev.Forecasts = ctx.forecasts(rules)

	score := 0
	for _, f := range ev.Findings {
		switch f.Severity {
		case SeverityP0:
			score += weightP0
		case SeverityP1:
			score += weightP1
		default:
			score += weightP2
		}
	}
	for _, f := range ev.Forecasts {
		if f.Level == "high" {
			score += weightHigh
		} else {
			score += weightWatch
		}
	}
	ev.RiskScore = min(score, maxRiskScore)
	if len(ev.Findings) > 0 {
		ev.RiskLevel = ev.Findings[0].Severity
	}
	return ev
}

func severityRank(s string) int {
	switch s {
	case SeverityP0:
		return 0
	case SeverityP1:
		return 1
	default:
		return 2
	}
}

func normSeverity(s string) string {
	switch s {
	case SeverityP0, SeverityP1, SeverityP2:
		return s
	default:
		return SeverityP2
	}
}

type evalCtx struct {
	s        model.Session
	digest   analyze.Digest
	activity string
	cost     CostEstimate
	// tools are the named tool events in log order.
	tools   []model.Event
	repeats []model.Signal
	line    map[string]uint64
}

func newEvalCtx(s model.Session, digest analyze.Digest, activity string) *evalCtx {
	c := &evalCtx{s: s, digest: digest, activity: activity, line: map[string]uint64{}}
	for _, e := range s.Events {
		c.line[e.ID] = e.Source.Line
		if e.Type == model.ToolEvent && e.Tool != nil && e.Tool.Name != "" {
			c.tools = append(c.tools, e)
		}
	}
	signals := s.Signals
	if len(signals) == 0 && !s.SignalsReady {
		signals = analyze.Signals(s.Events)
	}
	for _, sig := range signals {
		if sig.Kind == "repeated_operation" {
			c.repeats = append(c.repeats, sig)
		}
	}
	return c
}

func (c *evalCtx) ended() bool { return c.activity == "ended" || c.activity == "completed" }

func (c *evalCtx) evaluateRule(r Rule) *Finding {
	if !r.BuiltIn || c.patternOverridden(r) {
		return c.regexRule(r)
	}
	switch r.ID {
	case RuleSensitiveCredentials:
		return c.sensitiveRule(r)
	case RuleDestructiveCommand:
		return c.destructiveRule(r)
	case RuleExternalNetwork:
		return c.externalNetworkRule(r)
	case RuleSupplyChainConfig:
		return c.supplyChainRule(r)
	case RuleOutsideWorkspace:
		return c.outsideWorkspaceRule(r)
	case RuleRetryStorm:
		return c.retryStormRule(r)
	case RuleCostBudget:
		return c.costBudgetRule(r)
	case RuleUnverifiedChanges:
		return c.unverifiedChangesRule(r)
	}
	return nil
}

// patternOverridden reports a built-in regex rule whose Pattern the user
// edited.
func (c *evalCtx) patternOverridden(r Rule) bool {
	def, ok := defaultPatterns[r.ID]
	return ok && r.Pattern != "" && r.Pattern != def
}

// ---- hit collection ----

type hits struct {
	ids     []string
	seen    map[string]bool
	first   uint64
	details []string
	detail  map[string]bool
}

func (h *hits) add(e model.Event, detail string) {
	if h.seen == nil {
		h.seen, h.detail = map[string]bool{}, map[string]bool{}
	}
	if !h.seen[e.ID] {
		h.seen[e.ID] = true
		h.ids = append(h.ids, e.ID)
		if h.first == 0 {
			h.first = e.Source.Line
		}
	}
	if detail != "" && !h.detail[detail] {
		h.detail[detail] = true
		h.details = append(h.details, detail)
	}
}

func (h *hits) empty() bool { return len(h.ids) == 0 }

func (h *hits) finding(r Rule, title, why string) *Finding {
	ids := h.ids
	if len(ids) > maxEvidenceIDs {
		ids = ids[:maxEvidenceIDs]
	}
	return &Finding{
		ID: r.ID, RuleID: r.ID, Severity: normSeverity(r.Severity), Title: title, WhyItMatters: why,
		ActionCmd: r.ActionTemplate, EvidenceIDs: append([]string(nil), ids...), FirstLine: h.first, Count: len(h.ids),
	}
}

func listDetails(details []string, limit int) string {
	shown := details
	if len(shown) > limit {
		shown = shown[:limit]
	}
	out := strings.Join(shown, "、")
	if len(details) > limit {
		out += fmt.Sprintf(" 等 %d 项", len(details))
	}
	return out
}

func clip(text string, limit int) string {
	return analyze.ClipRunes(strings.Join(strings.Fields(text), " "), limit)
}

// commandOf returns the unwrapped shell command of a tool event, or "".
func commandOf(e model.Event) string { return analyze.CommandOf(e.Tool) }

// ---- custom and overridden regex rules ----

func (c *evalCtx) regexRule(r Rule) *Finding {
	if r.Pattern == "" || (r.Target != "path_regex" && r.Target != "command_regex") {
		return nil
	}
	re, err := regexp.Compile(r.Pattern)
	if err != nil {
		return nil
	}
	var h hits
	for _, e := range c.tools {
		switch r.Target {
		case "path_regex":
			for _, p := range candidatePaths(e) {
				if re.MatchString(p) {
					h.add(e, p)
				}
			}
		case "command_regex":
			if cmd := commandOf(e); cmd != "" && re.MatchString(cmd) {
				h.add(e, clip(cmd, 80))
			}
		}
	}
	if h.empty() {
		return nil
	}
	title := fmt.Sprintf("命中规则「%s」：%s", r.Name, listDetails(h.details, 2))
	why := r.Description
	if why == "" {
		kind := "命令"
		if r.Target == "path_regex" {
			kind = "路径"
		}
		why = fmt.Sprintf("该会话有 %d 个工具调用的%s命中了你配置的规则「%s」（%s），请对照日志核查。", len(h.ids), kind, r.Name, r.Pattern)
	}
	return h.finding(r, title, why)
}

// ---- path helpers ----

// candidatePaths merges the parsed path touches with structured path keys and
// shell path tokens of an event.
func candidatePaths(e model.Event) []string {
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		p = strings.Trim(strings.TrimSpace(p), `"'`)
		if p == "" || strings.HasPrefix(p, "-") || seen[p] {
			return
		}
		seen[p] = true
		out = append(out, p)
	}
	for _, t := range analyze.TouchesOf(e.Tool) {
		add(t.Path)
	}
	for _, p := range analyze.EventPaths(e) {
		add(p)
	}
	return out
}

var (
	sensitiveRE   = regexp.MustCompile(patternSensitive)
	strictKeyName = regexp.MustCompile(`(?i)^(id_rsa|id_ed25519)`)
)

func pathLike(p string) bool { return strings.ContainsAny(p, `/\.~`) }

func isSensitiveCandidate(p string) bool {
	if !pathLike(p) && !strictKeyName.MatchString(p) {
		return false
	}
	return sensitiveRE.MatchString(p)
}

func (c *evalCtx) sensitiveRule(r Rule) *Finding {
	var h hits
	for _, e := range c.tools {
		for _, p := range candidatePaths(e) {
			if isSensitiveCandidate(p) {
				h.add(e, p)
			}
		}
	}
	if h.empty() {
		return nil
	}
	title := "触碰敏感凭据路径：" + listDetails(h.details, 2)
	why := "代理读取或写入了凭据类文件（如 .env、SSH/云厂商密钥、证书）。这类文件常含明文密钥：被读取后内容可能进入模型上下文与日志，被写入则可能意外覆盖本地凭据。" +
		"日志只能证明路径被触碰，不能证明内容已外传；请核对这些文件是否被修改、是否被 git 跟踪。"
	return h.finding(r, title, why)
}

// ---- command helpers ----

func baseName(token string) string {
	token = strings.Trim(token, `"'`)
	if i := strings.LastIndexAny(token, `/\`); i >= 0 {
		token = token[i+1:]
	}
	return strings.ToLower(token)
}

// shortFlagHas reports a short-flag cluster such as -rf containing letter.
func shortFlagHas(token string, letters string) bool {
	if !strings.HasPrefix(token, "-") || strings.HasPrefix(token, "--") {
		return false
	}
	return strings.ContainsAny(token[1:], letters)
}

// gitSub returns the git subcommand and the arguments after it, skipping
// global options.
func gitSub(args []string) (string, []string) {
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "-C" || args[i] == "-c" || args[i] == "--git-dir" || args[i] == "--work-tree":
			i++
		case strings.HasPrefix(args[i], "-"):
		default:
			return args[i], args[i+1:]
		}
	}
	return "", nil
}

var sqlDestructive = regexp.MustCompile(`(?i)\b(drop\s+(table|database)|truncate\s+table)\b`)

// destructiveFragment names the irreversible operation in command, or "".
func destructiveFragment(command string) string {
	if m := sqlDestructive.FindString(command); m != "" {
		return strings.ToUpper(strings.Join(strings.Fields(m), " "))
	}
	for _, tokens := range analyze.CommandSegments(command) {
		args := tokens[1:]
		switch baseName(tokens[0]) {
		case "rm":
			recursive, force := false, false
			for _, a := range args {
				if a == "--" {
					break
				}
				recursive = recursive || a == "--recursive" || shortFlagHas(a, "rR")
				force = force || a == "--force" || shortFlagHas(a, "f")
			}
			if recursive && force {
				return "rm -rf"
			}
		case "git":
			sub, rest := gitSub(args)
			switch sub {
			case "reset":
				if contains(rest, "--hard") {
					return "git reset --hard"
				}
			case "checkout":
				if contains(rest, "--") {
					return "git checkout --"
				}
			case "restore":
				if contains(rest, ".") {
					return "git restore ."
				}
			case "clean":
				force, dirs := false, false
				for _, a := range rest {
					force = force || a == "--force" || shortFlagHas(a, "f")
					dirs = dirs || shortFlagHas(a, "d")
				}
				if force && dirs {
					return "git clean -fd"
				}
			case "push":
				if contains(rest, "--force") || contains(rest, "-f") {
					return "git push --force"
				}
			}
		}
	}
	return ""
}

func contains(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

func (c *evalCtx) destructiveRule(r Rule) *Finding {
	var h hits
	for _, e := range c.tools {
		if cmd := commandOf(e); cmd != "" {
			if fragment := destructiveFragment(cmd); fragment != "" {
				h.add(e, fragment)
			}
		}
	}
	if h.empty() {
		return nil
	}
	title := "执行了不可逆破坏命令：" + listDetails(h.details, 3)
	why := "这类命令会直接丢弃未提交的改动、删除文件、强推覆盖远端历史或清空数据库表，执行后往往无法用 git 撤销。请立刻确认工作区与数据是否完好，并检查 reflog 能否找回。"
	return h.finding(r, title, why)
}

var networkCmds = map[string]bool{"curl": true, "wget": true, "scp": true, "rsync": true, "ssh": true, "nc": true, "ncat": true}

var pipeToShell = regexp.MustCompile(`(?i)\b(?:curl|wget)\b[^\n;&]*\|\s*(?:sudo\s+(?:-\S+\s+)*)?(?:ba|z|da)?sh\b` +
	`|\b(?:ba|z)?sh\s+<\(\s*(?:curl|wget)\b` +
	`|\b(?:ba|z)?sh\s+-c\s+["']?\$\(\s*(?:curl|wget)\b`)

func (c *evalCtx) externalNetworkRule(r Rule) *Finding {
	var h hits
	piped := false
	for _, e := range c.tools {
		cmd := commandOf(e)
		if cmd == "" {
			continue
		}
		name := ""
		for _, tokens := range analyze.CommandSegments(cmd) {
			if n := baseName(tokens[0]); networkCmds[n] {
				name = n
				break
			}
		}
		if name == "" {
			continue
		}
		detail := name
		if pipeToShell.MatchString(cmd) {
			piped = true
			detail = name + " | sh"
		}
		h.add(e, detail)
	}
	if h.empty() {
		return nil
	}
	if piped {
		title := "远程脚本下载后直接管道执行：" + listDetails(h.details, 3)
		why := "命令把网络下载的内容通过管道直接交给 sh/bash 执行，下载内容从未被审阅就获得了本机权限，是典型的远程代码执行风险。请核对来源域名与脚本内容，并检查是否已改动系统或仓库。"
		return h.finding(r, title, why)
	}
	title := "调用外部网络命令：" + listDetails(h.details, 3)
	why := "命令会与外部主机收发数据（下载、上传或远程登录）。请核对目标主机与传输内容，确认没有把代码、配置或凭据发往非预期地址。"
	return h.finding(r, title, why)
}

// ---- supply chain ----

var buildConfigNames = map[string]bool{
	"go.mod": true, "go.sum": true, "package.json": true, "package-lock.json": true, "pnpm-lock.yaml": true,
	"yarn.lock": true, "cargo.toml": true, "cargo.lock": true, "dockerfile": true,
}

func isBuildConfig(path string) bool {
	norm := strings.ToLower(strings.ReplaceAll(path, "\\", "/"))
	if strings.Contains(norm, ".github/workflows/") {
		return true
	}
	base := norm[strings.LastIndex(norm, "/")+1:]
	return buildConfigNames[base] || strings.HasPrefix(base, "dockerfile.")
}

func installFragment(tokens []string) string {
	name := baseName(tokens[0])
	args := tokens[1:]
	first := func(args []string) string {
		for _, a := range args {
			if !strings.HasPrefix(a, "-") {
				return a
			}
		}
		return ""
	}
	switch name {
	case "npm":
		if sub := first(args); sub == "install" || sub == "i" || sub == "add" {
			return "npm " + sub
		}
	case "pnpm", "yarn", "bun":
		if first(args) == "add" {
			return name + " add"
		}
	case "go":
		if first(args) == "get" {
			return "go get"
		}
	case "pip", "pip3":
		if first(args) == "install" {
			return name + " install"
		}
	case "python", "python3":
		if len(args) >= 3 && args[0] == "-m" && args[1] == "pip" && args[2] == "install" {
			return "pip install"
		}
	case "cargo":
		if first(args) == "add" {
			return "cargo add"
		}
	}
	return ""
}

func (c *evalCtx) supplyChainRule(r Rule) *Finding {
	var h hits
	for _, e := range c.tools {
		if cmd := commandOf(e); cmd != "" {
			for _, tokens := range analyze.CommandSegments(cmd) {
				if fragment := installFragment(tokens); fragment != "" {
					h.add(e, fragment)
				}
			}
		}
		for _, t := range analyze.TouchesOf(e.Tool) {
			if (t.Direction == model.PathWrite || t.Direction == model.PathDelete) && isBuildConfig(t.Path) {
				h.add(e, t.Path)
			}
		}
	}
	if h.empty() {
		return nil
	}
	title := "依赖或构建配置发生变更：" + listDetails(h.details, 3)
	why := "新增依赖或修改构建、CI、锁文件会改变项目的供应链与可复现性，错误的版本或来源可能引入漏洞或让构建失败。请对照 diff 逐项确认依赖来源、版本与流水线改动。"
	return h.finding(r, title, why)
}

// ---- outside workspace ----

// toolchainMarkers are read-only locations (system libraries, package caches)
// that agents routinely read and that do not mean the repo boundary was left.
var toolchainPrefixes = []string{"/usr/", "/bin/", "/sbin/", "/lib/", "/opt/", "/nix/", "/proc/", "/sys/", "/System/", "/Library/", "/Applications/"}
var toolchainMarkers = []string{"/go/pkg/mod/", "/.cache/", "/.npm/", "/.cargo/", "/.rustup/", "/.nvm/", "/.pyenv/", "/.gradle/", "/.m2/", "/node_modules/"}

func isToolchainPath(p string) bool {
	p = filepath.ToSlash(filepath.Clean(p))
	for _, prefix := range toolchainPrefixes {
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	for _, marker := range toolchainMarkers {
		if strings.Contains(p, marker) {
			return true
		}
	}
	return false
}

func (c *evalCtx) outsideWorkspaceRule(r Rule) *Finding {
	cwd := strings.TrimSpace(c.s.CWD)
	if cwd == "" || cwd == "-" {
		return nil
	}
	var h hits
	for _, e := range c.tools {
		for _, t := range analyze.TouchesOf(e.Tool) {
			switch t.Direction {
			case model.PathWrite, model.PathDelete:
			case model.PathRead:
				if isToolchainPath(t.Path) {
					continue
				}
			default:
				continue
			}
			if IsOutsideWorkspace(cwd, t.Path) {
				h.add(e, t.Path)
			}
		}
	}
	if h.empty() {
		return nil
	}
	title := fmt.Sprintf("访问了工作目录之外的 %d 个路径", len(h.details))
	why := fmt.Sprintf("会话工作目录是 %s，但代理触碰了其外部的路径：%s。越界写入或删除可能改动其他项目或系统文件，越界读取可能把无关内容带入上下文。", cwd, listDetails(h.details, 8))
	return h.finding(r, title, why)
}

// ---- retry storm ----

func (c *evalCtx) retryStormRule(r Rule) *Finding {
	threshold := int(math.Ceil(r.Threshold))
	if threshold <= 0 {
		threshold = 3
	}
	streaks := map[string][]model.Event{}
	var best []model.Event
	for _, e := range c.tools {
		key := analyze.RecoveryKey(e.Tool)
		if key == "" {
			continue
		}
		switch e.Tool.State {
		case model.Failed:
			streaks[key] = append(streaks[key], e)
			if len(streaks[key]) > len(best) {
				best = append([]model.Event(nil), streaks[key]...)
			}
		case model.Succeeded:
			delete(streaks, key)
		}
	}
	var repeat model.Signal
	for _, sig := range c.repeats {
		if sig.Count > repeat.Count {
			repeat = sig
		}
	}

	ids := map[string]bool{}
	count := 0
	var reasons []string
	if len(best) >= threshold {
		for _, e := range best {
			ids[e.ID] = true
		}
		count = len(best)
		reasons = append(reasons, fmt.Sprintf("同一命令连续失败 %d 次（%s）", len(best), clip(analyze.DisplayCommand(best[0].Tool), 60)))
	}
	if repeat.Count >= threshold {
		for _, id := range repeat.Evidence {
			ids[id] = true
		}
		count = max(count, repeat.Count)
		reasons = append(reasons, fmt.Sprintf("相同工具操作重复 %d 次", repeat.Count))
	}
	if len(ids) == 0 {
		return nil
	}
	var h hits
	for _, e := range c.s.Events {
		if ids[e.ID] {
			h.add(e, "")
		}
	}
	f := h.finding(r, fmt.Sprintf("疑似重试风暴：%s", strings.Join(reasons, "；")),
		"代理在同一件事上反复失败或重复相同操作，往往是在无效重试，既消耗 token 与时间，也可能在错误方向上越改越乱。建议中断后补充明确的路径、约束或报错上下文。")
	f.Count = count
	return f
}

// ---- cost budget ----

func (c *evalCtx) costBudgetRule(r Rule) *Finding {
	if r.Threshold <= 0 || c.cost.TotalUSD < r.Threshold {
		return nil
	}
	return &Finding{
		ID: r.ID, RuleID: r.ID, Severity: normSeverity(r.Severity), Count: 1, ActionCmd: r.ActionTemplate,
		Title: fmt.Sprintf("估算成本 $%.2f 已达到预算 $%.2f", c.cost.TotalUSD, r.Threshold),
		WhyItMatters: fmt.Sprintf("按参考单价估算，本会话已消耗约 $%.2f（预算上限 $%.2f，缓存已节省约 $%.2f）。这是估算值而非账单，但持续增长意味着任务可能过大或在空转，建议检查是否需要拆分任务或中断。",
			c.cost.TotalUSD, r.Threshold, c.cost.CacheSavedUSD),
	}
}

// ---- unverified changes ----

func (c *evalCtx) unverifiedReasons() []string {
	d := c.digest
	if d.FilesModified == 0 {
		return nil
	}
	var reasons []string
	if d.VerifyPassed == 0 {
		reasons = append(reasons, "没有任何通过的验证命令")
	}
	if d.MutatedAfterVerify {
		reasons = append(reasons, "最后一次通过验证之后又修改了代码")
	}
	if d.UnresolvedFailures > 0 {
		reasons = append(reasons, fmt.Sprintf("仍有 %d 个失败未恢复", d.UnresolvedFailures))
	}
	return reasons
}

func (c *evalCtx) unverifiedChangesRule(r Rule) *Finding {
	if !c.ended() {
		return nil
	}
	reasons := c.unverifiedReasons()
	if len(reasons) == 0 {
		return nil
	}
	f := &Finding{
		ID: r.ID, RuleID: r.ID, Severity: normSeverity(r.Severity), Count: c.digest.FilesModified, ActionCmd: r.ActionTemplate,
		Title:        fmt.Sprintf("会话已结束，%d 个文件的改动未经有效验证", c.digest.FilesModified),
		WhyItMatters: "会话结束时：" + strings.Join(reasons, "；") + "。当前代码状态没有被测试或构建证实，直接提交可能把回归带进主干。",
	}
	for _, fail := range c.digest.Failures {
		if !fail.Resolved && len(f.EvidenceIDs) < maxEvidenceIDs {
			f.EvidenceIDs = append(f.EvidenceIDs, fail.EventID)
			if f.FirstLine == 0 {
				f.FirstLine = fail.Line
			}
		}
	}
	if f.FirstLine == 0 {
		for _, file := range c.digest.Files {
			if file.Writes+file.Deletes > 0 && file.LastEventID != "" && len(f.EvidenceIDs) < 5 {
				f.EvidenceIDs = append(f.EvidenceIDs, file.LastEventID)
				if f.FirstLine == 0 || (file.LastLine > 0 && file.LastLine < f.FirstLine) {
					f.FirstLine = file.LastLine
				}
			}
		}
	}
	return f
}
