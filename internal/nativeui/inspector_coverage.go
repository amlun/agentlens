package nativeui

import (
	"fmt"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

// Counts retain the parser's units: an unknown content block is an item, not
// necessarily an entire source record. No percentage can be inferred here.
func inspectorParsingCoverage(c *ui.Context, session *bindings.SessionView) {
	p := designPalette(c)
	inspectorKeyValue(c, "records", "已扫描记录", fmt.Sprint(session.Coverage.Records), p.Text)
	inspectorKeyValue(c, "ignored", "已忽略项", fmt.Sprint(session.Coverage.Ignored), p.Text)
	unknownInk := p.Text
	if session.Coverage.Unknown > 0 {
		unknownInk = inspectorStateColor(c, "pending")
	}
	inspectorKeyValue(c, "unknown", "未识别项", fmt.Sprint(session.Coverage.Unknown), unknownInk)
	ui.Column(c).FillWidth().MinWidth(0).Padding(6, inspectorCardPadding).Gap(6).Children(func() {
		ui.Text(c, "未识别项和忽略项按记录或内容块计数，不能据此推算解析百分比。").FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
		for _, kind := range session.Coverage.UnknownTypes {
			ui.Text(c, "未支持类型 · "+kind).FillWidth().Wrap().Font(workbenchMonoFont).FontSize(11).TextColor(unknownInk)
		}
		if session.Summary.IndexError != "" {
			ui.Text(c, session.Summary.IndexError).FillWidth().Wrap().FontSize(12).TextColor(inspectorStateColor(c, "pending"))
		}
		for _, warning := range session.Warnings {
			ui.Text(c, warning).FillWidth().Wrap().FontSize(12).TextColor(inspectorStateColor(c, "pending"))
		}
	})
}
