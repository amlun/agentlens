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
			title := i18n.T("调整规则 · ") + editor.Draft.Name
			if editor.Creating {
				title = i18n.T("新增自定义规则")
			}
			ui.Text(c, title).Grow(1).MinWidth(0).SingleLine().Bold().FontSize(20).Tooltip(i18n.T("保存后用于日志提示；历史统计随索引更新。"))
			auditTextButton(c, "rule-editor-close", i18n.T("关闭")).Disabled(busy).OnClick(a.closeRuleEditor)
		})
		ui.Divider(c)
		ui.Scroll(c.Key("rule-editor-fields")).Grow(1).FillWidth().MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Gap(16).Padding(0, 4, 8, 0).Disabled(busy).Children(func() {
				if !editor.Draft.BuiltIn {
					name := editor.Draft.Name
					settingsEditorField(c, i18n.T("规则名称"), func() {
						if ui.TextInput(c.Key("rule-editor-name"), &name).Label(i18n.T("编辑规则名称")).Placeholder(i18n.T("例如：生产配置文件访问")).FillWidth().Changed() {
							a.updateRuleDraft(func(rule *guardrails.Rule) { rule.Name = name })
						}
					})
					description := editor.Draft.Description
					settingsEditorField(c, i18n.T("说明"), func() {
						if ui.TextArea(c.Key("rule-editor-description"), &description).Label(i18n.T("规则说明")).Placeholder(i18n.T("说明这条规则需要关注的行为")).FillWidth().Height(66).Changed() {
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
						target := i18n.T("文件路径")
						if editor.Draft.Target == "command_regex" {
							target = i18n.T("命令文本")
						}
						settingsEditorField(c, i18n.T("匹配目标"), func() {
							if ui.Select(c.Key("rule-editor-target"), &target, []string{i18n.T("文件路径"), i18n.T("命令文本")}).Label(i18n.T("匹配目标")).FillWidth().MinWidth(0).Changed() {
								value := "path_regex"
								if target == "命令文本" {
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
					settingsEditorField(c, i18n.T("提示级别"), func() {
						if ui.Select(c.Key("rule-editor-severity"), &severity, []string{"P0", "P1", "P2"}).Label(i18n.T("提示级别")).FillWidth().MinWidth(0).Changed() {
							a.updateRuleDraft(func(rule *guardrails.Rule) { rule.Severity = strings.ToLower(severity) })
						}
					})
				})
				enabled := editor.Draft.Enabled
				if ui.Checkbox(c.Key("rule-editor-enabled"), &enabled, i18n.T("启用此规则")).Changed() {
					a.updateRuleDraft(func(rule *guardrails.Rule) { rule.Enabled = enabled })
				}
				if editor.Draft.ThresholdUnit != "" {
					threshold := editor.ThresholdInput
					settingsEditorField(c, i18n.T("触发阈值 · ")+editor.Draft.ThresholdUnit, func() {
						if ui.TextInput(c.Key("rule-editor-threshold"), &threshold).Label(i18n.T("触发阈值")).Placeholder("0").FillWidth().Changed() {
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
						ui.Text(c, i18n.T("按参考费率估算；0 表示关闭预算提示。")).Wrap().TextColor(t.TextMuted).FontSize(12)
					}
				} else if !editor.Draft.BuiltIn || editor.Draft.Pattern != "" {
					pattern := editor.Draft.Pattern
					settingsEditorField(c, i18n.T("正则表达式"), func() {
						if ui.TextInput(c.Key("rule-editor-pattern"), &pattern).Label(i18n.T("正则表达式")).Placeholder(i18n.T(`例如 (?i)\.env`)).FillWidth().Changed() {
							a.updateRuleDraft(func(rule *guardrails.Rule) { rule.Pattern = pattern })
						}
					})
					notes := ui.Column(c.Key("rule-pattern-notes")).FillWidth()
					open := ui.Local(notes, "notes-open", func() bool { return false })
					notes.Children(func() {
						ui.Collapsible(c, i18n.T("语法说明"), open, func() {
							ui.Text(c, i18n.T("Go / RE2 语法；(?i) 忽略大小写，不支持回溯引用。保存时校验。")).Wrap().TextColor(t.TextMuted).FontSize(12)
						})
					})
				}
				if !editor.Draft.BuiltIn {
					action := editor.Draft.ActionTemplate
					settingsEditorField(c, i18n.T("建议核查命令（可选）"), func() {
						if ui.TextInput(c.Key("rule-editor-action"), &action).Label(i18n.T("建议核查命令")).Placeholder(i18n.T("例如 git status -s")).FillWidth().Changed() {
							a.updateRuleDraft(func(rule *guardrails.Rule) { rule.ActionTemplate = action })
						}
					})
					ui.Text(c, i18n.T("仅复制")).TextColor(t.TextMuted).FontSize(12)
				}
			})
		})
		if errText := a.currentRuleError(); errText != "" {
			ui.Text(c, errText).Wrap().TextColor(t.Danger).FontSize(12)
		}
		ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			status := i18n.T("尚无修改")
			if settingsRuleEditorChanged(editor) {
				status = i18n.T("有未保存的修改")
			}
			if busy {
				status = i18n.T("正在保存到本机…")
			}
			ui.Text(c, status).FontSize(12).TextColor(t.TextMuted)
			ui.Spacer(c)
			ui.Button(c.Key("rule-editor-cancel"), i18n.T("取消")).Disabled(busy).OnClick(a.closeRuleEditor)
			ui.PrimaryButton(c.Key("rule-editor-save"), i18n.T("保存规则")).Disabled(busy).OnClick(a.commitRuleEditor)
		})
	})
	if modal.Dismissed() {
		a.closeRuleEditor()
	}
	if editor.ConfirmDiscard {
		confirmOpen := true
		confirmation := auditDialog(c, "rule-discard-modal", &confirmOpen, 420, 0, func() {
			ui.Text(c, i18n.T("放弃未保存的修改？")).Bold().FontSize(18)
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				ui.Button(c.Key("discard-continue"), i18n.T("继续编辑")).OnClick(a.keepRuleEditor)
				ui.PrimaryButton(c.Key("discard-rule-edits"), i18n.T("放弃修改")).OnClick(func() { a.mu.Lock(); a.ruleEditor = nil; a.ruleError = ""; a.mu.Unlock() })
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
