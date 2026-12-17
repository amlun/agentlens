package nativeui

import (
	"fmt"
	"github.com/amlun/agentlens/internal/i18n"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/amlun/agentlens/internal/guardrails"
	"github.com/amlun/agentlens/internal/store"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *App) renderSettings(c *ui.Context) {
	t := c.Theme()
	a.mu.RLock()
	page, theme := a.settingsPage, a.theme
	rules := append([]guardrails.Rule(nil), a.rules...)
	status := a.status
	loading, errText := a.loading, a.errorText
	indexBusy := a.indexBusy
	update, updateBusy, updateMessage, updateError := a.update, a.updateBusy, a.updateMessage, a.updateError
	query, enabledFilter := a.ruleQuery, a.ruleEnabled
	editor := a.ruleEditor
	if editor != nil {
		copy := *editor
		editor = &copy
	}
	ruleBusy, ruleError := a.ruleBusy, a.ruleError
	a.mu.RUnlock()
	queryValue := query
	modules := []auditPageModule{
		{i18n.T("appearance_updates"), i18n.T("theme_updates_privacy"), "settings"}, {i18n.T("review_rules"), i18n.T("alert_conditions_levels"), "rules"}, {i18n.T("index_maintenance"), i18n.T("log_sources_local_storage"), "layers"},
	}
	heading := modules[0].label
	if page >= 0 && page < len(modules) {
		heading = modules[page].label
	}
	auditPageFrame(c, i18n.T("settings"), heading, fmt.Sprint(page), func() {
		auditTextButton(c, "settings-back", i18n.T("back_to_sessions_1")).FontSize(12).OnClick(func() { a.setView(viewMonitor) })
	}, func() {
		auditPageModules(c, "settings-page-", modules, page, func(next int) { a.mu.Lock(); a.settingsPage = next; a.mu.Unlock() })
	}, func() {
		if loading {
			ui.Row(c).Gap(8).Children(func() {
				ui.Spinner(c)
				message := i18n.T("reading_settings")
				if indexBusy {
					message = i18n.T("maintaining_local_index")
				}
				ui.Text(c, message).TextColor(t.TextMuted).FontSize(12)
			})
		}
		if errText != "" {
			ui.Text(c, i18n.Text(errText)).Wrap().TextColor(t.Danger).FontSize(13)
		}
		switch page {
		case settingsRules:
			a.renderRuleSettings(c, rules, queryValue, enabledFilter, ruleBusy, ruleError, editor)
		case settingsIndex:
			a.renderAgentSources(c)
			a.renderIndexSettings(c, status, loading)
		default:
			a.renderAppearanceSettings(c, theme, update, updateBusy, updateMessage, updateError)
			a.renderAttentionSettings(c)
		}
	}, func() { a.auditPageFooter(c) })
	if page == settingsRules && editor != nil && editor.Open {
		a.ruleEditorModal(c, editor)
	}
}

func (a *App) renderAppearanceSettings(c *ui.Context, theme string, update *mygo.Update, updateBusy bool, updateMessage, updateError string) {
	t := c.Theme()
	p := designPalette(c)
	auditSection(c, "appearance", i18n.T("appearance"), "", func() {
		auditRow(c, "theme", "sun", i18n.T("ui_appearance"), i18n.T("applies_immediately_and_is_saved_on"), p.Accent, true, func() {
			for _, option := range []struct{ id, label string }{{"light", i18n.T("light")}, {"dark", i18n.T("dark")}, {"system", i18n.T("follow_system")}} {
				settingsThemeTile(c, option.id, option.label, theme == option.id, func() { a.setTheme(option.id) })
			}
		})
	})
	auditSection(c, "updates", i18n.T("update"), "", func() {
		note := i18n.T("only_compatible_signed_updates_are_installed")
		if !mygo.Updater.Enabled() {
			note = i18n.T("this_build_has_no_signed_update")
		}
		auditRow(c, "update", "download", i18n.T("app_updates"), note, designSemanticColor(c, "file-read"), false, func() {
			if update != nil {
				ui.PrimaryButton(c, i18n.T("download_and_install")+update.Version).Disabled(updateBusy).OnClick(a.installUpdate)
			}
			ui.Button(c.Key("check-updates"), map[bool]string{true: i18n.T("checking"), false: i18n.T("check_for_updates")}[updateBusy]).Disabled(updateBusy || !mygo.Updater.Enabled()).OnClick(a.checkForUpdate)
		})
		if updateMessage != "" || updateError != "" {
			inspectorCardDivider(c)
			ui.Column(c).FillWidth().Padding(10, 16, 12, 58).Gap(4).Children(func() {
				if updateMessage != "" {
					ui.Text(c, i18n.Text(updateMessage)).Wrap().TextColor(t.Success).FontSize(12)
				}
				if updateError != "" {
					ui.Text(c, i18n.Text(updateError)).Wrap().TextColor(t.Danger).FontSize(12)
				}
			})
		}
	})
	auditSection(c, "privacy", i18n.T("privacy_data"), "", func() {
		auditRow(c, "local", "local", i18n.T("local_data_boundary"), i18n.T("parsing_indexing_and_rule_evaluation_all"), designSemanticColor(c, "verify"), false, nil)
		inspectorCardDivider(c)
		auditRow(c, "share", "export", i18n.T("review_before_sharing"), i18n.T("logs_include_prompts_commands_code_and"), p.Amber, false, nil)
	})
}

