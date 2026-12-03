package discover

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultDiscoveryIncludesClaudeSubagentsButNotPersistedOutput(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	if err := os.MkdirAll(filepath.Join(home, ".cursor", "projects"), 0700); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		".codex/sessions/day/codex.jsonl":                              `{"type":"session_meta","payload":{"id":"codex"}}`,
		".claude/projects/-work-demo/claude.jsonl":                     `{"type":"file-history-snapshot","snapshot":{}}`,
		".claude/projects/-work-demo/claude/subagents/agent-one.jsonl": `{"type":"user","sessionId":"claude","isSidechain":true,"message":{"content":"child"}}`,
		".claude/projects/-work-demo/claude/tool-results/result.jsonl": `{"type":"user","sessionId":"claude","message":{"content":"stored output"}}`,
		".claude/history.jsonl":                                        `{"display":"not a transcript"}`,
	}
	for path, body := range files {
		path = filepath.Join(home, path)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	scan, err := Sessions("")
	if err != nil {
		t.Fatal(err)
	}
	if len(scan.Files) != 3 || len(scan.Notes) != 0 {
		t.Fatalf("scan: %+v", scan)
	}
	agents := map[string]int{}
	for _, f := range scan.Files {
		agents[f.Agent]++
	}
	if agents["claude"] != 2 || agents["codex"] != 1 {
		t.Fatalf("agents: %v", agents)
	}
}

func TestClaudeConfigRootAndLongFirstRecord(t *testing.T) {
	home, config := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", config)
	project := filepath.Join(config, "projects", "sample")
	if err := os.MkdirAll(project, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(project, "long.jsonl")
	body := `{"type":"user","message":{"content":"` + strings.Repeat("x", 70*1024) + `"},"sessionId":"long-session"}` + "\n"
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{"", project} {
		scan, err := Sessions(root)
		if err != nil || len(scan.Files) != 1 || scan.Files[0].Agent != "claude" {
			t.Fatalf("root %q: %+v %v", root, scan, err)
		}
	}
}
