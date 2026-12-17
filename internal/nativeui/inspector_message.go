package nativeui

import (
	"fmt"
	"github.com/amlun/agentlens/internal/i18n"
	"strings"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

// renderMessageInspector is the second tab's content, not another scroll view.
// The inspector shell owns reading position; selection immediately reveals all
// loaded message content while the complete DTO is being read asynchronously.
func (a *App) renderMessageInspector(c *ui.Context, session *bindings.SessionView, selectedID string, detail *bindings.Event) {
	p := designPalette(c)
	if session == nil {
		ui.Text(c, i18n.T("select_a_session_then_a_message")).FillWidth().Wrap().FontSize(13).TextColor(p.Muted)
		return
	}
	if selectedID == "" {
		ui.Text(c, i18n.T("select_a_message_to_see_details")).FillWidth().Wrap().FontSize(13).TextColor(p.Muted)
		return
	}
	a.mu.RLock()
	loading, readError := a.eventDetailLoading, a.eventDetailError
	if detail == nil || detail.ID != selectedID {
		detail = nil
		for _, event := range a.events {
			if event.ID == selectedID {
				snapshot := event
				detail = &snapshot
				break
			}
		}
	}
	a.mu.RUnlock()

	ui.Column(c.Key("message-inspector-" + selectedID)).Label(i18n.T("message_detail_content")).FillWidth().MinWidth(0).Gap(10).Background(p.Sidebar).Children(func() {
		if detail != nil {
			presentation := monitorMessagePresentation(*detail)
			ink := designSemanticColor(c, presentation.Semantic)
			inspectorCard(c, "message-heading").Children(func() {
				ui.Row(c.Key("message-heading")).FillWidth().MinWidth(0).Padding(inspectorCardPadding).Gap(10).AlignItems(ui.Start).Children(func() {
					tile := ui.Row(c.Key("message-tile")).Size(32, 32).Shrink(0).Radius(8).AlignItems(ui.Center).Justify(ui.Center)
					if c.Preferences().HighContrast {
						tile = tile.Border(1, p.Rim)
					} else {
						tile = tile.Background(ink.Alpha(.14).Over(p.Card))
					}
					tile.Children(func() { designGlyphElement(c, monitorEventIcon(*detail), 16, ink) })
					ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
						ui.Row(c).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Text(c, eventTitle(*detail)).Grow(1).MinWidth(0).Wrap().FontWeight(600).FontSize(workbenchTextSize(c, 14)).TextColor(p.Text)
							if mark := monitorEventOutcomeMark(*detail); mark.Label != "" {
								monitorOutcomeBadge(c, "message-outcome", mark)
							} else {
								inspectorPill(c, "message-outcome", i18n.T("recorded"), "", p.Muted)
							}
						})
						timestamp := monitorListTimestamp(detail.Time)
						if timestamp == "—" {
							timestamp = i18n.T("time_not_recorded")
						}
						ui.Text(c.Key("message-time"), timestamp).Label(colorWhenString(detail.Time != "", detail.Time, timestamp)).FillWidth().Wrap().Font(workbenchMonoFont).FontSize(workbenchTextSize(c, 11)).TextColor(p.Muted).Tooltip(detail.Time)
						context := fmt.Sprintf(i18n.T("l_d_seq_d"), detail.Line, detail.Sequence)
						for index, turn := range session.Turns {
							if turn.ID == detail.TurnID {
								context += fmt.Sprintf(" · T%d", index+1)
								if turn.Model != "" {
									context += " · " + turn.Model
								}
								break
							}
						}
						if presentation.Label == i18n.T("unknown_event") && detail.Type != "" {
							context += " · " + detail.Type
						}
						ui.Text(c, context).FillWidth().Wrap().FontSize(workbenchTextSize(c, 11)).TextColor(p.Muted)
					})
				})
			})
		}
		if readError != "" {
			tone := inspectorToneFor(c, inspectorStateColor(c, "pending"))
			ui.Row(c.Key("message-read-error")).FillWidth().MinWidth(0).Padding(8, 10).Gap(8).Radius(8).Background(tone.Fill).AlignItems(ui.Center).Children(func() {
				designGlyph(c, "warning", 14, tone.Ink)
				ui.Text(c, i18n.T("failed_to_read_full_evidence")+i18n.Text(readError)).Grow(1).MinWidth(0).Wrap().FontSize(11).TextColor(tone.Ink)
				monitorQuietButton(c.Key("retry-event-details"), i18n.T("retry_reading_details")).Shrink(0).TextColor(p.Accent).OnClick(func() { a.openEvent(selectedID) })
			})
		} else if loading {
			ui.Text(c, i18n.T("reading_full_evidence")).FillWidth().Wrap().Padding(0, 2).FontSize(11).TextColor(p.Muted)
		}
		if detail == nil {
			if !loading && readError == "" {
				ui.Text(c, i18n.T("selected_message_not_found_select_a")).FillWidth().Wrap().FontSize(13).TextColor(p.Muted)
			}
			return
		}

		if detail.Tool != nil {
			tool := detail.Tool
			title, shown := i18n.T("input"), monitorPresentationCode(tool.Input)
			if isCommandEvent(*detail) {
				title, shown = i18n.T("command"), monitorCommand(tool.Input)
			}
			a.messageInspectorEvidence(c, title, shown, tool.Input, true, p.Rim)
			if tool.Input == "" {
				ui.Text(c, i18n.T("no_input_recorded")).FillWidth().Wrap().Padding(0, 2).FontSize(11).TextColor(p.Muted)
			}
			outputRim := p.Rim
			if mark := monitorEventOutcomeMark(*detail); mark.State == "failed" && !c.Preferences().HighContrast {
				outputRim = inspectorStateColor(c, "failed").Alpha(.55).Over(p.Card)
			}
			a.messageInspectorEvidence(c, i18n.T("output"), tool.Output, tool.Output, true, outputRim)
			if tool.Output == "" {
				label := i18n.T("no_output_evidence_seen")
				if state := monitorToolState(tool); state == "pending" || state == "running" {
					label = i18n.T("awaiting_result_no_output_evidence_yet")
				}
				ui.Text(c, label).FillWidth().Wrap().Padding(0, 2).FontSize(11).TextColor(p.Muted)
			}
			if detail.Text != "" {
				a.messageInspectorEvidence(c, i18n.T("body"), displayEventText(detail.Text), detail.Text, false, p.Rim)
			}
			if tool.StateEvidence != "" {
				ui.Row(c).FillWidth().MinWidth(0).Padding(0, 2).Gap(6).AlignItems(ui.Center).Children(func() {
					designGlyph(c, "info", 12, p.Muted)
					ui.Text(c, inspectorStateEvidence(tool.StateEvidence)).Grow(1).MinWidth(0).Wrap().FontSize(11).TextColor(p.Muted)
				})
			}
			if mark := monitorEventOutcomeMark(*detail); mark.Label == i18n.T("command_awaiting_result") {
				ui.Text(c, i18n.T("call_finished_subcommand_results_await_later")).FillWidth().Wrap().Padding(0, 2).FontSize(11).TextColor(p.Muted)
			}
		} else if detail.Text != "" {
			a.messageInspectorEvidence(c, i18n.T("body"), displayEventText(detail.Text), detail.Text, false, p.Rim)
		} else {
			ui.Text(c, i18n.T("this_message_has_no_body_the")).FillWidth().Wrap().Padding(0, 2).FontSize(13).TextColor(p.Muted)
		}
		if detail.Truncated || detail.RawLineTruncated || detail.ResultRawLineTruncated {
			ui.Text(c, i18n.T("content_is_long_and_truncated_in")).FillWidth().Wrap().Padding(0, 2).FontSize(11).TextColor(inspectorToneFor(c, inspectorStateColor(c, "pending")).Ink)
		}
		inspectorCaption(c, i18n.T("source_links"), "")
		inspectorCard(c, "message-source").Children(func() {
			a.monitorEventSource(c, *detail)
			inspectorCardDivider(c)
			a.messageInspectorAssociations(c, session, *detail)
		})
	})
}

