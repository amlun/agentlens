package nativeui

import (
	"fmt"
	"github.com/amlun/agentlens/internal/i18n"
	"strings"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

// renderInspectorOverview has no scroll of its own: the inspector reading area
// owns every disclosure. Counts always come from the full-session DTO, including
// when the timeline window or the digest's evidence lists are truncated.
func (a *App) renderInspectorOverview(c *ui.Context, session *bindings.SessionView) {
	p := designPalette(c)
	if session == nil {
		ui.Text(c, i18n.T("select_a_session_for_the_overview")).FillWidth().Wrap().FontSize(13).TextColor(p.Muted)
		return
	}
	identity := session.Summary.ID
	if identity == "" {
		identity = session.Summary.Path
	}
	panel := ui.Column(c.Key("inspector-overview-" + identity)).Label(i18n.T("session_overview")).FillWidth().MinWidth(0).Gap(10).Background(p.Sidebar)
	panel.Children(func() {
		inspectorCard(c, "task").Children(func() {
			a.inspectorOverviewObjective(c, session)
			if session.Summary.CWD != "" {
				inspectorCardDivider(c)
				a.inspectorSessionDirectory(c, session)
			}
		})
		inspectorCaption(c, i18n.T("key_metrics"), i18n.T("full_session"))
		digest := session.Digest
		inspectorCard(c, "metrics").Children(func() {
			metrics := inspectorSummaryMetrics(session)
			ui.Row(c.Key("overview-key-metrics")).FillWidth().MinWidth(0).Padding(inspectorCardPadding).Gap(14).Children(func() {
				for index, metric := range metrics[:2] {
					ui.Column(c.Key("overview-metric-" + metric.Label)).Grow(1).MinWidth(0).Gap(5).Children(func() {
						ui.Text(c, metric.Label).SingleLine().FontSize(11).TextColor(p.Muted)
						ui.Text(c, inspectorGroupDigits(metric.Value)).Label(metric.Value).FillWidth().SingleLine().Font(workbenchMonoFont).FontSize(20).Bold().TextColor(p.Text).Tooltip(metric.Value)
						if index == 0 {
							ratio, color := float32(0), p.Muted
							if digest.VerifyRuns > 0 {
								ratio = float32(digest.VerifyPassed) / float32(digest.VerifyRuns)
								color = colorWhen(digest.VerifyPassed == digest.VerifyRuns, inspectorStateColor(c, "succeeded"), inspectorStateColor(c, "pending"))
								if digest.VerifyPassed == 0 {
									color = inspectorStateColor(c, "failed")
								}
							}
							inspectorProgress(c, "verify", ratio, color)
						} else {
							inspectorUsageBar(c, session.Usage)
						}
						ui.Text(c, metric.Note).FillWidth().SingleLine().FontSize(11).TextColor(p.Muted)
					})
				}
			})
			inspectorCardDivider(c)
			ui.Row(c.Key("overview-counts")).FillWidth().MinWidth(0).Padding(10, 6).Children(func() {
				for _, count := range []struct {
					label string
					value int
				}{{i18n.T("turn"), len(session.Turns)}, {i18n.T("tool_2"), digest.TotalTools}, {i18n.T("read_files"), digest.FilesRead}, {i18n.T("edit_files"), digest.FilesModified}} {
					ui.Column(c.Key("overview-count-" + count.label)).Label(fmt.Sprintf("%s %d", count.label, count.value)).Grow(1).MinWidth(0).Gap(2).AlignItems(ui.Center).Children(func() {
						ui.Textf(c, "%d", count.value).SingleLine().Font(workbenchMonoFont).FontSize(15).Bold().TextColor(p.Text)
						ui.Text(c, count.label).SingleLine().FontSize(11).TextColor(p.Muted)
					})
				}
			})
		})
		inspectorCaption(c, i18n.T("review_conclusion"), "")
		inspectorCard(c, "checks").Children(func() { a.inspectorOverviewChecks(c, session) })
		inspectorCaption(c, i18n.T("details"), "")
		inspectorCard(c, "details").Children(func() {
			inspectorDisclosureRow(c, "usage", "chart", i18n.T("usage_basis"), inspectorUsageNote(session), p.Muted, func() { inspectorOverviewUsage(c, session) })
			inspectorCardDivider(c)
			inspectorDisclosureRow(c, "phases", "layers", i18n.T("execution_mix"), fmt.Sprintf(i18n.T("d_calls"), digest.TotalTools), p.Muted, func() {
				inspectorOverviewPhases(c, digest.Phases, func(filter string) { a.mu.Lock(); a.timelineFilter, a.timelinePaused = filter, true; a.mu.Unlock() })
			})
			inspectorCardDivider(c)
			inspectorDisclosureRow(c, "files", "files", i18n.T("file_impact"), fmt.Sprintf(i18n.T("d_files"), len(digest.Files)), p.Muted, func() { a.inspectorOverviewFiles(c, session) })
			inspectorCardDivider(c)
			inspectorDisclosureRow(c, "turns", "overview", i18n.T("turn_record"), fmt.Sprintf(i18n.T("d_turns"), len(session.Turns)), p.Muted, func() { a.inspectorOverviewTurns(c, session) })
		})
	})
}

func inspectorUsageNote(session *bindings.SessionView) string {
	if session.Risk.Cost.PricingNote != "" || session.Risk.Cost.TotalUSD != 0 {
		return fmt.Sprintf(i18n.T("about_3f"), session.Risk.Cost.TotalUSD)
	}
	return ""
}

// inspectorGroupDigits adds thousands separators to a plain integer only.
func inspectorGroupDigits(value string) string {
	if len(value) <= 3 || strings.Trim(value, "0123456789") != "" {
		return value
	}
	var out []byte
	for index := range value {
		if index > 0 && (len(value)-index)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, value[index])
	}
	return string(out)
}

