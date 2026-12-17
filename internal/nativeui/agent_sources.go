package nativeui

import (
	"fmt"
	"github.com/amlun/agentlens/internal/i18n"
	"strings"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

func supportedSessionSource(id string) bool {
	if id == "" {
		return true
	}
	for _, source := range bindings.AgentSources() {
		if source.ID == id {
			return source.Ready
		}
	}
	return false
}

func matchesSessionSource(session bindings.SessionSummary, source string) bool {
	return source == "" || strings.EqualFold(strings.TrimSpace(session.Agent), source)
}

func (a *App) setSessionSource(source string) {
	if !supportedSessionSource(source) {
		return
	}
	a.mu.Lock()
	a.listSource = source
	a.mu.Unlock()
}

func (a *App) browseAgentSessions(source string) {
	if !supportedSessionSource(source) {
		return
	}
	a.mu.Lock()
	a.listSource, a.query, a.listFilter = source, "", "all"
	a.view, a.showSessions = viewMonitor, true
	a.mu.Unlock()
}

func (a *App) sessionSourcePicker(c *ui.Context, selected string) {
	value := i18n.T("all_sources")
	options := []string{value}
	ids := map[string]string{value: ""}
	for _, source := range bindings.AgentSources() {
		if !source.Ready {
			continue
		}
		options = append(options, source.Label)
		ids[source.Label] = source.ID
		if source.ID == selected {
			value = source.Label
		}
	}
	if ui.Select(c.Key("session-source"), &value, options).Label(i18n.T("choose_log_sources")).FillWidth().MinWidth(0).Height(28).FontSize(12).Changed() {
		a.setSessionSource(ids[value])
	}
}

func (a *App) renderAgentSources(c *ui.Context) {
	p := designPalette(c)
	sources := bindings.AgentSources()
	a.mu.RLock()
	selected := a.listSource
	a.mu.RUnlock()
	ready := 0
	for _, source := range sources {
		if source.Ready {
			ready++
		}
	}
	auditSection(c, "agent-sources", i18n.T("log_sources"), fmt.Sprintf(i18n.T("d_connected"), ready), func() {
		shown := 0
		for _, source := range sources {
			if !source.Ready {
				continue
			}
			if shown > 0 {
				inspectorCardDivider(c)
			}
			shown++
			note := i18n.T("connected")
			if selected == source.ID {
				note = i18n.T("connected_current_filter")
			}
			auditRow(c, "source-"+source.ID, "terminal", source.Label, note, p.Accent, false, func() {
				auditTextButton(c, "browse-source-"+source.ID, i18n.T("view_session")).Label(i18n.T("view") + source.Label + i18n.T("sessions")).OnClick(func() { a.browseAgentSessions(source.ID) })
			})
		}
		inspectorCardDivider(c)
		more := ui.Column(c.Key("more-agent-sources")).FillWidth().MinWidth(0).Padding(10, 16)
		open := ui.Local(more, "open", func() bool { return false })
		more.Children(func() {
			ui.Collapsible(c, i18n.T("more_sources"), open, func() {
				ui.Column(c).FillWidth().MinWidth(0).Gap(9).Padding(10, 0, 0).Children(func() {
					for _, source := range sources {
						if source.Ready {
							continue
						}
						ui.Row(c.Key("source-" + source.ID)).FillWidth().MinWidth(0).Gap(8).Children(func() {
							ui.Text(c, source.Label).Grow(1).MinWidth(0).SingleLine().FontSize(12).TextColor(p.Muted)
							ui.Text(c, i18n.T("not_connected")).Shrink(0).FontSize(11).TextColor(p.Muted)
						})
					}
				})
			})
		})
	})
}