// settingsThemeTile previews the theme with a tiny window instead of a word.
func settingsThemeTile(c *ui.Context, id, label string, selected bool, choose func()) {
	p := designPalette(c)
	tile := monitorQuietButton(c.Key("theme-"+id), "").Label(label).Width(132).Padding(8).Radius(10).Border(1, colorWhen(selected, p.Accent, p.Rim)).OnClick(choose)
	if selected {
		tile.Background(p.Tint.Over(p.Card))
	}
	tile.Children(func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			light := themeSwatch{canvas: ui.RGB(246, 245, 241), sidebar: ui.RGB(236, 235, 229), card: ui.RGB(255, 255, 255), ink: ui.RGB(60, 66, 63)}
			dark := themeSwatch{canvas: ui.RGB(30, 33, 32), sidebar: ui.RGB(38, 42, 40), card: ui.RGB(47, 52, 50), ink: ui.RGB(200, 206, 202)}
			ui.Row(c).FillWidth().Height(64).Radius(7).Clip().Border(1, p.Rim).Children(func() {
				switch id {
				case "dark":
					themeMiniWindow(c, dark, p.Accent)
				case "system":
					ui.Row(c).Grow(1).FillHeight().Clip().Children(func() { themeMiniWindow(c, light, p.Accent) })
					ui.Row(c).Grow(1).FillHeight().Clip().Children(func() { themeMiniWindow(c, dark, p.Accent) })
				default:
					themeMiniWindow(c, light, p.Accent)
				}
			})
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				ring := ui.Row(c).Size(14, 14).Shrink(0).Radius(7).Border(1.5, colorWhen(selected, p.Accent, p.Muted.Alpha(.6))).AlignItems(ui.Center).Justify(ui.Center)
				ring.Children(func() {
					if selected {
						ui.Box(c).Size(6, 6).Radius(3).Background(p.Accent)
					}
				})
				ui.Text(c, label).SingleLine().FontWeight(map[bool]int{true: 600, false: 400}[selected]).FontSize(12).TextColor(p.Text)
			})
		})
	})
}

type themeSwatch struct{ canvas, sidebar, card, ink ui.Color }

func themeMiniWindow(c *ui.Context, s themeSwatch, accent ui.Color) {
	ui.Row(c).Grow(1).FillHeight().Background(s.canvas).Children(func() {
		ui.Column(c).Width(26).FillHeight().Padding(8, 5).Gap(4).Background(s.sidebar).Children(func() {
			ui.Box(c).FillWidth().Height(3).Radius(1.5).Background(accent)
			ui.Box(c).FillWidth().Height(3).Radius(1.5).Background(s.ink.Alpha(.35))
			ui.Box(c).FillWidth().Height(3).Radius(1.5).Background(s.ink.Alpha(.35))
		})
		ui.Column(c).Grow(1).FillHeight().Padding(8, 7).Gap(5).Children(func() {
			ui.Box(c).Width(34).Height(4).Radius(2).Background(s.ink.Alpha(.7))
			ui.Column(c).FillWidth().Grow(1).Padding(5).Gap(4).Radius(4).Background(s.card).Children(func() {
				ui.Box(c).FillWidth().Height(3).Radius(1.5).Background(s.ink.Alpha(.3))
				ui.Box(c).Width(22).Height(3).Radius(1.5).Background(s.ink.Alpha(.3))
			})
		})
	})
}