// inspectorUsageBar splits recorded tokens into input and output. Cached input
// is part of input, so it is never a third segment.
func inspectorUsageBar(c *ui.Context, usage bindings.Usage) {
	p := designPalette(c)
	total := usage.Input + usage.Output
	if !inspectorUsageKnown(usage) || total <= 0 {
		inspectorProgress(c, "usage", 0, p.Muted)
		return
	}
	input := float32(usage.Input) / float32(total)
	ui.Row(c.Key("progress-usage")).FillWidth().Height(4).Gap(2).Children(func() {
		if input > 0 {
			ui.Box(c).Grow(input).Height(4).Radius(2).Background(p.Blue)
		}
		if input < 1 {
			ui.Box(c).Grow(1 - input).Height(4).Radius(2).Background(p.Accent)
		}
	})
}

func inspectorOverviewRule(c *ui.Context) {
	ui.Box(c).FillWidth().Height(1).Background(designPalette(c).Rim)
}

func (a *App) inspectorOverviewObjective(c *ui.Context, session *bindings.SessionView) {
	p := designPalette(c)
	objective := session.Digest.Objective
	if strings.TrimSpace(objective) == "" {
		objective = session.Summary.Objective
	}
	box := ui.Column(c.Key("overview-objective")).FillWidth().MinWidth(0).Padding(inspectorCardPadding).Gap(8)
	open := ui.Local(box, "full-objective", func() bool { return false })
	box.Children(func() {
		ui.Row(c).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
			_, color := monitorStatusAppearance(c.Theme(), session.Summary.Activity)
			inspectorPill(c, "overview-lifecycle", strings.TrimSuffix(activityLabel(session.Summary.Activity), i18n.T("log_status")), "", color).Label(i18n.T("lifecycle_2") + activityLabel(session.Summary.Activity)).Tooltip(session.Summary.Evidence)
			meta := session.Summary.Agent
			if len(session.Turns) > 0 && session.Turns[len(session.Turns)-1].Model != "" {
				meta = strings.TrimPrefix(meta+" · "+session.Turns[len(session.Turns)-1].Model, " · ")
			}
			ui.Text(c, meta).Grow(1).MinWidth(0).SingleLine().FontSize(11).TextColor(p.Muted)
			if strings.TrimSpace(objective) != "" {
				monitorIconButton(c.Key("overview-copy-objective"), i18n.T("copy_turn_goal"), monitorCopy).Size(24, 24).Padding(5).Radius(6).OnClick(func() { c.WriteClipboard(objective); c.Toast(i18n.T("copied_turn_goal_source_text")) })
			}
		})
		ui.Text(c, i18n.T("turn_goal")).SingleLine().FontSize(11).TextColor(p.Muted)
		if strings.TrimSpace(objective) == "" {
			ui.Text(c, i18n.T("no_initial_user_request_recorded")).FillWidth().Wrap().FontSize(13).TextColor(p.Muted)
		} else {
			preview := strings.Join(strings.Fields(objective), " ")
			shown := clip(preview, 160)
			if *open {
				shown = objective
			}
			ui.Text(c, shown).FillWidth().Wrap().PreserveSpaces().FontWeight(600).FontSize(14).LineHeight(1.5).TextColor(p.Text)
			if len([]rune(preview)) > 160 {
				label := i18n.T("expand_turn_goal")
				if *open {
					label = i18n.T("collapse_turn_goal")
				}
				monitorQuietButton(c.Key("overview-objective-toggle"), label).Padding(2, 0).Radius(4).TextColor(p.Accent).OnClick(func() { *open = !*open })
			}
		}
	})
}

