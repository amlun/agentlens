package nativeui

import (
	"fmt"
	"github.com/amlun/agentlens/internal/i18n"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

// Counts retain the parser's units: an unknown content block is an item, not
// necessarily an entire source record. No percentage can be inferred here.
func inspectorParsingCoverage(c *ui.Context, session *bindings.SessionView) {
	p := designPalette(c)
	inspectorKeyValue(c, "records", i18n.T("scanned_records"), fmt.Sprint(session.Coverage.Records), p.Text)
	inspectorKeyValue(c, "ignored", i18n.T("ignored_items"), fmt.Sprint(session.Coverage.Ignored), p.Text)
	unknownInk := p.Text
	if session.Coverage.Unknown > 0 {
		unknownInk = inspectorStateColor(c, "pending")
	}
	inspectorKeyValue(c, "unknown", i18n.T("unrecognized_items"), fmt.Sprint(session.Coverage.Unknown), unknownInk)
	ui.Column(c).FillWidth().MinWidth(0).Padding(6, inspectorCardPadding).Gap(6).Children(func() {
		ui.Text(c, i18n.T("unrecognized_and_ignored_items_are_counted")).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
		for _, kind := range session.Coverage.UnknownTypes {
			ui.Text(c, i18n.T("unsupported_type")+kind).FillWidth().Wrap().Font(workbenchMonoFont).FontSize(11).TextColor(unknownInk)
		}
		if session.Summary.IndexError != "" {
			ui.Text(c, i18n.Text(session.Summary.IndexError)).FillWidth().Wrap().FontSize(12).TextColor(inspectorStateColor(c, "pending"))
		}
		for _, warning := range session.Warnings {
			ui.Text(c, warning).FillWidth().Wrap().FontSize(12).TextColor(inspectorStateColor(c, "pending"))
		}
	})
}