func (a *App) renderRuleSettings(c *ui.Context, rules []guardrails.Rule, queryValue, enabledFilter string, busy bool, errText string, editor *ruleEditorState) {
	t := c.Theme()
	p := designPalette(c)
	enabled := 0
	for _, rule := range rules {
		if rule.Enabled {
			enabled++
		}
	}
	ui.Column(c).FillWidth().Gap(18).Children(func() {
		auditSection(c, "rules-toolbar", i18n.T("review_rules"), fmt.Sprintf(i18n.T("d_d_enabled"), enabled, len(rules)), func() {
			ui.Row(c).FillWidth().MinWidth(0).Wrap().Padding(12, 14).Gap(8).AlignItems(ui.Center).Children(func() {
				if ui.SearchField(c.Key("rule-query"), &queryValue).Label(i18n.T("find_review_rules")).Placeholder(i18n.T("search_name_description_or_regex")).Grow(1).MinWidth(180).Height(28).FontSize(12).Changed() {
					a.mu.Lock()
					a.ruleQuery = queryValue
					a.mu.Unlock()
				}
				filter := i18n.T("all_statuses")
				if enabledFilter == "enabled" {
					filter = i18n.T("enabled_only")
				} else if enabledFilter == "disabled" {
					filter = i18n.T("disabled_only")
				}
				if ui.Select(c.Key("rule-enabled-filter"), &filter, []string{i18n.T("all_statuses"), i18n.T("enabled_only"), i18n.T("disabled_only")}).Label(i18n.T("rule_enabled_state")).Width(112).MinWidth(0).Height(28).FontSize(12).Changed() {
					switch filter {
					case i18n.T("enabled_only"):
						filter = "enabled"
					case i18n.T("disabled_only"):
						filter = "disabled"
					default:
						filter = "all"
					}
					a.mu.Lock()
					a.ruleEnabled = filter
					a.mu.Unlock()
				}
				auditTextButton(c, "reset-guardrail-rules", i18n.T("restore_defaults")).FontSize(12).Disabled(busy).OnClick(a.resetRules)
				designFeedback(c, ui.Button(c.Key("new-guardrail-rule"), "").Label(i18n.T("add_custom_rule_2")).Height(28).Disabled(busy).OnClick(a.newCustomRule)).Children(func() {
					ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() { designGlyph(c, "rules", 14, p.Accent); ui.Text(c, i18n.T("add_rule")).FontSize(12) })
				})
			})
			if errText != "" {
				inspectorCardDivider(c)
				ui.Text(c, i18n.Text(errText)).FillWidth().Padding(10, 14).Wrap().TextColor(colorWhen(strings.HasPrefix(errText, "规则已保存"), t.Success, t.Danger)).FontSize(12)
			}
		})
		groups := []struct{ id, title string }{{"security", i18n.T("sensitive_access_high_impact_operations")}, {"quality", i18n.T("engineering_quality_supply_chain")}, {"cost", i18n.T("cost_repeated_actions")}, {"custom", i18n.T("custom_rule")}}
		shown := 0
		for _, group := range groups {
			var items []guardrails.Rule
			for _, rule := range rules {
				if group.id == "custom" {
					if rule.BuiltIn {
						continue
					}
				} else if !rule.BuiltIn || rule.Category != group.id {
					continue
				}
				if enabledFilter == "enabled" && !rule.Enabled || enabledFilter == "disabled" && rule.Enabled {
					continue
				}
				needle := strings.ToLower(strings.TrimSpace(queryValue))
				if needle != "" && !strings.Contains(strings.ToLower(rule.Name+" "+rule.Description+" "+rule.Pattern), needle) {
					continue
				}
				items = append(items, rule)
			}
			if len(items) == 0 {
				continue
			}
			shown += len(items)
			auditSection(c, "settings-rule-group-"+group.id, group.title, fmt.Sprintf(i18n.T("d_items"), len(items)), func() {
				for index, rule := range items {
					if index > 0 {
						inspectorCardDivider(c)
					}
					a.ruleRow(c, rule, busy)
				}
			})
		}
		if len(rules) == 0 {
			ui.Text(c, i18n.T("no_rules_yet")).FillWidth().Padding(12, 0).FontSize(12).TextColor(t.TextMuted)
		} else if shown == 0 {
			settingsCard(c, i18n.T("no_matching_rules"), "", func() {
				ui.Button(c.Key("clear-rule-filters"), i18n.T("clear_filters")).OnClick(func() {
					a.mu.Lock()
					a.ruleQuery, a.ruleEnabled = "", "all"
					a.mu.Unlock()
				})
			})
		}
	})
}

