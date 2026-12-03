package cli

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type watchStartWriter struct {
	io.Writer
	start func()
}

func (w *watchStartWriter) Write(p []byte) (int, error) {
	if w.start != nil {
		start := w.start
		w.start = nil
		start()
	}
	return w.Writer.Write(p)
}

func TestWatchSelectsClaudeWhenFirstRecordFinishesAfterOpen(t *testing.T) {
	for _, initial := range []string{"", `{"type":"user","sessionId":"s",`} {
		t.Run(initial, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "session.jsonl")
			if err := os.WriteFile(path, []byte(initial), 0600); err != nil {
				t.Fatal(err)
			}
			var out, stderr bytes.Buffer
			writer := &watchStartWriter{Writer: &out, start: func() {
				// watch opens its parser before printing the initial status.
				row := `{"type":"user","sessionId":"s","uuid":"u","message":{"content":"Synthetic watch request"}}` + "\n"
				f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
				if err != nil {
					t.Fatal(err)
				}
				_, err = f.WriteString(row[len(initial):])
				f.Close()
				if err != nil {
					t.Fatal(err)
				}
			}}
			if code := Run([]string{"watch", "--once", path}, writer, &stderr); code != 0 || !strings.Contains(out.String(), "Synthetic watch request") {
				t.Fatalf("watch code=%d stderr=%q stdout=%q", code, stderr.String(), out.String())
			}
		})
	}
}

func TestListSupportsAllSources(t *testing.T) {
	root := t.TempDir()
	for name, body := range map[string]string{
		"codex.jsonl":  `{"type":"session_meta","payload":{"session_id":"codex"}}`,
		"claude.jsonl": `{"type":"user","sessionId":"claude","message":{"content":"Hello"}}`,
		"cursor.jsonl": `{"role":"user","conversation_id":"cursor","message":{"content":"Hello"}}`,
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, source := range []string{"", "codex", "claude", "cursor"} {
		args := []string{"list", "--root", root}
		if source != "" {
			args = append(args, "--source", source)
		}
		var out, stderr bytes.Buffer
		if code := Run(args, &out, &stderr); code != 0 {
			t.Fatalf("source %q: %s", source, stderr.String())
		}
		for _, agent := range []string{"codex", "claude", "cursor"} {
			want := source == "" || source == agent
			if strings.Contains(out.String(), agent+".jsonl") != want {
				t.Fatalf("filter %q: %s", source, out.String())
			}
		}
	}
}
