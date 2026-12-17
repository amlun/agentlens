package nativeui

import (
	"fmt"
	"github.com/amlun/agentlens/internal/i18n"
	"sort"
	"strings"

	"github.com/amlun/agentlens/internal/store"
	"github.com/egoist/mygo/ui"
)

type analyticsFindingGroup struct {
	ruleID, severity, title string
	occurrences, sessions   int
	rows                    []store.AuditFindingRow
}

func analyticsGroupFindings(rows []store.AuditFindingRow, severity, query string) []analyticsFindingGroup {
	groups := map[string]*analyticsFindingGroup{}
	needle := strings.ToLower(strings.TrimSpace(query))
	for _, row := range rows {
		level := strings.ToLower(row.Severity)
		if severity != "all" && severity != "" && level != severity {
			continue
		}
		if needle != "" && !strings.Contains(strings.ToLower(strings.Join([]string{row.RuleID, row.Title, row.Message, row.Project, row.Objective}, " ")), needle) {
			continue
		}
		key := row.RuleID + ":" + level
		group := groups[key]
		if group == nil {
			group = &analyticsFindingGroup{ruleID: row.RuleID, severity: level, title: row.Title}
			groups[key] = group
		}
		group.occurrences += row.Count
		group.rows = append(group.rows, row)
	}
	result := make([]analyticsFindingGroup, 0, len(groups))
	for _, group := range groups {
		sessions := map[string]bool{}
		for _, row := range group.rows {
			sessions[row.SessionPath] = true
		}
		group.sessions = len(sessions)
		result = append(result, *group)
	}
	rank := func(level string) int {
		switch level {
		case "p0":
			return 0
		case "p1":
			return 1
		default:
			return 2
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if rank(result[i].severity) != rank(result[j].severity) {
			return rank(result[i].severity) < rank(result[j].severity)
		}
		if result[i].occurrences != result[j].occurrences {
			return result[i].occurrences > result[j].occurrences
		}
		return result[i].ruleID < result[j].ruleID
	})
	return result
}

func (a *App) renderAnalyticsFindings(c *ui.Context, dash *store.AnalyticsDashboard, severity string) {
	t := c.Theme()
	root := designPanel(c, ui.Column(c.Key("analytics-findings-section")).FillWidth().Gap(16).Padding(18))
	query := ui.Local(root, "finding-query", func() string { return "" })
	root.Children(func() {
		ui.Text(c, i18n.T("rule_hits")).Bold().FontSize(14)
		ui.Row(c).Wrap().Gap(8).Children(func() {
			for _, item := range []struct{ id, label string }{{"all", i18n.T("all")}, {"p0", i18n.T("p0_critical_2")}, {"p1", i18n.T("p1_watch_2")}, {"p2", i18n.T("p2_notice_2")}} {
				button := auditTextButton(c, "finding-level-"+item.id, item.label).OnClick(func() { a.mu.Lock(); a.analyticsLevel = item.id; a.mu.Unlock() })
				if severity == item.id || severity == "" && item.id == "all" {
					button.Background(t.Selection).TextColor(t.Accent)
				}
			}
		})
		ui.SearchField(c.Key("analytics-finding-query"), query).Label(i18n.T("find_rule_hits")).Placeholder(i18n.T("find_rules_projects_or_review_clues")).FillWidth()
		groups := analyticsGroupFindings(dash.Findings, severity, *query)
		if len(groups) == 0 {
			ui.Column(c).Gap(6).Padding(28, 8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, i18n.T("no_matching_hits")).FontSize(12).TextColor(t.TextMuted).Tooltip(i18n.T("switch_levels_or_check_the_index"))
			})
			return
		}
		for _, group := range groups {
			color := t.TextMuted
			if group.severity == "p0" {
				color = t.Danger
			} else if group.severity == "p1" {
				color = t.Warning
			}
			ui.Column(c.Key("finding-group-" + group.ruleID + "-" + group.severity)).Gap(12).Children(func() {
				ui.Row(c).Wrap().Gap(8).Children(func() {
					ui.Text(c, strings.ToUpper(group.severity)).Bold().FontSize(12).TextColor(color)
					ui.Text(c, i18n.Text(group.title)).Bold().FontSize(14)
					ui.Spacer(c)
					ui.Textf(c, i18n.T("d_hits_d_sessions"), group.occurrences, group.sessions).FontSize(12).TextColor(t.TextMuted)
				})
				for findingIndex, finding := range group.rows {
					// A session can contain the same rule more than once at the
					// same line. Include the rendered row index so every element
					// and its controls have an independent MyGo state key.
					findingKey := fmt.Sprintf("%s-%s-%d-%d", finding.RuleID, finding.SessionID, finding.FirstLine, findingIndex)
					ui.Column(c.Key("finding-row-"+findingKey)).FillWidth().Gap(10).Padding(14).Background(t.Background).Border(1, t.Border).Radius(12).Children(func() {
						ui.Text(c, finding.Project+" · "+shortSessionTitleFrom(finding.SessionID, finding.Objective)).SingleLine().FontSize(13).Bold()
						ui.Text(c, i18n.Text(finding.Message)).Wrap().FontSize(13)
						if finding.ActionCmd != "" {
							ui.Column(c).Gap(6).Children(func() {
								ui.Text(c, i18n.T("review_suggestion_copy_only")).FontSize(12).TextColor(t.TextMuted)
								ui.Row(c).Gap(8).Children(func() {
									ui.Text(c, finding.ActionCmd).Grow(1).SingleLine().FontSize(12)
									a.analyticsCopy(c, "copy-finding-"+findingKey, i18n.T("copy"), finding.ActionCmd, i18n.T("suggestion_copied"))
								})
							})
						}
						ui.Row(c).Wrap().Gap(8).Children(func() {
							if finding.Count > 1 {
								ui.Textf(c, i18n.T("hits_d"), finding.Count).FontSize(12).TextColor(t.TextMuted)
							}
							ui.Spacer(c)
							if len(finding.EvidenceIDs) > 0 {
								auditTextButton(c, "locate-finding-"+findingKey, fmt.Sprintf(i18n.T("view_session_evidence_line_d"), finding.FirstLine)).TextColor(t.Accent).OnClick(func() { a.openSessionAt(finding.SessionPath, finding.EvidenceIDs[0]); a.setView(viewMonitor) })
							} else {
								auditTextButton(c, "open-finding-session-"+findingKey, i18n.T("open_session_3")).TextColor(t.Accent).OnClick(func() { a.openSessionAt(finding.SessionPath, ""); a.setView(viewMonitor) })
							}
						})
					})
				}
			})
		}
	})
}