func (a *App) ruleRow(c *ui.Context, rule guardrails.Rule, busy bool) {
	t := c.Theme()
	p := designPalette(c)
	width := auditContentWidth(c)
	severity := map[string]ui.Color{"p0": t.Danger, "p1": p.Amber}[rule.Severity]
	if severity == (ui.Color{}) {
		severity = p.Muted
	}
	row := ui.Row(c.Key("settings-rule-row-"+rule.ID)).FillWidth().MinWidth(0).Gap(12).Padding(14, 16).AlignItems(ui.Start)
	if width < 560 {
		row = row.Column()
	}
	row.Children(func() {
		ui.Row(c).Grow(1).MinWidth(0).Gap(12).AlignItems(ui.Start).Children(func() {
			ui.Row(c).Width(30).Shrink(0).Padding(1, 0, 0).Children(func() {
				inspectorPill(c, "rule-severity-"+rule.ID, strings.ToUpper(rule.Severity), "", severity)
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Row(c).FillWidth().MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, i18n.Text(rule.Name)).Shrink(1).MinWidth(0).SingleLine().FontWeight(600).FontSize(13).TextColor(colorWhen(rule.Enabled, p.Text, p.Muted))
					if !rule.BuiltIn {
						inspectorPill(c, "rule-custom-"+rule.ID, i18n.T("custom"), "", p.Violet)
					}
				})
				if rule.Description != "" {
					ui.Text(c, i18n.Text(rule.Description)).FillWidth().Wrap().FontSize(12).LineHeight(1.45).TextColor(p.Muted)
				}
				meta := ""
				if rule.ThresholdUnit != "" {
					meta = fmt.Sprintf(i18n.T("threshold_s_s"), strconv.FormatFloat(rule.Threshold, 'f', -1, 64), i18n.Text(rule.ThresholdUnit))
					if rule.ThresholdUnit == "USD" {
						meta += i18n.T("estimate")
					}
				}
				if rule.Pattern != "" {
					target := i18n.T("path")
					if rule.Target == "command_regex" {
						target = i18n.T("command")
					}
					meta = target + " ~ " + rule.Pattern
				}
				if meta != "" {
					ui.Text(c, meta).FillWidth().SingleLine().Tooltip(rule.Pattern).Font(workbenchMonoFont).FontSize(11).TextColor(p.Muted)
				}
			})
		})
		ui.Row(c).Shrink(0).Gap(10).AlignItems(ui.Center).Children(func() {
			enabled := rule.Enabled
			if ui.Switch(c.Key("toggle-rule-"+rule.ID), &enabled).Label(i18n.T("enable") + i18n.Text(rule.Name)).Disabled(busy).Changed() {
				rule.Enabled = enabled
				a.saveRule(rule)
			}
			auditTextButton(c, "edit-rule-"+rule.ID, i18n.T("adjust")).FontSize(12).Disabled(busy).OnClick(func(rule guardrails.Rule) func() {
				return func() { a.editRule(rule) }
			}(rule))
			if !rule.BuiltIn {
				auditTextButton(c, "delete-rule-"+rule.ID, i18n.T("delete_3")).FontSize(12).TextColor(t.Danger).Disabled(busy).OnClick(func(id string) func() {
					return func() { a.deleteRule(id) }
				}(rule.ID))
			}
		})
	})
}

