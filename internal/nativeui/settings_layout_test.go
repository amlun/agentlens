package nativeui

import (
	"testing"

	"github.com/amlun/agentlens/internal/guardrails"
	"github.com/amlun/agentlens/internal/store"
	"github.com/egoist/mygo/ui"
)

func sanitizedSettingsApp() *App {
	return &App{
		settingsPage: settingsRules, theme: "system", ruleEnabled: "all",
		rules: []guardrails.Rule{
			{ID: "demo-security", Name: "安全检查", Description: "核对虚构配置路径。", Category: "security", Severity: "p1", Enabled: true, BuiltIn: true},
			{ID: "demo-custom", Name: "测试配置访问", Description: "仅用于 sanitized 表单测试。", Category: "custom", Severity: "p2", Enabled: false, Pattern: `(?i)demo\.conf`, Target: "path_regex"},
		},
		status: &store.Status{DBPath: "/tmp/agentlens-demo/index.db", IndexedSessions: 8, TotalFindings: 3, FileSize: 4096},
	}
}

func TestAuditSettingsNarrowNavigationAndRuleFilters(t *testing.T) {
	app := sanitizedSettingsApp()
	tester := ui.NewTester(app.renderSettings, 760, 700)
	for _, label := range []string{"外观与更新", "审查规则", "索引维护", "＋ 新增自定义规则"} {
		assertNativeControlWithinWindow(t, tester, label, 760, 700)
	}
	if err := tester.Click("查找审查规则"); err != nil {
		t.Fatal(err)
	}
	tester.Type("does-not-exist")
	if !tester.HasText("没有匹配的规则") {
		t.Fatal("query should remove unmatched rules")
	}
	if err := tester.Click("清除筛选"); err != nil {
		t.Fatal(err)
	}
	if app.ruleQuery != "" || app.ruleEnabled != "all" {
		t.Fatal("clear filters did not update rule state")
	}
	if err := tester.Click("全部状态"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("仅停用"); err != nil {
		t.Fatal(err)
	}
	if tester.HasText("核对虚构配置路径。") || !tester.HasText("测试配置访问") {
		t.Fatal("disabled filter is not reflected in rule list")
	}
	if err := tester.Click("索引维护"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("本机索引") || !tester.HasText("数据库路径") {
		t.Fatal("index navigation lost native status")
	}
	if err := tester.Click("外观与更新"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("界面外观") || !tester.HasText("本地数据边界") {
		t.Fatal("appearance navigation did not restore preference groups")
	}
}

func TestAuditSettingsNarrowRuleFormAndDiscard(t *testing.T) {
	app := sanitizedSettingsApp()
	tester := ui.NewTester(app.renderSettings, 760, 620)
	if err := tester.Click("＋ 新增自定义规则"); err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"取消", "保存规则"} {
		assertNativeControlWithinWindow(t, tester, label, 760, 620)
	}
	if err := tester.Click("保存规则"); err != nil {
		t.Fatal(err)
	}
	if app.ruleError != "请填写规则名称。" {
		t.Fatalf("missing required name validation: %q", app.ruleError)
	}
	if err := tester.Click("编辑规则名称"); err != nil {
		t.Fatal(err)
	}
	tester.Type("虚构生产配置")
	if app.ruleEditor.Draft.Name != "虚构生产配置" {
		t.Fatal("native text field did not update rule draft")
	}
	if err := tester.Click("文件路径"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("命令文本"); err != nil {
		t.Fatal(err)
	}
	if app.ruleEditor.Draft.Target != "command_regex" {
		t.Fatal("target select did not update draft")
	}
	if err := tester.Click("启用此规则"); err != nil {
		t.Fatal(err)
	}
	if app.ruleEditor.Draft.Enabled {
		t.Fatal("rule form enabled checkbox did not update draft")
	}
	if err := tester.Click("保存规则"); err != nil {
		t.Fatal(err)
	}
	if app.ruleError != "请填写匹配正则表达式。" {
		t.Fatalf("missing pattern validation: %q", app.ruleError)
	}
	if err := tester.Click("取消"); err != nil {
		t.Fatal(err)
	}
	if app.ruleEditor == nil || !app.ruleEditor.ConfirmDiscard {
		t.Fatal("dirty form should ask before discarding")
	}
	tester.Key(0, ui.KeyEscape)
	if app.ruleEditor == nil || app.ruleEditor.ConfirmDiscard {
		t.Fatal("Escape should close only the top discard confirmation")
	}
	if err := tester.Click("取消"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("放弃修改"); err != nil {
		t.Fatal(err)
	}
	if app.ruleEditor != nil {
		t.Fatal("discard did not close the rule editor")
	}
}

func TestAuditSettingsRejectInvalidThresholdAndRegex(t *testing.T) {
	for _, input := range []string{"", "not-a-number", "NaN", "+Inf", "-1", "1.25"} {
		t.Run(input, func(t *testing.T) {
			app := sanitizedSettingsApp()
			rule := guardrails.Rule{ID: "demo-threshold", Name: "预算提示", BuiltIn: true, Threshold: 2, ThresholdUnit: "次", Enabled: true}
			app.editRule(rule)
			app.ruleEditor.ThresholdInput = input
			tester := ui.NewTester(app.renderSettings, 760, 620)
			if err := tester.Click("保存规则"); err != nil {
				t.Fatal(err)
			}
			if app.ruleError == "" || app.ruleBusy {
				t.Fatal("invalid threshold was submitted to the backend")
			}
			if err := tester.Click("取消"); err != nil {
				t.Fatal(err)
			}
			if app.ruleEditor == nil || !app.ruleEditor.ConfirmDiscard {
				t.Fatal("invalid threshold input should still be protected as an unsaved edit")
			}
		})
	}
	app := sanitizedSettingsApp()
	app.newCustomRule()
	app.ruleEditor.Draft.Name, app.ruleEditor.Draft.Pattern = "虚构正则", "["
	tester := ui.NewTester(app.renderSettings, 760, 620)
	if err := tester.Click("保存规则"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("正则表达式无效") || app.ruleBusy {
		t.Fatal("invalid RE2 pattern escaped local validation")
	}
}