// A passed verification is not task completion, and a past pass does not cover
// subsequent mutations. These states describe observed evidence, not safety.
func inspectorOverviewVerificationState(digest bindings.SessionDigest) string {
	switch {
	case digest.MutatedAfterVerify:
		return i18n.T("unverified_after_changes_more_changes_after")
	case digest.FilesModified > 0 && digest.VerifyRuns == 0:
		return i18n.T("changes_unverified_no_verification_calls_recorded")
	case digest.FilesModified > 0 && digest.VerifyPassed == 0:
		return i18n.T("changes_have_no_passing_verification")
	case digest.FilesModified > 0:
		return i18n.T("no_new_changes_after_a_passing")
	default:
		return i18n.T("no_file_changes_recorded")
	}
}

func (a *App) inspectorOverviewChecks(c *ui.Context, session *bindings.SessionView) {
	p := designPalette(c)
	digest := session.Digest
	ui.Column(c.Key("overview-checks")).FillWidth().MinWidth(0).Children(func() {
		verifyState, verifyGlyph := "succeeded", "check"
		switch {
		case digest.MutatedAfterVerify || (digest.FilesModified > 0 && digest.VerifyPassed == 0):
			verifyState, verifyGlyph = "pending", "warning"
		case digest.FilesModified == 0:
			verifyState, verifyGlyph = "unknown", "info"
		}
		inspectorCheckRow(c, "verify", verifyGlyph, inspectorStateColor(c, verifyState), inspectorOverviewVerificationState(digest), "")
		inspectorCardDivider(c)
		failures := fmt.Sprintf(i18n.T("unresolved_failures_d_recovered_failures_d"), digest.UnresolvedFailures, digest.ResolvedFailures)
		failureState, failureGlyph := "succeeded", "check"
		if digest.UnresolvedFailures > 0 {
			failureState, failureGlyph = "failed", "stop"
		}
		if digest.UnresolvedFailures+digest.ResolvedFailures > 0 || len(digest.Failures) > 0 {
			inspectorDisclosureRow(c, "failures", failureGlyph, failures, "", inspectorStateColor(c, failureState), func() { a.inspectorOverviewFailures(c, session) })
		} else {
			inspectorCheckRow(c, "failures", failureGlyph, inspectorStateColor(c, failureState), failures, "")
		}
		if session.Coverage.Records > 0 || session.Coverage.Unknown > 0 || len(session.Warnings) > 0 || session.Summary.IndexStatus == "partial" || session.Summary.IndexStatus == "failed" {
			inspectorCardDivider(c)
			label, glyph, color := fmt.Sprintf(i18n.T("log_parsing_scanned_d_records"), session.Coverage.Records), "info", p.Muted
			if session.Summary.IndexStatus == "partial" || session.Summary.IndexStatus == "failed" {
				label, glyph, color = i18n.T("partial_parse_stats_cover_only_recognized"), "warning", inspectorStateColor(c, "pending")
			} else if session.Coverage.Unknown > 0 {
				label = fmt.Sprintf(i18n.T("log_parsing_d_unrecognized_items"), session.Coverage.Unknown)
			}
			inspectorDisclosureRow(c, "coverage", glyph, label, "", color, func() { inspectorParsingCoverage(c, session) })
		}
	})
}

