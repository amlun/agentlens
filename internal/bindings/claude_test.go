package bindings

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/adapter"
	"github.com/amlun/agentlens/internal/analyze"
	"github.com/amlun/agentlens/internal/store"
	"github.com/amlun/agentlens/internal/tail"
)

func TestClaudeWatcherSelectsFirstCompleteRecord(t *testing.T) {
	for _, tc := range []struct {
		name, initial string
		reset         bool
	}{
		{name: "empty"},
		{name: "partial", initial: `{"type":"user","sessionId":"s",`},
		{name: "empty reset", initial: `{"type":"user","sessionId":"old","uuid":"old","message":{"content":"Previous request"}}` + "\n", reset: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := t.TempDir() + "/session.jsonl"
			if err := os.WriteFile(path, []byte(tc.initial), 0600); err != nil {
				t.Fatal(err)
			}
			parser, err := adapter.NewStreamParser(path)
			if err != nil {
				t.Fatal(err)
			}
			reader := tail.New(path)
			if _, err := readAndFeed(reader, &parser); err != nil {
				t.Fatal(err)
			}
			initial := tc.initial
			if tc.reset {
				if err := os.WriteFile(path, nil, 0600); err != nil {
					t.Fatal(err)
				}
				if result, err := readAndFeed(reader, &parser); err != nil || !result.Reset {
					t.Fatalf("empty reset: %+v %v", result, err)
				}
				initial = ""
			}
			row := `{"type":"user","sessionId":"s","uuid":"u","message":{"content":"Test"}}` + "\n"
			f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
			if err != nil {
				t.Fatal(err)
			}
			_, err = f.WriteString(row[len(initial):])
			f.Close()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := readAndFeed(reader, &parser); err != nil {
				t.Fatal(err)
			}
			s, err := parser.Session()
			if err != nil || s.Agent != "claude" || s.ID != "s" || len(s.Turns) != 1 {
				t.Fatalf("first complete Claude record was lost: agent=%q id=%q turns=%d err=%v", s.Agent, s.ID, len(s.Turns), err)
			}
		})
	}
}

func TestClaudeSessionViewPaginationAndEvidence(t *testing.T) {
	path := "../testdata/claude/basic.jsonl"
	s, err := adapter.ParseFile(path)
	if err != nil {
		t.Fatal(err)
	}
	view := sessionView(analyze.Session(s), SessionSummary{})
	if view.Summary.Agent != "claude" || view.Summary.Activity != "ended" || len(view.Turns) != 1 || view.Digest.VerifyPassed != 1 || view.Digest.TotalTools != 4 {
		t.Fatalf("session view: %+v", view)
	}
	seen := map[string]bool{}
	var before uint64
	for {
		page := pageTimeline(s, before, 2)
		for _, e := range page.Events {
			if seen[e.ID] {
				t.Fatalf("repeated event %s", e.ID)
			}
			seen[e.ID] = true
		}
		if !page.HasOlder {
			break
		}
		if page.Oldest == before {
			t.Fatal("pagination made no progress")
		}
		before = page.Oldest
	}
	if len(seen) != len(s.Events) {
		t.Fatalf("lost content blocks while paging: got %d want %d", len(seen), len(s.Events))
	}
	for _, e := range s.Events {
		if e.Tool == nil {
			continue
		}
		raw, err := readEventRaw(path, e)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(raw[e.Source.Line], `"tool_use"`) || !strings.Contains(raw[e.Tool.ResultLine], `"tool_result"`) {
			t.Fatal("tool evidence lost")
		}
	}
}

func TestClaudeWatcherPatchesToolResult(t *testing.T) {
	// StartWatching exercises adapter selection through the real tail reader.
	// A private temporary source and index avoid touching local agent data.
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	pushes := make(chan TimelinePush, 16)
	app := NewAppWithStore(func(name string, data any) {
		if push, ok := data.(TimelinePush); name == "agentlens:timeline" && ok {
			select {
			case pushes <- push:
			default:
			}
		}
	}, st)
	defer app.Close()
	path := t.TempDir() + "/claude.jsonl"
	initial := `{"type":"user","sessionId":"s","uuid":"u","cwd":"/work","message":{"content":"Test"}}` + "\n" + `{"type":"assistant","sessionId":"s","uuid":"a","message":{"id":"m","content":[{"type":"tool_use","id":"c","name":"Bash","input":{"command":"go test ./..."}}],"stop_reason":"tool_use"}}` + "\n"
	if err := os.WriteFile(path, []byte(initial), 0600); err != nil {
		t.Fatal(err)
	}
	page, err := app.StartWatching(path)
	if err != nil {
		t.Fatal(err)
	}
	if page.Session == nil || page.Session.Summary.Agent != "claude" || page.Session.Digest.TotalTools != 1 {
		t.Fatalf("watch page: %+v", page)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(`{"type":"user","sessionId":"s","uuid":"r","message":{"content":[{"type":"tool_result","tool_use_id":"c","is_error":false,"content":"ok sample"}]},"toolUseResult":{"stdout":"ok sample","interrupted":false}}` + "\n")
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.After(3 * time.Second)
	for {
		select {
		case push := <-pushes:
			for _, e := range push.Events {
				if e.Tool != nil && e.Tool.CallID == "c" && e.Tool.State == "succeeded" && e.Tool.ResultLine == 3 {
					return
				}
			}
		case <-deadline:
			t.Fatal("appended Claude tool_result did not update the watched request")
		}
	}
}