// A local code surface, never a capped or nested scroll. Display normalization
// is deliberately separate from clipboard data, including whitespace and JSON.
func (a *App) messageInspectorEvidence(c *ui.Context, title, shown, original string, code bool, rim ui.Color) {
	if shown == "" && original == "" {
		return
	}
	p := designPalette(c)
	ui.Column(c.Key("message-evidence-"+title)).FillWidth().MinWidth(0).Clip().Background(p.Card).Border(1, rim).Radius(inspectorCardRadius).Children(func() {
		ui.Row(c).FillWidth().MinWidth(0).Padding(4, 6, 4, inspectorCardPadding).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, title).Grow(1).MinWidth(0).SingleLine().FontWeight(600).FontSize(workbenchTextSize(c, 11)).TextColor(p.Muted)
			if count := len([]rune(original)); count > 0 {
				ui.Textf(c, i18n.T("d_characters"), count).Shrink(0).SingleLine().FontSize(workbenchTextSize(c, 10)).TextColor(p.Muted)
			}
			monitorIconButton(c.Key("copy-"+title), i18n.T("copy")+title, monitorCopy).Size(24, 24).Padding(5).Radius(6).OnClick(func() {
				c.WriteClipboard(original)
				c.Toast(i18n.T("copied_source_text_to_the_clipboard"))
			})
		})
		ui.Box(c).FillWidth().Height(1).Background(rim)
		body := ui.Column(c.Key("message-surface-"+title)).FillWidth().MinWidth(0).Padding(10, inspectorCardPadding, 12)
		if code {
			body = body.Background(p.Canvas)
		}
		body.Children(func() {
			content := ui.Text(c.Key("message-content-"+title), shown).FillWidth().Wrap().PreserveSpaces().FontSize(workbenchTextSize(c, 15)).LineHeight(1.65).TextColor(p.Text)
			if code {
				content.Font(workbenchMonoFont).FontSize(workbenchTextSize(c, 13)).LineHeight(1.6)
			}
		})
	})
}

