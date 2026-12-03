package bindings

import (
	"testing"

	"github.com/amlun/agentlens/internal/adapter"
)

func TestAgentSourcesReflectRegisteredParsers(t *testing.T) {
	registered := map[string]bool{}
	for _, a := range adapter.Adapters() {
		registered[a.Name()] = true
	}
	seen := map[string]bool{}
	for _, s := range AgentSources() {
		if s.ID == "" || s.Label == "" || seen[s.ID] {
			t.Fatalf("invalid source entry: %+v", s)
		}
		seen[s.ID] = true
		if s.Ready != registered[s.ID] {
			t.Fatalf("support label disagrees with parser registry: %+v", s)
		}
	}
	for id := range registered {
		if !seen[id] {
			t.Errorf("registered parser %s is absent from settings", id)
		}
	}
	if !seen["claude"] || !seen["codex"] || !seen["cursor"] {
		t.Fatal("supported agents missing")
	}
}
