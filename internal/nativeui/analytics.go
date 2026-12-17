package nativeui

import (
	"fmt"
	"github.com/amlun/agentlens/internal/i18n"
	"sort"
	"strings"

	"github.com/amlun/agentlens/internal/store"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *App) renderAnalytics(c *ui.Context) {
	t := c.Theme()
	p := designPalette(c)
	a.mu.RLock()
	dash, loading, errText := a.analytics, a.analyticsLoading || a.indexBusy, a.analyticsError
	project, days, page, level := a.analyticsProject, a.analyticsDays, a.analyticsPage, a.analyticsLevel
	selectedHotspot := a.selectedHotspot
	if selectedHotspot != nil {
		copy := *selectedHotspot
		selectedHotspot = &copy
	}
	a.mu.RUnlock()
	modules := []auditPageModule{
		{i18n.T("overview_trends"), i18n.T("verification_cost_activity"), "chart"}, {i18n.T("file_hotspots"), i18n.T("touch_distribution_impact"), "file"}, {i18n.T("rule_hits"), i18n.T("aggregated_clues_evidence"), "rules"},
	}
	heading := modules[0].label
	if page >= 0 && page < len(modules) {
		heading = modules[page].label
	}
	auditPageFrame(c, i18n.T("stats_audit"), heading, fmt.Sprint(page), func() {
		ui.Row(c).MinWidth(0).Wrap().Gap(8).AlignItems(ui.Center).Justify(ui.End).Children(func() {
			projectValue := project
			if projectValue == "" {
				projectValue = i18n.T("all_projects")
			}
			options := append([]string{i18n.T("all_projects")}, analyticsProjectOptions(dash)...)
			if ui.Select(c.Key("analytics-project"), &projectValue, options).Label(i18n.T("stats_projects")).Width(180).MinWidth(0).Height(28).FontSize(12).Changed() {
				if projectValue == i18n.T("all_projects") {
					projectValue = ""
				}
				a.mu.Lock()
				a.analyticsProject, a.selectedHotspot = projectValue, nil
				a.mu.Unlock()
				a.loadAnalytics()
			}
			ui.Row(c).Gap(2).Padding(2).Background(p.Rim.Alpha(.45).Over(p.Canvas)).Radius(9).Children(func() {
				for _, period := range []int{7, 30, 0} {
					label := i18n.T("all_time")
					if period > 0 {
						label = fmt.Sprintf(i18n.T("last_d_days"), period)
					}
					monitorSegment(c.Key(fmt.Sprintf("analytics-period-%d", period)), label, days == period).Label(label).Width(72).OnClick(func() {
						a.mu.Lock()
						a.analyticsDays, a.selectedHotspot = period, nil
						a.mu.Unlock()
						a.loadAnalytics()
					})
				}
			})
			monitorIconButton(c.Key("refresh-analytics"), i18n.T("refresh"), monitorRefresh).Disabled(loading).OnClick(a.loadAnalytics)
			ui.Button(c.Key("project-report"), i18n.T("preview_review_report")).Height(28).FontSize(12).Disabled(dash == nil || dash.TotalSessions == 0 || loading).OnClick(a.openProjectReport)
		})
	}, func() {
		auditPageModules(c, "analytics-page-", modules, page, func(next int) {
			a.mu.Lock()
			a.analyticsPage, a.selectedHotspot = next, nil
			a.mu.Unlock()
		})
		if loading {
			ui.Text(c, i18n.T("updating_stats")).Padding(0, 6).FontSize(11).TextColor(p.Muted)
		}
	}, func() {
		if errText != "" {
			settingsCard(c, i18n.T("stats_failed_to_load"), i18n.T("you_can_reload_the_local_index"), func() {
				ui.Text(c, i18n.Text(errText)).Wrap().TextColor(t.Danger)
				ui.Button(c.Key("retry-analytics"), i18n.T("reload")).OnClick(a.loadAnalytics)
			})
			return
		}
		if dash == nil {
			ui.Row(c).Padding(28, 16).Gap(10).Children(func() {
				if loading {
					ui.Spinner(c)
				}
				ui.Text(c, i18n.T("preparing_local_stats")).TextColor(p.Muted)
			})
			return
		}
		if dash.TotalSessions == 0 {
			settingsCard(c, i18n.T("no_sessions_in_the_current_range"), "", func() {
				ui.Row(c).Wrap().Gap(8).Children(func() {
					ui.Button(c.Key("analytics-all-projects"), i18n.T("view_all_projects_and_times")).OnClick(func() {
						a.mu.Lock()
						a.analyticsProject, a.analyticsDays = "", 0
						a.mu.Unlock()
						a.loadAnalytics()
					})
					auditTextButton(c, "analytics-index-settings", i18n.T("go_to_index_maintenance")).OnClick(func() {
						a.mu.Lock()
						a.settingsPage = settingsIndex
						a.mu.Unlock()
						a.setView(viewSettings)
					})
				})
			})
			return
		}
		switch page {
		case analyticsFiles:
			a.renderHotspots(c, dash, selectedHotspot)
		case analyticsFindings:
			a.renderAnalyticsFindings(c, dash, level)
		default:
			a.renderAnalyticsOverview(c, dash)
		}
	}, func() { a.auditPageFooter(c) })
}