func inspectorCheckRow(c *ui.Context, key, glyph string, color ui.Color, text, note string) {
	p := designPalette(c)
	ui.Row(c.Key("check-"+key)).FillWidth().MinWidth(0).MinHeight(38).Padding(8, inspectorCardPadding).Gap(9).AlignItems(ui.Center).Children(func() {
		designGlyph(c, glyph, 14, inspectorToneFor(c, color).Ink)
		ui.Text(c, text).Grow(1).MinWidth(0).Wrap().FontSize(13).TextColor(p.Text)
		if note != "" {
			ui.Text(c, note).Shrink(0).FontSize(11).TextColor(p.Muted)
		}
	})
}

func inspectorOverviewUsage(c *ui.Context, session *bindings.SessionView) {
	p := designPalette(c)
	usage := session.Usage
	if !inspectorUsageKnown(usage) {
		ui.Text(c, i18n.T("usage_not_recorded_tokens_and_estimated")).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
		return
	}
	ui.Textf(c, i18n.T("input_d_output_d"), usage.Input, usage.Output).FillWidth().Wrap().FontSize(13).TextColor(p.Text)
	if total := usage.Input + usage.Output; total > 0 {
		ui.Textf(c, i18n.T("input_0f_output_0f"), 100*float64(usage.Input)/float64(total), 100*float64(usage.Output)/float64(total)).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
	}
	cache := fmt.Sprintf(i18n.T("cache_input_d_already_included_in"), usage.CachedInput)
	ui.Text(c, cache).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
	if usage.Input > 0 {
		ui.Textf(c, i18n.T("cache_input_0f"), 100*float64(usage.CachedInput)/float64(usage.Input)).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
	} else {
		ui.Text(c, i18n.T("cache_input_no_input_denominator")).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
	}
	if usage.CacheWrite != 0 || usage.Reasoning != 0 {
		ui.Textf(c, i18n.T("cache_write_d_reasoning_d_not"), usage.CacheWrite, usage.Reasoning).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
	}
	if usage.Basis != "" {
		ui.Text(c, i18n.T("usage_basis_2")+i18n.Text(usage.Basis)).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
	}
	cost := "—"
	if session.Risk.Cost.PricingNote != "" || session.Risk.Cost.TotalUSD != 0 {
		cost = fmt.Sprintf("$%.4f", session.Risk.Cost.TotalUSD)
	}
	ui.Text(c, i18n.T("estimated_cost_3")+cost).FillWidth().Wrap().FontSize(13).TextColor(p.Text)
	if session.Risk.Cost.PricingNote != "" {
		ui.Text(c, i18n.Text(session.Risk.Cost.PricingNote)).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
	}
}

