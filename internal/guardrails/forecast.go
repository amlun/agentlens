package guardrails

import (
	"fmt"
	"strings"

	"github.com/amlun/agentlens/internal/analyze"
	"github.com/amlun/agentlens/internal/model"
)

// Forecast trigger thresholds (spec §3 / workbench design §3).
const (
	spinExploreRun      = 5  // trailing read-only tools with no mutation (>=5)
	spinFailureRun      = 3  // same command failed and never recovered
	spinRepeatCount     = 4  // repeated_operation signal count
	spinHighExploreRun  = 12 // escalation to "high"
	spinHighRepeatCount = 8
	blastRadiusFiles    = 9 // FilesModified > 8
	contextInputTokens  = 500_000
	contextCacheCeiling = 0.25
	forecastEvidenceMax = 10
)

var forecastOrder = map[string]int{"spin_loop": 0, "blast_radius": 1, "unverified_delivery": 2, "context_degradation": 3}

// forecasts returns the triggered early-warning forecasts, "high" before
// "watch", each group in a fixed order. Forecasts are trend warnings, never
// established facts.
func (c *evalCtx) forecasts(rules []Rule) []Forecast {
	var out []Forecast
	for _, f := range []*Forecast{c.spinLoop(), c.blastRadius(rules), c.unverifiedDelivery(), c.contextDegradation()} {
		if f != nil {
			out = append(out, *f)
		}
	}
	// Stable insertion sort: level first, then the fixed order.
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && forecastBefore(out[j], out[j-1]); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func forecastBefore(a, b Forecast) bool {
	if a.Level != b.Level {
		return a.Level == "high"
	}
	return forecastOrder[a.ID] < forecastOrder[b.ID]
}

func appendUnique(ids []string, more []string, limit int) []string {
	have := map[string]bool{}
	for _, id := range ids {
		have[id] = true
	}
	for _, id := range more {
		if id != "" && !have[id] && len(ids) < limit {
			have[id] = true
			ids = append(ids, id)
		}
	}
	return ids
}

// ---- spin_loop ----

func (c *evalCtx) spinLoop() *Forecast {
	var triggers, evidence []string
	high := false

	// Trailing read-only exploration with no mutation in between.
	run := 0
	var tail []string
	for i := len(c.tools) - 1; i >= 0; i-- {
		if analyze.ClassifyTool(c.tools[i].Tool) != analyze.CategoryExplore {
			break
		}
		run++
		tail = append(tail, c.tools[i].ID)
	}
	if run >= spinExploreRun {
		triggers = append(triggers, fmt.Sprintf("尾部连续 %d 次只读探索且没有任何修改（阈值 %d）", run, spinExploreRun))
		evidence = appendUnique(evidence, tail, forecastEvidenceMax)
		high = high || run >= spinHighExploreRun
	}

	// The same command failed repeatedly and never recovered.
	type failGroup struct {
		count int
		ids   []string
	}
	groups := map[string]*failGroup{}
	var worst *failGroup
	worstCmd := ""
	for _, f := range c.digest.Failures {
		if f.Resolved || f.Command == "" {
			continue
		}
		g := groups[f.Command]
		if g == nil {
			g = &failGroup{}
			groups[f.Command] = g
		}
		g.count++
		g.ids = append(g.ids, f.EventID)
		if worst == nil || g.count > worst.count {
			worst, worstCmd = g, f.Command
		}
	}
	if worst != nil && worst.count >= spinFailureRun {
		triggers = append(triggers, fmt.Sprintf("同一命令失败 %d 次仍未恢复（%s）", worst.count, clip(worstCmd, 60)))
		evidence = appendUnique(evidence, worst.ids, forecastEvidenceMax)
		high = true
	}

	// The same operation repeated within a short window.
	var repeat model.Signal
	for _, sig := range c.repeats {
		if sig.Count > repeat.Count {
			repeat = sig
		}
	}
	if repeat.Count >= spinRepeatCount {
		triggers = append(triggers, fmt.Sprintf("相同操作短时间内重复 %d 次（阈值 %d）", repeat.Count, spinRepeatCount))
		evidence = appendUnique(evidence, repeat.Evidence, forecastEvidenceMax)
		high = high || repeat.Count >= spinHighRepeatCount
	}

	if len(triggers) == 0 {
		return nil
	}
	level := "watch"
	if high {
		level = "high"
	}
	return &Forecast{
		ID: "spin_loop", Level: level, Title: "相同操作在重复",
		Prediction:  "同一条命令反复失败，或相同操作在短时间里出现多次。日志里看不到新的进展。",
		Trigger:     strings.Join(triggers, "；"),
		Suggestion:  "看命令输出。需要的话停掉这次运行，把路径和报错写进下一条请求。",
		EvidenceIDs: evidence,
	}
}

// ---- blast_radius ----

var infraNames = map[string]bool{
	"go.mod": true, "go.sum": true, "package.json": true, "package-lock.json": true, "pnpm-lock.yaml": true,
	"yarn.lock": true, "cargo.toml": true, "cargo.lock": true, "dockerfile": true, "makefile": true,
}

func isInfraFile(path string) bool {
	norm := strings.ToLower(strings.ReplaceAll(path, "\\", "/"))
	base := norm[strings.LastIndex(norm, "/")+1:]
	return infraNames[base] || strings.HasPrefix(base, "dockerfile.") ||
		strings.Contains(norm, ".github/workflows/") || strings.Contains(norm, "migration")
}

func (c *evalCtx) blastRadius(rules []Rule) *Forecast {
	threshold := blastRadiusFiles
	for _, r := range rules {
		if r.ID == "blast_radius" && r.Threshold >= 1 {
			threshold = int(r.Threshold)
		}
	}
	var infra, evidence []string
	for _, f := range c.digest.Files {
		if f.Writes+f.Deletes == 0 {
			continue
		}
		if isInfraFile(f.Path) {
			infra = append(infra, f.Path)
			evidence = appendUnique(evidence, []string{f.LastEventID}, forecastEvidenceMax)
		}
	}
	wide := c.digest.FilesModified >= threshold
	if !wide && len(infra) == 0 {
		return nil
	}
	var triggers []string
	level := "watch"
	if wide {
		level = "high"
		triggers = append(triggers, fmt.Sprintf("日志记录了对 %d 个不同文件的写入或删除，不能据此认为已经落盘（阈值 %d）", c.digest.FilesModified, threshold))
		for _, f := range c.digest.Files {
			if f.Writes+f.Deletes > 0 {
				evidence = appendUnique(evidence, []string{f.LastEventID}, forecastEvidenceMax)
			}
		}
	}
	if len(infra) > 0 {
		triggers = append(triggers, "触碰基建关键文件："+listDetails(infra, 4))
	}
	return &Forecast{
		ID: "blast_radius", Level: level, Title: "改动记录很多",
		Prediction:  "日志里的写入或删除记录已经很多，或碰到了构建和部署文件。这些记录不能证明已经落盘。",
		Trigger:     strings.Join(triggers, "；"),
		Suggestion:  "先用 git diff --stat 看清改动范围；必要时让代理拆成更小的提交，并重点评审基建文件。",
		ActionCmd:   "git status -s && git diff --stat",
		EvidenceIDs: evidence,
	}
}

// ---- unverified_delivery ----

func testCommandFor(files []analyze.FileImpact) string {
	for _, f := range files {
		if f.Writes+f.Deletes == 0 {
			continue
		}
		path := strings.ToLower(f.Path)
		switch {
		case strings.HasSuffix(path, ".go"), strings.HasSuffix(path, "go.mod"), strings.HasSuffix(path, "go.sum"):
			return "go test ./..."
		case hasAnySuffix(path, ".ts", ".tsx", ".js", ".jsx", ".mjs", ".vue", ".svelte", "package.json"):
			return "npm test"
		case strings.HasSuffix(path, ".py"):
			return "pytest"
		case strings.HasSuffix(path, ".rs"), strings.HasSuffix(path, "cargo.toml"):
			return "cargo test"
		}
	}
	return "git diff --stat"
}

func hasAnySuffix(s string, suffixes ...string) bool {
	for _, suffix := range suffixes {
		if strings.HasSuffix(s, suffix) {
			return true
		}
	}
	return false
}

func (c *evalCtx) unverifiedDelivery() *Forecast {
	d := c.digest
	if d.FilesModified == 0 {
		return nil
	}
	var triggers []string
	if d.VerifyRuns == 0 {
		triggers = append(triggers, "改动了文件但没有运行任何验证命令")
	}
	if d.MutatedAfterVerify {
		triggers = append(triggers, "最后一次通过验证之后又改动了代码")
	}
	if d.UnresolvedFailures > 0 {
		triggers = append(triggers, fmt.Sprintf("仍有 %d 个失败未恢复", d.UnresolvedFailures))
	}
	if len(triggers) == 0 {
		return nil
	}
	level := "watch"
	if c.ended() || d.UnresolvedFailures > 0 {
		level = "high"
	}
	var evidence []string
	for _, f := range d.Failures {
		if !f.Resolved {
			evidence = appendUnique(evidence, []string{f.EventID}, forecastEvidenceMax)
		}
	}
	for _, f := range d.Files {
		if f.Writes+f.Deletes > 0 {
			evidence = appendUnique(evidence, []string{f.LastEventID}, 5)
		}
	}
	cmd := testCommandFor(d.Files)
	return &Forecast{
		ID: "unverified_delivery", Level: level, Title: "有改动记录，没有通过的测试",
		Prediction:  fmt.Sprintf("日志里有 %d 个文件的写入或删除，之后没有看到退出码为 0 的测试或构建。", d.FilesModified),
		Trigger:     strings.Join(triggers, "；"),
		Suggestion:  fmt.Sprintf("先跑 `%s`，看退出码。", cmd),
		ActionCmd:   cmd,
		EvidenceIDs: evidence,
	}
}

// ---- context_degradation ----

func isCompaction(e model.Event) bool {
	if e.Type != model.Lifecycle {
		return false
	}
	return e.Source.Record == "compacted" || strings.HasSuffix(e.Source.Record, "ContextCompaction") || e.Text == "compacted"
}

func (c *evalCtx) contextDegradation() *Forecast {
	var compactions []string
	for _, e := range c.s.Events {
		if isCompaction(e) {
			compactions = append(compactions, e.ID)
		}
	}
	u := c.s.Usage
	ratio := 0.0
	if u.Input > 0 {
		ratio = float64(max(u.CachedInput, 0)) / float64(u.Input)
	}
	bloated := u.Input >= contextInputTokens && ratio < contextCacheCeiling
	if len(compactions) == 0 && !bloated {
		return nil
	}
	var triggers []string
	if len(compactions) > 0 {
		triggers = append(triggers, fmt.Sprintf("观察到 %d 次上下文压缩事件", len(compactions)))
	}
	if bloated {
		triggers = append(triggers, fmt.Sprintf("累计输入 %d tokens（阈值 %d），缓存命中率仅 %.0f%%（低于 %.0f%%）",
			u.Input, contextInputTokens, ratio*100, contextCacheCeiling*100))
	}
	level := "watch"
	if len(compactions) >= 2 || (len(compactions) > 0 && bloated) {
		level = "high"
	}
	return &Forecast{
		ID: "context_degradation", Level: level, Title: "上下文被压缩过",
		Prediction:  "日志里有压缩记录，或输入已经很长。压缩之后的内容和前面的要求可能对不上。",
		Trigger:     strings.Join(triggers, "；"),
		Suggestion:  "对照压缩之后的改动和当时的要求。",
		EvidenceIDs: appendUnique(nil, compactions, forecastEvidenceMax),
	}
}