func analyticsProjectOptions(dash *store.AnalyticsDashboard) []string {
	if dash == nil {
		return nil
	}
	set := make(map[string]struct{})
	for _, project := range dash.Projects {
		value := project.CWD
		if value == "" || value == "-" {
			value = project.Project
		}
		if value != "" {
			set[value] = struct{}{}
		}
	}
	options := make([]string, 0, len(set))
	for value := range set {
		options = append(options, value)
	}
	sort.Strings(options)
	return options
}

func (a *App) renderAnalyticsOverview(c *ui.Context, dash *store.AnalyticsDashboard) {
	t := c.Theme()
	p := designPalette(c)
	width := auditContentWidth(c)
	columns := 4
	if width < 860 {
		columns = 2
	}
	if width < 420 {
		columns = 1
	}
	ui.Column(c).FillWidth().Gap(18).Children(func() {
		ui.Grid(c).FillWidth().Columns(columns).Gap(12).Children(func() {
			verified, verifiedNote, ratio := "—", i18n.T("no_sessions_with_changes"), float32(-1)
			if dash.MutatingSessions > 0 {
				ratio = float32(dash.VerifiedSessions) / float32(dash.MutatingSessions)
				verified = fmt.Sprintf("%.0f%%", ratio*100)
				verifiedNote = fmt.Sprintf(i18n.T("d_d_sessions_with_changes"), dash.VerifiedSessions, dash.MutatingSessions)
			}
			var onVerified func()
			if dash.VerifiedSessionPath != "" {
				onVerified = func() {
					a.openSessionAt(dash.VerifiedSessionPath, "")
					a.mu.Lock()
					a.timelineFilter = "command"
					a.view = viewMonitor
					a.mu.Unlock()
				}
			}
			verificationColor := designSemanticColor(c, "verify")
			switch {
			case ratio >= 1:
				verificationColor = t.Success
			case ratio > 0:
				verificationColor = p.Amber
			case ratio == 0:
				verificationColor = t.Danger
			}
			analyticsCardWith(c, i18n.T("verification_loop_rate"), "check", verified, verifiedNote, verificationColor, onVerified, func() {
				if ratio >= 0 {
					inspectorProgress(c, "analytics-verify", ratio, verificationColor)
				}
			})
			analyticsCard(c, i18n.T("estimated_cost"), analyticsUSD(dash.EstimatedCostUSD), i18n.T("estimate_from_reference_rates"), designSemanticColor(c, "usage"), nil)
			var onRisk func()
			if dash.P0Sessions+dash.P1Sessions > 0 {
				onRisk = func() {
					a.mu.Lock()
					a.analyticsPage = analyticsFindings
					a.analyticsLevel = "p1"
					if dash.P0Sessions > 0 {
						a.analyticsLevel = "p0"
					}
					a.mu.Unlock()
				}
			}
			analyticsCard(c, i18n.T("highest_risk_sessions"), fmt.Sprintf("P0 %d · P1 %d", dash.P0Sessions, dash.P1Sessions), i18n.T("by_highest_rule_level_in_the"), colorWhen(dash.P0Sessions > 0, t.Danger, colorWhen(dash.P1Sessions > 0, p.Amber, p.Muted)), onRisk)
			var onFailure func()
			if dash.UnresolvedSessionPath != "" {
				onFailure = func() {
					a.openSessionAt(dash.UnresolvedSessionPath, "")
					a.mu.Lock()
					a.timelineFilter = "issue"
					a.view = viewMonitor
					a.mu.Unlock()
				}
			}
			analyticsCard(c, i18n.T("unresolved_failures"), inspectorGroupDigits(fmt.Sprint(dash.UnresolvedFailures)), i18n.T("no_similar_pass_after_failure"), colorWhen(dash.UnresolvedFailures > 0, p.Amber, p.Muted), onFailure)
		})
		a.renderDailyActivity(c, dash)
		ui.Grid(c.Key("analytics-data-notes")).FillWidth().Columns(map[bool]int{true: 2, false: 1}[width >= 720]).Gap(12).Children(func() {
			analyticsTokenCard(c, dash)
			analyticsBasisCard(c, dash)
		})
	})
}

