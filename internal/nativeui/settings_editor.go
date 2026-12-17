package nativeui

import (
	"github.com/amlun/agentlens/internal/i18n"
	"strconv"
	"strings"

	"github.com/amlun/agentlens/internal/guardrails"
	"github.com/egoist/mygo/ui"
)

func (a *App) ruleEditorModal(c *ui.Context, editor *ruleEditorState) {
	t := c.Theme()
	open := editor.Open
	busy := a.editorBusy()
	modal := auditDialog(c, "rule-editor-modal", &open, 600, 670, func() {
		ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
			title := i18n.T("adjust_rules") + i18n.Text(editor.Draft.Name)
			if editor.Creating {
				title = i18n.T("add_custom_rule")
			}
			ui.Text(c, title).Grow(1).MinWidth(0).SingleLine().Bold().FontSize(20).Tooltip(i18n.T("used_for_log_alerts_after_save"))
			auditTextButton(c, "rule-editor-close", i18n.T("close")).Disabled(busy).OnClick(a.closeRuleEditor)
		})
		ui.Divider(c)
		ui.Scroll(c.Key("rule-editor-fields")).Grow(1).FillWidth().MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Gap(16).Padding(0, 4, 8, 0).Disabled(busy).Children(func() {
				if !editor.Draft.BuiltIn {
					name := editor.Draft.Name
					settingsEditorField(c, i18n.T("rule_name"), func() {
						if ui.TextInput(c.Key("rule-editor-name"), &name).Label(i18n.T("edit_rule_name")).Placeholder(i18n.T("example_production_config_access")).FillWidth().Changed() {
							a.updateRuleDraft(func(rule *guardrails.Rule) { rule.Name = name })
						}
					})
					description := editor.Draft.Description
					settingsEditorField(c, i18n.T("description"), func() {
						if ui.TextArea(c.Key("rule-editor-description"), &description).Label(i18n.T("rule_description")).Placeholder(i18n.T("describe_the_behavior_this_rule_should")).FillWidth().Height(66).Changed() {
							a.updateRuleDraft(func(rule *guardrails.Rule) { rule.Description = description })
						}
					})
				}
				columns := 2
				width, _ := c.Size()
				if width < 520 {
					columns = 1
				}
				ui.Grid(c).FillWidth().Columns(columns).Gap(14).Children(func() {
					if !editor.Draft.BuiltIn {
						target := i18n.T("file_path")
						if editor.Draft.Target == "command_regex" {
							target = i18n.T("command_text")
						}
						settingsEditorField(c, i18n.T("match_target"), func() {
							if ui.Select(c.Key("rule-editor-target"), &target, []string{i18n.T("file_path"), i18n.T("command_text")}).Label(i18n.T("match_target")).FillWidth().MinWidth(0).Changed() {
								value := "path_regex"
								if target == i18n.T("command_text") {
									value = "command_regex"
								}
								a.updateRuleDraft(func(rule *guardrails.Rule) { rule.Target = value })
							}
						})
					}
					severity := strings.ToUpper(editor.Draft.Severity)
					if severity == "" {
						severity = "P1"
					}
					settingsEditorField(c, i18n.T("alert_level"), func() {
						if ui.Select(c.Key("rule-editor-severity"), &severity, []string{"P0", "P1", "P2"}).Label(i18n.T("alert_level")).FillWidth().MinWidth(0).Changed() {
							a.updateRuleDraft(func(rule *guardrails.Rule) { rule.Severity = strings.ToLower(severity) })
						}
					})
				})
				enabled := editor.Draft.Enabled
				if ui.Checkbox(c.Key("rule-editor-enabled"), &enabled, i18n.T("enable_this_rule")).Changed() {
					a.updateRuleDraft(func(rule *guardrails.Rule) { rule.Enabled = enabled })
				}
				if editor.Draft.ThresholdUnit != "" {
					threshold := editor.ThresholdInput
					settingsEditorField(c, i18n.T("trigger_threshold_2")+i18n.Text(editor.Draft.ThresholdUnit), func() {
						if ui.TextInput(c.Key("rule-editor-threshold"), &threshold).Label(i18n.T("trigger_threshold")).Placeholder("0").FillWidth().Changed() {
							parsed, err := strconv.ParseFloat(strings.TrimSpace(threshold), 64)
							a.mu.Lock()
							if a.ruleEditor != nil {
								a.ruleEditor.ThresholdInput = threshold
								if err == nil {
									a.ruleEditor.Draft.Threshold = parsed
								}
								a.ruleError = ""
							}
							a.mu.Unlock()
						}
					})
					if editor.Draft.ThresholdUnit == "USD" {
						ui.Text(c, i18n.T("estimated_from_reference_rates_0_disables")).Wrap().TextColor(t.TextMuted).FontSize(12)
					}
				} else if !editor.Draft.BuiltIn || editor.Draft.Pattern != "" {
					pattern := editor.Draft.Pattern
					settingsEditorField(c, i18n.T("regular_expression"), func() {
						if ui.TextInput(c.Key("rule-editor-pattern"), &pattern).Label(i18n.T("regular_expression")).Placeholder(i18n.T("example_i_env")).FillWidth().Changed() {
							a.updateRuleDraft(func(rule *guardrails.Rule) { rule.Pattern = pattern })
						}
					})
					notes := ui.Column(c.Key("rule-pattern-notes")).FillWidth()
					open := ui.Local(notes, "notes-open", func() bool { return false })
					notes.Children(func() {
						ui.Collapsible(c, i18n.T("syntax_notes"), open, func() {
							ui.Text(c, i18n.T("go_re2_syntax_i_ignores_case")).Wrap().TextColor(t.TextMuted).FontSize(12)
						})
					})
				}
				if !editor.Draft.BuiltIn {
					action := editor.Draft.ActionTemplate
					settingsEditorField(c, i18n.T("suggested_review_command_optional"), func() {
						if ui.TextInput(c.Key("rule-editor-action"), &action).Label(i18n.T("suggested_review_command")).Placeholder(i18n.T("example_git_status_s")).FillWidth().Changed() {
							a.updateRuleDraft(func(rule *guardrails.Rule) { rule.ActionTemplate = action })
						}
					})
					ui.Text(c, i18n.T("copy_only")).TextColor(t.TextMuted).FontSize(12)
				}
			})
		})
		if errText := a.currentRuleError(); errText != "" {
			ui.Text(c, i18n.Text(errText)).Wrap().TextColor(t.Danger).FontSize(12)
		}
		ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			status := i18n.T("no_changes_yet")
			if settingsRuleEditorChanged(editor) {
				status = i18n.T("unsaved_changes")
			}
			if busy {
				status = i18n.T("saving_locally")
			}
			ui.Text(c, status).FontSize(12).TextColor(t.TextMuted)
			ui.Spacer(c)
			ui.Button(c.Key("rule-editor-cancel"), i18n.T("cancel")).Disabled(busy).OnClick(a.closeRuleEditor)
			ui.PrimaryButton(c.Key("rule-editor-save"), i18n.T("save_rule")).Disabled(busy).OnClick(a.commitRuleEditor)
		})
	})
	if modal.Dismissed() {
		a.closeRuleEditor()
	}
	if editor.ConfirmDiscard {
		confirmOpen := true
		confirmation := auditDialog(c, "rule-discard-modal", &confirmOpen, 420, 0, func() {
			ui.Text(c, i18n.T("discard_unsaved_changes")).Bold().FontSize(18)
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				ui.Button(c.Key("discard-continue"), i18n.T("keep_editing")).OnClick(a.keepRuleEditor)
				ui.PrimaryButton(c.Key("discard-rule-edits"), i18n.T("discard_changes")).OnClick(func() { a.mu.Lock(); a.ruleEditor = nil; a.ruleError = ""; a.mu.Unlock() })
			})
		})
		if confirmation.Dismissed() {
			a.keepRuleEditor()
		}
	}
}

func settingsEditorField(c *ui.Context, title string, body func()) {
	ui.Column(c).FillWidth().Gap(7).Children(func() {
		ui.Text(c, title).Bold().FontSize(13)
		body()
	})
}

func settingsRuleEditorChanged(editor *ruleEditorState) bool {
	if ruleChanged(editor.Draft, editor.Original) {
		return true
	}
	if editor.Draft.ThresholdUnit != "" {
		value, err := strconv.ParseFloat(strings.TrimSpace(editor.ThresholdInput), 64)
		return err != nil || value != editor.Original.Threshold
	}
	return false
}

func (a *App) keepRuleEditor() {
	a.mu.Lock()
	if a.ruleEditor != nil {
		a.ruleEditor.ConfirmDiscard = false
	}
	a.mu.Unlock()
}
