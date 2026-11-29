package nativeui

import (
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
				ui.Text(c, "规则提示 · "+strings.ToUpper(finding.Severity)).Tooltip("仅提示核查，不暂停或拦截代理。").FontSize(11).TextColor(monitorRiskColor(c, finding.Severity))
			})
			ui.Text(c, finding.Title).FillWidth().Wrap().Bold().FontSize(12)
			ui.Text(c, finding.WhyItMatters).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
		})
	}
}