func analyticsDigits(value int64) string { return inspectorGroupDigits(fmt.Sprint(value)) }

// analyticsTokenCard shows the token mix as one proportional bar with a
// legend; cached input is part of input, never added on top of it.
func analyticsTokenCard(c *ui.Context, dash *store.AnalyticsDashboard) {
	p := designPalette(c)
	input, cached, output := max(dash.TotalInputTokens, 0), max(dash.TotalCachedTokens, 0), max(dash.TotalOutputTokens, 0)
	cached = min(cached, input)
	fresh := input - cached
	total := input + output
	readColor := designSemanticColor(c, "file-read")
	parts := []struct {
		label string
		value int64
		color ui.Color
	}{{i18n.T("new_input"), fresh, readColor}, {i18n.T("cache_input"), cached, readColor.Alpha(.42).Over(p.Card)}, {i18n.T("output"), output, designSemanticColor(c, "usage")}}
	auditCard(c, "tokens").Label(i18n.T("token_usage")).Padding(16).Gap(14).Children(func() {
		ui.Row(c).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, i18n.T("token_usage")).Grow(1).MinWidth(0).SingleLine().FontWeight(600).FontSize(13).TextColor(p.Text)
			if input > 0 {
				inspectorPill(c, "analytics-cache-hit", fmt.Sprintf(i18n.T("cache_hit_0f"), dash.CacheHitRatio*100), "", readColor)
			}
		})
		ui.Column(c).FillWidth().Gap(2).Children(func() {
			ui.Text(c.Key("analytics-token-total"), analyticsDigits(total)).SingleLine().FontWeight(650).FontSize(24).TextColor(p.Text)
			ui.Text(c, i18n.T("input_output")).FontSize(11).TextColor(p.Muted)
		})
		ui.Row(c.Key("analytics-token-bar")).Label(i18n.T("token_breakdown")).FillWidth().Height(8).Radius(4).Clip().Gap(2).Background(p.Rim).Children(func() {
			if total == 0 {
				return
			}
			for _, part := range parts {
				if part.value > 0 {
					ui.Box(c).Grow(float32(float64(part.value) / float64(total))).Height(8).Background(part.color)
				}
			}
		})
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			for _, part := range parts {
				ui.Row(c).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(8, 8).Shrink(0).Radius(2).Background(part.color)
					ui.Text(c, part.label).Grow(1).MinWidth(0).SingleLine().FontSize(12).TextColor(p.Muted)
					ui.Text(c, analyticsDigits(part.value)).Shrink(0).SingleLine().Font(workbenchMonoFont).FontSize(12).TextColor(p.Text)
					share := "—"
					if total > 0 {
						share = fmt.Sprintf("%.0f%%", float64(part.value)/float64(total)*100)
					}
					ui.Text(c, share).Width(40).Shrink(0).SingleLine().TextAlign(ui.End).Font(workbenchMonoFont).FontSize(11).TextColor(p.Muted)
				})
			}
		})
	})
}