func (a *App) newCustomRule() {
	rule := guardrails.Rule{ID: fmt.Sprintf("custom_%d", timeNowUnixNano()), Name: "", Description: "", Category: "custom", Severity: "p1", Enabled: true, BuiltIn: false, Target: "path_regex"}
	a.mu.Lock()
	a.ruleEditor = &ruleEditorState{Draft: rule, Original: rule, Creating: true, Open: true}
	a.ruleError = ""
	a.mu.Unlock()
}

func (a *App) editRule(rule guardrails.Rule) {
	a.mu.Lock()
	a.ruleEditor = &ruleEditorState{Draft: rule, Original: rule, ThresholdInput: strconv.FormatFloat(rule.Threshold, 'f', -1, 64), Open: true}
	a.ruleError = ""
	a.mu.Unlock()
}

func (a *App) updateRuleDraft(update func(*guardrails.Rule)) {
	a.mu.Lock()
	if a.ruleEditor != nil {
		update(&a.ruleEditor.Draft)
		a.ruleError = ""
	}
	a.mu.Unlock()
}

func (a *App) currentRuleError() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.ruleError
}

func (a *App) editorBusy() bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.ruleBusy
}

func (a *App) closeRuleEditor() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ruleBusy || a.ruleEditor == nil {
		return
	}
	if settingsRuleEditorChanged(a.ruleEditor) {
		a.ruleEditor.ConfirmDiscard = true
		return
	}
	a.ruleEditor = nil
	a.ruleError = ""
}

func (a *App) commitRuleEditor() {
	a.mu.Lock()
	if a.ruleEditor == nil || a.ruleBusy {
		a.mu.Unlock()
		return
	}
	rule := a.ruleEditor.Draft
	if !rule.BuiltIn {
		rule.Name = strings.TrimSpace(rule.Name)
		rule.Description = strings.TrimSpace(rule.Description)
		if rule.Name == "" {
			a.ruleError = "请填写规则名称。"
			a.mu.Unlock()
			return
		}
		if strings.TrimSpace(rule.Pattern) == "" {
			a.ruleError = "请填写匹配正则表达式。"
			a.mu.Unlock()
			return
		}
	}
	if rule.ThresholdUnit != "" {
		threshold, err := strconv.ParseFloat(strings.TrimSpace(a.ruleEditor.ThresholdInput), 64)
		if err != nil || math.IsNaN(threshold) || math.IsInf(threshold, 0) || threshold < 0 {
			a.ruleError = "阈值必须是大于或等于 0 的有效数字。"
			a.mu.Unlock()
			return
		}
		rule.Threshold = threshold
	}
	if rule.ThresholdUnit != "" && rule.ThresholdUnit != "USD" && math.Trunc(rule.Threshold) != rule.Threshold {
		a.ruleError = "次数和文件数阈值必须是整数。"
		a.mu.Unlock()
		return
	}
	if rule.Pattern != "" {
		if _, err := regexp.Compile(rule.Pattern); err != nil {
			a.ruleError = "正则表达式无效：" + err.Error()
			a.mu.Unlock()
			return
		}
	}
	a.ruleBusy = true
	a.ruleError = ""
	a.mu.Unlock()
	go func() {
		rules, err := a.backend.SaveGuardrailRule(rule)
		a.window.Update(func() {
			a.mu.Lock()
			defer a.mu.Unlock()
			a.ruleBusy = false
			if err != nil {
				a.ruleError = err.Error()
				return
			}
			a.rules = rules
			a.ruleEditor = nil
			a.ruleError = "规则已保存到本机；历史统计会随索引更新。"
		})
	}()
}

func ruleChanged(a, b guardrails.Rule) bool {
	return strings.TrimSpace(a.Name) != strings.TrimSpace(b.Name) || strings.TrimSpace(a.Description) != strings.TrimSpace(b.Description) || a.Severity != b.Severity || a.Enabled != b.Enabled || a.Target != b.Target || a.Pattern != b.Pattern || a.Threshold != b.Threshold || a.ActionTemplate != b.ActionTemplate
}