func inspectorOverviewPhases(c *ui.Context, phases bindings.PhaseCounts, selectPhase ...func(string)) {
	p := designPalette(c)
	if phases.Explore+phases.Mutate+phases.Verify+phases.Git+phases.Other == 0 {
		ui.Text(c, i18n.T("no_call_category_recorded")).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
		return
	}
	for _, phase := range []struct {
		label, semantic, filter string
		count                   int
	}{{i18n.T("explore"), "file-read", "command", phases.Explore}, {i18n.T("changes"), "file-write", "file", phases.Mutate}, {i18n.T("verification"), "verify", "command", phases.Verify}, {"Git", "git", "command", phases.Git}, {i18n.T("other"), "unknown", "all", phases.Other}} {
		var row ui.Element
		if len(selectPhase) > 0 {
			row = monitorQuietButton(c.Key("overview-phase-filter-"+phase.label), "").Label(fmt.Sprintf("%s %d", phase.label, phase.count)).Row().FillWidth().MinWidth(0).Padding(3, 0).Radius(3).Tooltip(i18n.T("filter_loaded_events_by_category")).OnClick(func() { selectPhase[0](phase.filter) })
		} else {
			row = ui.Row(c.Key("overview-phase-" + phase.label)).FillWidth().MinWidth(0)
		}
		row.Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(3, 12).Background(designSemanticColor(c, phase.semantic))
			ui.Text(c, phase.label).Grow(1).FontSize(11).TextColor(p.Muted)
			ui.Textf(c, i18n.T("d_times"), phase.count).Font(workbenchMonoFont).FontSize(13).TextColor(p.Text)
		})
	}
	ui.Text(c, i18n.T("grouped_by_command_and_tool_name")).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
}

func (a *App) inspectorOverviewFiles(c *ui.Context, session *bindings.SessionView) {
	p := designPalette(c)
	if len(session.Digest.Files) == 0 {
		ui.Text(c, i18n.T("file_touch_evidence_not_listed")).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
	}
	for index, file := range session.Digest.Files {
		ui.Column(c.Key(fmt.Sprintf("overview-file-%d", index))).FillWidth().MinWidth(0).Gap(5).Children(func() {
			if file.LastEventID != "" {
				monitorQuietButton(c.Key("overview-file-jump-"+file.LastEventID), "").Label(i18n.T("locate_file_evidence")+file.Path).FillWidth().MinWidth(0).Padding(2, 0).Radius(3).OnClick(func() { a.jumpToEvent(file.LastEventID) }).Children(func() {
					ui.Row(c).FillWidth().MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, file.Path).Grow(1).MinWidth(0).Wrap().Font(workbenchMonoFont).FontSize(11).TextColor(p.Text)
						ui.Icon(c, monitorTarget).Size(12, 12).Shrink(0).TextColor(p.Accent)
					})
				})
			} else {
				ui.Text(c, file.Path).FillWidth().Wrap().Font(workbenchMonoFont).FontSize(11).TextColor(p.Text)
			}
			counts := fmt.Sprintf(i18n.T("read_d_write_d_delete_d"), file.Reads, file.Writes, file.Deletes)
			if file.Unknowns > 0 {
				counts += fmt.Sprintf(i18n.T("direction_unknown_d"), file.Unknowns)
			}
			ui.Text(c, counts).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
			if index < len(session.Digest.Files)-1 {
				inspectorOverviewRule(c)
			}
		})
	}
	ui.Text(c, i18n.T("read_write_operation_counts_in_the")).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
	if session.Digest.FilesTruncated {
		ui.Text(c, i18n.T("file_details_truncated_read_change_counts")).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
	}
}

