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
	"github.com/amlun/agentlens/internal/i18n"
	"github.com/amlun/agentlens/internal/model"
	"github.com/amlun/agentlens/internal/session"
	"github.com/amlun/agentlens/internal/store"
)

type Report struct {
	Language    string `json:"language,omitempty"`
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
		return i18n.T("audit_assessment_incomplete")
	}
	switch level {
	case guardrails.SeverityP0:
		return i18n.T("audit_high_risk_p0")
	case guardrails.SeverityP1:
		return i18n.T("audit_attention_p1")
	case guardrails.SeverityP2:
		return i18n.T("audit_advisory_p2")
	default:
		return i18n.T("audit_normal")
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

// BuildSessionReport renders a PR-ready localized audit summary of one session.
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
	title := i18n.T("audit_agentlens_session_review_summary") + shortID(id)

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

	closure := i18n.T("audit_no_code_changes")
	verificationStatus := "no_changes"
	switch {
	case !complete:
		verificationStatus = "unknown"
		closure = i18n.T("audit_logs_are_not_fully_parsed_verification_loop_cannot_be_confirmed")
	case digest.FilesModified == 0:
	case digest.VerifyPassed > 0 && !digest.MutatedAfterVerify && digest.UnresolvedFailures == 0:
		verificationStatus = "verified"
		closure = i18n.T("audit_verification_loop_complete_passing_verification_follows_changes_with_no_unresolved")
	default:
		verificationStatus = "unverified"
		closure = i18n.T("audit_verification_loop_incomplete_add_verification_before_merging")
	}

	var md strings.Builder
	md.WriteString(i18n.T("audit_agentlens_session_review_summary_detail"))
	md.WriteString(i18n.T("audit_item_content"))
	fmt.Fprintf(&md, i18n.T("audit_session_id_s"), cell(rd.text(orDash(id))))
	fmt.Fprintf(&md, i18n.T("audit_agent_version_s_s"), cell(orDash(agent)), cell(orDash(version)))
	fmt.Fprintf(&md, i18n.T("audit_working_directory_s"), cell(rd.text(orDash(cwd))))
	if !complete {
		md.WriteString(i18n.T("audit_parsing_coverage_partially_parsed_counts_below_represent_observed_records_only"))
	}
	fmt.Fprintf(&md, i18n.T("audit_task_objective_s"), cell(rd.text(orDash(objective))))
	fmt.Fprintf(&md, i18n.T("audit_reference_cost_cache_hit_rate_2f_0f_estimated_at_reference"), eval.Cost.TotalUSD, eval.Cost.CacheHitRatio*100)
	fmt.Fprintf(&md, i18n.T("audit_overall_risk_rating_s_d_findings_risk_index_d_100"), riskLabel(level), eval.FindingCount, eval.RiskScore)

	md.WriteString(i18n.T("audit_changes_and_test_verification_loop"))
	fmt.Fprintf(&md, i18n.T("audit_conclusion_s"), closure)
	fmt.Fprintf(&md, i18n.T("audit_files_modified_d"), digest.FilesModified)
	fmt.Fprintf(&md, i18n.T("audit_verification_runs_passed_d_d"), digest.VerifyRuns, digest.VerifyPassed)
	fmt.Fprintf(&md, i18n.T("audit_unresolved_failures_d_d_recovered"), digest.UnresolvedFailures, digest.ResolvedFailures)
	if !complete {
		md.WriteString(i18n.T("audit_retest_after_changes_unknown_logs_are_not_fully_parsed"))
	} else if digest.MutatedAfterVerify {
		md.WriteString(i18n.T("audit_retest_needed_code_changed_after_the_last_passing_verification"))
	} else {
		md.WriteString(i18n.T("audit_retest_after_changes_no_reminder"))
	}

	md.WriteString(i18n.T("audit_rule_findings"))
	findings := make([]jsonFinding, 0, len(eval.Findings))
	if len(eval.Findings) == 0 {
		if complete {
			md.WriteString(i18n.T("audit_no_rule_findings"))
		} else {
			md.WriteString(i18n.T("audit_no_rule_findings_in_parsed_records_logs_are_not_fully"))
		}
	}
	for _, f := range eval.Findings {
		jf := jsonFinding{
			RuleID: f.RuleID, Severity: f.Severity, Title: rd.text(f.Title), Why: rd.text(f.WhyItMatters),
			ActionCmd: rd.text(f.ActionCmd), EvidenceIDs: f.EvidenceIDs, Lines: evidenceLines(f.EvidenceIDs, f.FirstLine), Count: f.Count,
		}
		findings = append(findings, jf)
		fmt.Fprintf(&md, i18n.T("audit_s_s_d_occurrences"), severityTag(f.Severity), cell(i18n.Text(jf.Title)), f.Count)
		fmt.Fprintf(&md, i18n.T("audit_explanation_s"), cell(i18n.Text(jf.Why)))
		if len(jf.Lines) > 0 {
			chips := make([]string, len(jf.Lines))
			for i, l := range jf.Lines {
				chips[i] = fmt.Sprintf("`#L%d`", l)
			}
			fmt.Fprintf(&md, i18n.T("audit_log_evidence_s"), strings.Join(chips, " "))
		}
		if jf.ActionCmd != "" {
			fmt.Fprintf(&md, i18n.T("audit_suggested_review_command_s"), code(jf.ActionCmd))
		}
	}

	md.WriteString(i18n.T("audit_risk_trend_alerts"))
	forecasts := make([]jsonForecast, 0, len(eval.Forecasts))
	if len(eval.Forecasts) == 0 {
		md.WriteString(i18n.T("audit_no_active_trend_alerts"))
	} else {
		md.WriteString(i18n.T("audit_trend_alerts_predict_subsequent_risks_from_session_signals"))
	}
	for _, f := range eval.Forecasts {
		jf := jsonForecast{
			ID: f.ID, Level: f.Level, Title: rd.text(f.Title), Prediction: rd.text(f.Prediction),
			Trigger: rd.text(f.Trigger), Suggestion: rd.text(f.Suggestion), ActionCmd: rd.text(f.ActionCmd),
		}
		forecasts = append(forecasts, jf)
		level := i18n.T("audit_attention")
		if f.Level == "high" {
			level = i18n.T("audit_high")
		}
		fmt.Fprintf(&md, i18n.T("audit_s_confidence_s"), cell(i18n.Text(jf.Title)), level)
		fmt.Fprintf(&md, i18n.T("audit_trigger_s"), cell(i18n.Text(jf.Trigger)))
		fmt.Fprintf(&md, i18n.T("audit_prediction_s"), cell(i18n.Text(jf.Prediction)))
		fmt.Fprintf(&md, i18n.T("audit_suggested_action_s"), cell(i18n.Text(jf.Suggestion)))
		if jf.ActionCmd != "" {
			fmt.Fprintf(&md, i18n.T("audit_review_command_s"), code(jf.ActionCmd))
		}
	}

	md.WriteString(i18n.T("audit_changed_file_impact_list"))
	if len(changed) == 0 {
		md.WriteString(i18n.T("audit_no_writes_or_deletes_recorded_in_this_session_log"))
	}
	for i, f := range changed {
		if i >= maxListedFiles {
			fmt.Fprintf(&md, i18n.T("audit_and_d_more_files"), len(changed)-maxListedFiles)
			break
		}
		fmt.Fprintf(&md, i18n.T("audit_s_writes_d_deletes_d"), code(f.Path), f.Writes, f.Deletes)
	}
	md.WriteString("\n" + i18n.T("audit_source_local_session_logs_risk_alerts_are_generated_by_local") + "\n")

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
		"disclaimer":   strings.TrimPrefix(i18n.T("audit_source_local_session_logs_risk_alerts_are_generated_by_local"), "> "),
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
	title := i18n.T("audit_agentlens_project_review_report")
	window := i18n.T("audit_all_time")
	if d.DaysFilter > 0 {
		window = fmt.Sprintf(i18n.T("audit_last_d_days"), d.DaysFilter)
	}
	scope := i18n.T("audit_all_projects")
	if d.ProjectFilter != "" {
		scope = d.ProjectFilter
	}

	var md strings.Builder
	md.WriteString(i18n.T("audit_agentlens_project_review_report_detail"))
	fmt.Fprintf(&md, i18n.T("audit_scope_s_s"), cell(scope), window)
	fmt.Fprintf(&md, i18n.T("audit_generated_at_s"), now.Format("2006-01-02 15:04"))

	md.WriteString(i18n.T("audit_core_efficiency_and_risk_metrics_metric_value"))
	fmt.Fprintf(&md, i18n.T("audit_total_sessions_d_across_d_projects"), d.TotalSessions, len(d.Projects))
	if d.PartialSessions+d.FailedSessions > 0 {
		fmt.Fprintf(&md, i18n.T("audit_index_coverage_d_complete_d_partial_d_failed_failed_sessions"), d.ReadySessions, d.PartialSessions, d.FailedSessions)
	}
	if d.MutatingSessions == 0 && d.PartialSessions+d.FailedSessions > 0 {
		md.WriteString(i18n.T("audit_verification_loop_rate_no_complete_sessions_with_changes_to_evaluate"))
	} else {
		fmt.Fprintf(&md, i18n.T("audit_verification_loop_rate_0f_d_d_sessions_with_code_changes"), d.VerificationRate*100, d.VerifiedSessions, d.MutatingSessions)
	}
	fmt.Fprintf(&md, i18n.T("audit_total_unresolved_failures_d"), d.UnresolvedFailures)
	fmt.Fprintf(&md, i18n.T("audit_token_usage_input_s_cached_s_output_s"), humanInt(d.TotalInputTokens), humanInt(d.TotalCachedTokens), humanInt(d.TotalOutputTokens))
	fmt.Fprintf(&md, i18n.T("audit_estimated_reference_cost_2f_cache_hit_rate_0f_about_2f"), d.EstimatedCostUSD, d.CacheHitRatio*100, d.CacheSavedUSD)
	fmt.Fprintf(&md, i18n.T("audit_sessions_with_risk_findings_p0_high_risk_d_p1_attention"), d.P0Sessions, d.P1Sessions)

	md.WriteString(i18n.T("audit_p0_p1_risk_audit_ledger"))
	var ledger []store.AuditFindingRow
	for _, f := range d.Findings {
		if f.Severity == guardrails.SeverityP0 || f.Severity == guardrails.SeverityP1 {
			ledger = append(ledger, f)
		}
	}
	if len(ledger) == 0 {
		if d.PartialSessions+d.FailedSessions > 0 {
			md.WriteString(i18n.T("audit_no_p0_p1_findings_in_parsed_records_some_sessions_are"))
		} else {
			md.WriteString(i18n.T("audit_no_p0_p1_risk_findings_within_this_scope"))
		}
	} else {
		md.WriteString(i18n.T("audit_level_project_session_finding_evidence_line_suggested_review"))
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
			fmt.Fprintf(&md, "| %s | %s | %s | %s | %s | %s |\n", severityTag(f.Severity), cell(f.Project), cell(shortID(f.SessionID)), cell(i18n.Text(f.Title)), evidence, strings.ReplaceAll(action, "|", `\|`))
		}
		if len(ledger) > maxLedgerRows {
			fmt.Fprintf(&md, i18n.T("audit_and_d_more_records_not_listed"), len(ledger)-maxLedgerRows)
		}
	}

	md.WriteString(i18n.T("audit_frequently_changed_and_fragile_files"))
	if len(d.Hotspots) == 0 {
		md.WriteString(i18n.T("audit_no_file_touches_recorded_within_this_scope"))
	} else {
		md.WriteString(i18n.T("audit_file_project_writes_deletes_reads_related_failures_sessions_flags"))
		for i, h := range d.Hotspots {
			if i >= maxReportHotspots {
				break
			}
			var marks []string
			if h.Sensitive {
				marks = append(marks, i18n.T("audit_sensitive"))
			}
			if h.OutsideWorkspace {
				marks = append(marks, i18n.T("audit_outside_workspace"))
			}
			fmt.Fprintf(&md, "| %s | %s | %d | %d | %d | %d | %s |\n", cell(code(h.Path)), cell(h.Project),
				h.TotalWrites+h.TotalDeletes, h.TotalReads, h.AssociatedFailures, h.SessionsTouched, orDash(strings.Join(marks, i18n.T("list_separator"))))
		}
	}
	md.WriteString("\n" + i18n.T("audit_source_local_sqlite_index_costs_use_reference_rates_and_risk") + "\n")

	payload := map[string]any{
		"title": title, "generatedAt": now.Format(time.RFC3339), "scope": "project", "redacted": redact,
		"dashboard":  d,
		"disclaimer": strings.TrimPrefix(i18n.T("audit_source_local_sqlite_index_costs_use_reference_rates_and_risk"), "> "),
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