// analyticsBasisCard puts the counts behind the figures first and keeps each
// definition to one plain sentence.
func analyticsBasisCard(c *ui.Context, dash *store.AnalyticsDashboard) {
	p := designPalette(c)
	auditCard(c, "basis").Label(i18n.T("counting_basis")).Children(func() {
		ui.Text(c, i18n.T("counting_basis")).Padding(16, 16, 6).SingleLine().FontWeight(600).FontSize(13).TextColor(p.Text)
		for _, fact := range []struct{ label, value string }{
			{i18n.T("stats_sessions"), analyticsDigits(int64(dash.TotalSessions))},
			{i18n.T("sessions_with_changes"), analyticsDigits(int64(dash.MutatingSessions))},
			{i18n.T("verification_loop_sessions"), analyticsDigits(int64(dash.VerifiedSessions))},
			{i18n.T("cache_savings_estimated"), analyticsUSD(dash.CacheSavedUSD)},
		} {
			ui.Row(c).FillWidth().MinWidth(0).Padding(5, 16).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, fact.label).Grow(1).MinWidth(0).SingleLine().FontSize(12).TextColor(p.Muted)
				ui.Text(c, fact.value).Shrink(0).SingleLine().Font(workbenchMonoFont).FontSize(12).TextColor(p.Text)
			})
		}
		ui.Box(c).FillWidth().Height(1).Margin(8, 0, 0).Background(p.Rim)
		ui.Column(c).FillWidth().Padding(12, 16, 16).Gap(10).Children(func() {
			for _, term := range []struct{ name, text string }{
				{i18n.T("verification_loop"), i18n.T("there_were_changes_and_verification_passed")},
				{i18n.T("estimated_cost"), i18n.T("estimated_from_reference_model_rates_2")},
				{i18n.T("time_range"), i18n.T("filter_by_latest_log_update_time")},
			} {
				ui.Row(c).FillWidth().MinWidth(0).Gap(10).AlignItems(ui.Start).Children(func() {
					ui.Text(c, term.name).Width(56).Shrink(0).SingleLine().FontWeight(600).FontSize(11).TextColor(p.Text)
					ui.Text(c, term.text).Grow(1).MinWidth(0).Wrap().FontSize(11).LineHeight(1.45).TextColor(p.Muted)
				})
			}
		})
	})
}

func analyticsCard(c *ui.Context, label, value, note string, color ui.Color, onClick func()) {
	analyticsCardWith(c, label, analyticsCardGlyph(label), value, note, color, onClick, nil)
}

func analyticsCardGlyph(label string) string {
	switch label {
	case i18n.T("verification_loop_rate"):
		return "check"
	case i18n.T("estimated_cost"):
		return "layers"
	case i18n.T("highest_risk_sessions"):
		return "findings"
	case i18n.T("unresolved_failures"):
		return "warning"
	}
	return "chart"
}

func analyticsCardWith(c *ui.Context, label, glyph, value, note string, color ui.Color, onClick func(), extra func()) {
	p := designPalette(c)
	if onClick == nil {
		auditStat(c, label, glyph, label, value, note, color, extra).Label(label)
		return
	}
	card := monitorQuietButton(c.Key("analytics-card-"+label), "").Label(label).Tooltip(note).FillWidth().FillHeight().MinWidth(0).Padding(0).Radius(12).AlignItems(ui.Stretch).OnClick(onClick)
	card.Children(func() {
		stat := auditStat(c, label, glyph, label, value, note, color, extra).FillWidth().FillHeight()
		if card.Hovered() {
			stat.Border(1, p.Accent.Alpha(.4))
		}
	})
}

func compactInt(value int64) string {
	switch {
	case value >= 1000000:
		return fmt.Sprintf("%.1fM", float64(value)/1000000)
	case value >= 10000:
		return fmt.Sprintf("%.1fk", float64(value)/1000)
	default:
		return fmt.Sprint(value)
	}
}

func shortSessionTitleFrom(id, objective string) string {
	if strings.TrimSpace(objective) != "" {
		return clip(objective, 64)
	}
	if len(id) > 10 {
		id = id[len(id)-10:]
	}
	return i18n.T("session_2") + id
}

func analyticsUSD(value float64) string {
	if value > 0 && value < 0.01 {
		return fmt.Sprintf("$%.3f", value)
	}
	return fmt.Sprintf("$%.2f", value)
}

func (a *App) analyticsCopy(c *ui.Context, key, label, text, message string) {
	auditTextButton(c, key, label).OnClick(func() { mygo.Clipboard.WriteText(text); c.Toast(message) })
}