func (a *App) inspectorOverviewTurns(c *ui.Context, session *bindings.SessionView) {
	p := designPalette(c)
	a.mu.RLock()
	activeTurn := ""
	if a.detail != nil && a.detail.ID == a.selectedID {
		activeTurn = a.detail.TurnID
	}
	a.mu.RUnlock()
	if len(session.Turns) == 0 {
		ui.Text(c, i18n.T("no_turn_recorded")).FontSize(11).TextColor(p.Muted)
	}
	for index, turn := range session.Turns {
		ui.Column(c.Key("overview-turn-"+turn.ID)).FillWidth().MinWidth(0).Gap(5).Padding(4, 0).Children(func() {
			ink := p.Text
			if activeTurn != "" && activeTurn == turn.ID {
				ink = p.Accent
			}
			ui.Textf(c, i18n.T("t_d_s_d_tools"), index+1, activityLabel(turn.Status), turn.Tools).FillWidth().Wrap().FontSize(13).TextColor(ink)
			if turn.Objective != "" {
				ui.Text(c, turn.Objective).FillWidth().Wrap().PreserveSpaces().FontSize(13).TextColor(p.Text)
			}
			if turn.Failed > 0 {
				ui.Textf(c, i18n.T("this_turn_has_d_failure_records"), turn.Failed).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
			}
			if turn.Model != "" {
				ui.Text(c, i18n.T("model_2")+turn.Model).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
			}
			if turn.StartedAt != "" {
				ui.Text(c, i18n.T("started")+monitorListTimestamp(turn.StartedAt)).FillWidth().Wrap().FontSize(11).TextColor(p.Muted).Tooltip(monitorListTimeTooltip(turn.StartedAt, i18n.T("turn_started")))
			}
			if turn.EndedAt != "" {
				ui.Text(c, i18n.T("ended_2")+monitorListTimestamp(turn.EndedAt)).FillWidth().Wrap().FontSize(11).TextColor(p.Muted).Tooltip(monitorListTimeTooltip(turn.EndedAt, i18n.T("turn_ended")))
			}
			if turn.ID != "" {
				monitorQuietButton(c.Key("overview-turn-jump-"+turn.ID), fmt.Sprintf(i18n.T("locate_turn_t_d"), index+1)).Padding(2, 0).Radius(3).TextColor(p.Accent).OnClick(func() { a.jumpToTurn(turn.ID) })
			}
			if index < len(session.Turns)-1 {
				inspectorOverviewRule(c)
			}
		})
	}
}

func (a *App) inspectorOverviewFailures(c *ui.Context, session *bindings.SessionView) {
	p := designPalette(c)
	for index, failure := range session.Digest.Failures {
		ui.Column(c.Key(fmt.Sprintf("overview-failure-%d", index))).FillWidth().MinWidth(0).Gap(6).Children(func() {
			state := i18n.T("unresolved_no_later_pass_observed")
			if failure.Resolved {
				state = i18n.T("recovered_later_pass_evidence")
			}
			ui.Text(c, state).FillWidth().Wrap().FontSize(13).TextColor(p.Text)
			if failure.Command != "" {
				ui.Column(c).FillWidth().MinWidth(0).Padding(6).Background(p.Canvas).Radius(3).Children(func() { a.inspectorCodeEvidence(c, i18n.T("failed_command"), failure.Command) })
			} else if failure.ToolName != "" {
				ui.Text(c, failure.ToolName).FillWidth().Wrap().Font(workbenchMonoFont).FontSize(11).TextColor(p.Muted)
			}
			if failure.Evidence != "" {
				a.inspectorCodeEvidence(c, i18n.T("failure_evidence"), i18n.Text(failure.Evidence))
			}
			if failure.EventID != "" {
				monitorQuietButton(c.Key("overview-failure-jump-"+failure.EventID), fmt.Sprintf(i18n.T("locate_failure_evidence_line_d"), failure.Line)).Padding(2, 0).Radius(3).TextColor(p.Accent).OnClick(func() { a.jumpToEvent(failure.EventID) })
			}
			if failure.Resolved && failure.ResolvedByEventID != "" {
				monitorQuietButton(c.Key("overview-recovery-jump-"+failure.EventID), fmt.Sprintf(i18n.T("locate_recovery_evidence_line_d"), failure.ResolvedLine)).Padding(2, 0).Radius(3).TextColor(p.Accent).OnClick(func() { a.jumpToEvent(failure.ResolvedByEventID) })
			}
			if index < len(session.Digest.Failures)-1 {
				inspectorOverviewRule(c)
			}
		})
	}
	if len(session.Digest.Failures) == 0 {
		ui.Text(c, i18n.T("failure_details_not_listed")).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
	}
	if session.Digest.FailuresTruncated {
		ui.Text(c, i18n.T("failure_details_truncated_unresolved_recovered_counts")).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
	}
}
