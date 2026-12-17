package nativeui

import (
	"fmt"
	"testing"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/amlun/agentlens/internal/guardrails"
	"github.com/amlun/agentlens/internal/i18n"
	"github.com/egoist/mygo/ui"
)

func TestMissedCopyUsesDisplayLanguage(t *testing.T) {
	previous := i18n.Current()
	t.Cleanup(func() { i18n.Set(previous) })
	i18n.Set(i18n.Chinese)
	sourceNote := i18n.T("estimated_from_frontier_coding_model_reference")
	for _, lang := range []i18n.Lang{i18n.English, i18n.Chinese} {
		i18n.Set(lang)
		app := inspectorOverviewFixture()
		app.session.Risk.Cost.PricingNote = sourceNote
		tester := ui.NewTester(func(c *ui.Context) { ui.Column(c).Fill().Children(func() { inspectorOverviewUsage(c, app.session) }) }, 360, 700)
		if !tester.HasText(i18n.T("estimated_from_frontier_coding_model_reference")) {
			t.Fatal("pricing note was not translated")
		}
		if app.session.Risk.Cost.PricingNote != sourceNote {
			t.Fatal("display changed stored pricing note")
		}
		for _, unit := range []string{"次数", "文件数"} {
			app = sanitizedSettingsApp()
			rule := guardrails.Rule{ID: "synthetic-threshold", Name: "Synthetic rule", BuiltIn: true, Category: "quality", Severity: "p1", Enabled: true, Threshold: 2, ThresholdUnit: unit}
			app.rules = []guardrails.Rule{rule}
			tester = ui.NewTester(app.renderSettings, 760, 700)
			want := fmt.Sprintf(i18n.T("threshold_s_s"), "2", i18n.Text(unit))
			if !tester.HasText(want) {
				t.Errorf("threshold metadata missing %q", want)
			}
			app.editRule(rule)
			tester.Frame()
			if !tester.HasText(i18n.T("trigger_threshold_2") + i18n.Text(unit)) {
				t.Error("threshold editor unit was not translated")
			}
			if app.ruleEditor.Draft.ThresholdUnit != unit {
				t.Error("display changed stored threshold unit")
			}
		}
		want := "看看这张图\n[图片附件]\n[文档附件]"
		if lang == i18n.English {
			want = "看看这张图\n[Image attachment]\n[Document attachment]"
		}
		expanded := true
		event := bindings.Event{ID: "synthetic-attachments", Text: "看看这张图\n[图片附件]\n[文档附件]"}
		tester = ui.NewTester(func(c *ui.Context) {
			ui.Column(c).Fill().Children(func() { app.monitorMessageBody(c, event, messagePresentation{}, &expanded) })
		}, 360, 700)
		if !tester.HasText(want) {
			t.Error("expanded timeline message did not translate placeholders")
		}
		if got := displayEventText("看看这张图\n[图片附件]\n[文档附件]"); got != want {
			t.Errorf("message = %q, want %q", got, want)
		}
	}
}
