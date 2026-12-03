package discover

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultDiscoveryIncludesCursorTranscriptsOnly(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	transcript := filepath.Join(home, ".cursor", "projects", "Users-example-work-demo", "agent-transcripts", "cursor-id", "cursor-id.jsonl")
	other := filepath.Join(home, ".cursor", "projects", "Users-example-work-demo", "debug", "trace.jsonl")
	textTranscript := filepath.Join(home, ".cursor", "projects", "Users-example-work-demo", "agent-transcripts", "legacy.txt")
	for path, body := range map[string]string{
		transcript:     `{"role":"user","conversation_id":"cursor-id","message":{"content":[{"type":"text","text":"<user_query>synthetic prompt</user_query>"}]}}`,
		other:          `{"role":"user","message":{"content":"not a transcript"}}`,
		textTranscript: "user: synthetic transcript",
	} {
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
	if len(scan.Files) != 1 || scan.Files[0].Agent != "cursor" || scan.Files[0].Path != transcript {
		t.Fatalf("Cursor scan: %+v", scan)
	}
}