// Ancillary navigation remains available, but does not outrank message content.
func (a *App) messageInspectorAssociations(c *ui.Context, session *bindings.SessionView, event bindings.Event) {
	p := designPalette(c)
	box := ui.Column(c.Key("message-associations-" + event.ID)).FillWidth().MinWidth(0).Gap(6)
	open := ui.Local(box, "associations-open", func() bool { return false })
	box.Children(func() {
		monitorQuietButton(c.Key("message-associations-toggle"), "").Label(i18n.T("links_diagnostics")).FillWidth().MinHeight(38).Padding(8, inspectorCardPadding).Radius(0).OnClick(func() { *open = !*open }).Children(func() {
			ui.Row(c).FillWidth().Gap(9).AlignItems(ui.Center).Children(func() {
				designGlyph(c, "target", 14, p.Muted)
				ui.Text(c, i18n.T("links_diagnostics")).Grow(1).FontSize(13).TextColor(p.Text)
				icon := monitorChevronRight
				if *open {
					icon = monitorChevronDown
				}
				ui.Icon(c, icon).Size(12, 12).Shrink(0).TextColor(p.Muted)
			})
		})
		if !*open {
			return
		}
		ui.Column(c.Key("message-associations-content")).FillWidth().MinWidth(0).Padding(2, inspectorCardPadding, inspectorCardPadding).Gap(8).Children(func() {
			a.inspectorMessageRelations(c, session, event)
			if event.Tool != nil {
				if event.Tool.CallID != "" {
					a.inspectorCodeEvidence(c, i18n.T("call_id"), event.Tool.CallID)
				}
				for index, path := range event.Tool.Paths {
					monitorQuietButton(c.Key(fmt.Sprintf("message-path-%d", index)), "").Label(i18n.T("focus_path")+path.Path).FillWidth().Padding(5, 0).Tooltip(path.Path).OnClick(func() {
						a.mu.Lock()
						a.focusedPath, a.timelineFilter = path.Path, "all"
						a.mu.Unlock()
					}).Children(func() {
						label, semantic := monitorPathPresentation(path.Direction)
						ui.Row(c).FillWidth().Gap(6).Children(func() {
							ui.Text(c, label).FontSize(11).TextColor(designSemanticColor(c, semantic))
							ui.Text(c, path.Path).Grow(1).MinWidth(0).Wrap().FontSize(11).TextColor(p.Text)
						})
					})
				}
			}
			for _, failure := range session.Digest.Failures {
				if failure.EventID != event.ID {
					continue
				}
				label := i18n.T("no_later_pass_observed")
				if failure.Resolved {
					label = i18n.T("recovered_later_pass_evidence")
				}
				ui.Text(c, label).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
				if failure.Evidence != "" {
					ui.Text(c, failure.Evidence).FillWidth().Wrap().FontSize(11).TextColor(p.Text)
				}
				if failure.ResolvedByEventID != "" {
					monitorQuietButton(c.Key("event-recovery-"+failure.EventID), fmt.Sprintf(i18n.T("later_passed_line_d"), failure.ResolvedLine)).OnClick(func() { a.jumpToEvent(failure.ResolvedByEventID) })
				}
			}
			for _, signal := range session.Signals {
				for _, id := range signal.Evidence {
					if id != event.ID {
						continue
					}
					ui.Text(c, i18n.T("inference")+i18n.Text(signal.Message)).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
					break
				}
			}
			a.monitorEventRisk(c, session, event.ID)
			if event.TurnID == "" && event.Tool == nil && len(session.Signals) == 0 && len(session.Digest.Failures) == 0 {
				ui.Text(c, i18n.T("no_turn_or_call_linkage_recorded")).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
			} else if event.TurnID != "" {
				known := false
				for _, turn := range session.Turns {
					known = known || turn.ID == event.TurnID
				}
				if !known {
					ui.Text(c, i18n.T("turn_2")+strings.TrimSpace(event.TurnID)).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
				}
			}
		})
	})
}

func colorWhenString(condition bool, yes, no string) string {
	if condition {
		return yes
	}
	return no
}

// displayEventText translates adapter placeholders such as "[图片附件]" for
// display. Other message text is log content and is shown as recorded.
// The original text passed for copying stays unchanged.
func displayEventText(text string) string {
	if strings.HasPrefix(strings.TrimSpace(text), "[") {
		return i18n.Text(text)
	}
	return text
}
