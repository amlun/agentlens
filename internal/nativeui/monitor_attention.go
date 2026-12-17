package nativeui

import (
	"github.com/amlun/agentlens/internal/i18n"
	"strings"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

func monitorEventRiskLevel(session *bindings.SessionView, eventID string) string {
	if session == nil {
		return ""
	}
	level := ""
	for _, finding := range session.Risk.Findings {
		for _, id := range finding.EvidenceIDs {
			if id == eventID && (level == "" || finding.Severity < level) {
				level = finding.Severity
			}
		}
	}
	return level
}

func (a *App) monitorEventRisk(c *ui.Context, session *bindings.SessionView, eventID string) {
	p := designPalette(c)
	for _, finding := range session.Risk.Findings {
		linked := false
		for _, id := range finding.EvidenceIDs {
			if id == eventID {
				linked = true
				break
			}
		}
		if !linked {
			continue
		}
		ui.Column(c.Key("event-risk-"+finding.ID)).FillWidth().Padding(11).Gap(6).Border(1, p.Rim).BorderStartWidth(3).BorderColor(monitorRiskColor(c, finding.Severity)).Background(p.Card).Radius(12).Children(func() {
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				monitorIcon(c, monitorWarning, monitorRiskColor(c, finding.Severity))
				ui.Text(c, i18n.T("rule_alerts_2")+strings.ToUpper(finding.Severity)).FontSize(11).TextColor(monitorRiskColor(c, finding.Severity))
			})
			ui.Text(c, i18n.Text(finding.Title)).FillWidth().Wrap().Bold().FontSize(12)
			ui.Text(c, i18n.Text(finding.WhyItMatters)).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
		})
	}
}
