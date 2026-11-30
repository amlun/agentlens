package bindings

import "github.com/amlun/agentlens/internal/adapter"

type AgentSource struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Ready bool   `json:"ready"`
}

// AgentSources keeps support labels consistent with the installed parsers.
// Unimplemented sources are informational and cannot be selected for reading.
func AgentSources() []AgentSource {
	sources := []AgentSource{
		{ID: "codex", Label: "Codex"}, {ID: "claude", Label: "Claude Code"},
		{ID: "cursor", Label: "Cursor"}, {ID: "openclaw", Label: "OpenClaw"},
		{ID: "dsh", Label: "Dsh"}, {ID: "hermes", Label: "Hermes"}, {ID: "gemini-cli", Label: "Gemini CLI"},
	}
	registered := map[string]bool{}
	for _, a := range adapter.Adapters() {
		registered[a.Name()] = true
	}
	for i := range sources {
		sources[i].Ready = registered[sources[i].ID]
	}
	return sources
}