func (a *App) renderIndexSettings(c *ui.Context, status *store.Status, busy bool) {
	t := c.Theme()
	p := designPalette(c)
	if status == nil {
		auditSection(c, "index-missing", i18n.T("local_index"), "", func() {
			auditRow(c, "index-missing", "layers", i18n.T("index_status_unavailable"), i18n.T("you_can_reload_index_status"), p.Muted, false, func() {
				ui.Button(c.Key("reload-index-status"), i18n.T("reload_status")).OnClick(a.loadSettings)
			})
		})
		return
	}
	columns := 3
	if auditContentWidth(c) < 560 {
		columns = 1
	}
	ui.Grid(c).FillWidth().Columns(columns).Gap(12).Children(func() {
		auditStat(c, "indexed", "layers", i18n.T("indexed_sessions"), analyticsDigits(int64(status.IndexedSessions)), "", p.Accent, nil)
		auditStat(c, "findings", "findings", i18n.T("rule_hit_records"), analyticsDigits(int64(status.TotalFindings)), "", p.Amber, nil)
		auditStat(c, "size", "file", i18n.T("index_size"), formatBytes(status.FileSize), "", designSemanticColor(c, "file-read"), nil)
	})
	auditSection(c, "index", i18n.T("local_index"), i18n.T("built_from_source_logs_can_be"), func() {
		ui.Row(c.Key("index-db-path")).FillWidth().MinWidth(0).Padding(12, 16).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Text(c, i18n.T("database_path")).SingleLine().FontSize(12).TextColor(p.Muted)
				ui.Text(c, status.DBPath).FillWidth().SingleLine().Tooltip(status.DBPath).Font(workbenchMonoFont).FontSize(12).TextColor(p.Text)
			})
			monitorIconButton(c.Key("copy-index-path"), i18n.T("copy"), monitorCopy).OnClick(func() { mygo.Clipboard.WriteText(status.DBPath); c.Toast(i18n.T("database_path_copied")) })
		})
		inspectorCardDivider(c)
		inspectorKeyValueWide(c, "synced", i18n.T("last_sync"), relativeWrite(status.LastSyncedAt, time.Now()))
		if status.Indexing {
			inspectorCardDivider(c)
			ui.Column(c).FillWidth().Padding(12, 16).Gap(8).Children(func() {
				ui.Textf(c, i18n.T("indexing_d_d_sessions"), status.IndexDone, status.IndexTotal).TextColor(p.Accent).FontSize(12)
				progress := float32(0)
				if status.IndexTotal > 0 {
					progress = float32(status.IndexDone) / float32(status.IndexTotal)
				}
				inspectorProgress(c, "index", progress, p.Accent)
			})
		}
	})
	auditSection(c, "index-actions", i18n.T("maintenance"), "", func() {
		auditRow(c, "rebuild", "refresh", i18n.T("rebuild_index"), i18n.T("rescan_source_logs_raw_logs_and"), p.Accent, false, func() {
			ui.Button(c.Key("rebuild-index"), i18n.T("rebuild_index")).Disabled(busy || status.Indexing).OnClick(a.rebuildIndex)
		})
		inspectorCardDivider(c)
		auditRow(c, "clear", "stop", i18n.T("clear_index"), i18n.T("deletes_stats_and_rule_hit_caches"), t.Danger, false, func() {
			auditTextButton(c, "clear-index", i18n.T("clear_index")).TextColor(t.Danger).Disabled(busy || status.Indexing).OnClick(a.clearIndex)
		})
	})
}

func inspectorKeyValueWide(c *ui.Context, key, label, value string) {
	p := designPalette(c)
	ui.Row(c.Key("kv-wide-"+key)).FillWidth().MinWidth(0).Padding(12, 16).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).Grow(1).MinWidth(0).SingleLine().FontSize(12).TextColor(p.Muted)
		ui.Text(c, value).Shrink(0).SingleLine().FontSize(12).TextColor(p.Text)
	})
}

func settingsCard(c *ui.Context, title, description string, content func()) {
	auditCard(c, "settings-card-"+title).Gap(12).Padding(16).Children(func() {
		ui.Text(c, title).FontWeight(600).FontSize(14).Tooltip(description)
		content()
	})
}

func timeNowUnixNano() int64 { return time.Now().UnixNano() }
