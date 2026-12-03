package adapter

import (
	"fmt"
	"strings"
	"testing"

	"github.com/amlun/agentlens/internal/model"
)

func TestCodexPrefixRecoveryStillWorksWithMultipleAdapters(t *testing.T) {
	for _, prefix := range []string{"not json", `{"type":"future_metadata"}`, ""} {
		s, err := Parse(strings.NewReader(prefix+"\n"+`{"type":"session_meta","payload":{"id":"s"}}`+"\n"), "source.jsonl")
		if err != nil || s.Agent != "codex" || s.ID != "s" {
			t.Fatalf("prefix %q: %+v %v", prefix, s, err)
		}
	}
}

type testSource struct {
	name    string
	matches bool
	parser  StreamParser
}

func (s testSource) Name() string                  { return s.name }
func (s testSource) Match(string, []byte) bool     { return s.matches }
func (s testSource) NewParser(string) StreamParser { return s.parser }

func TestRegistrySelectsParserAndRequiresUnambiguousFormat(t *testing.T) {
	a, b := NewParser("a"), NewParser("b")
	got, err := selectParser("source", []byte("record"), []SourceAdapter{testSource{"a", false, a}, testSource{"b", true, b}})
	if err != nil || got != b {
		t.Fatalf("wrong adapter selected: %v %v", got, err)
	}
	if _, err := selectParser("source", nil, []SourceAdapter{testSource{"a", false, a}, testSource{"b", false, b}}); err == nil {
		t.Fatal("unrecognized format silently routed to an arbitrary adapter")
	}
}

func TestRegistryUsesAFormatSpecificParser(t *testing.T) {
	cases := []struct {
		name string
		path string
		line string
		want string
	}{
		{"codex", "session.jsonl", `{"type":"session_meta"}`, "*adapter.CodexParser"},
		{"claude", "claude.jsonl", `{"sessionId":"s","type":"user","message":{"content":"hello"}}`, "*adapter.ClaudeParser"},
		{"cursor", "/home/example/.cursor/projects/demo/agent-transcripts/s.jsonl", `{"role":"user","message":{"content":"hello"}}`, "*adapter.CursorParser"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			parser, err := ParserFor(tc.path, []byte(tc.line))
			if err != nil {
				t.Fatal(err)
			}
			got := fmt.Sprintf("%T", parser)
			if got != tc.want {
				t.Fatalf("parser=%s want %s", got, tc.want)
			}
		})
	}
}

func TestRegistryDoesNotRouteCursorSessionRecordsToClaude(t *testing.T) {
	line := []byte(`{"sessionId":"cursor-session","role":"assistant","message":{"content":"hello"}}`)
	parser, err := ParserFor("session.jsonl", line)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := parser.(*CursorParser); !ok {
		t.Fatalf("parser=%T want *adapter.CursorParser", parser)
	}
}

func TestClaudeMatcherRequiresClaudeRecordShape(t *testing.T) {
	adapter := ClaudeAdapter{}
	if adapter.Match("session.jsonl", []byte(`{"sessionId":"cursor-session","role":"assistant","message":{"content":"hello"}}`)) {
		t.Fatal("Claude matcher claimed a Cursor-style record")
	}
	if !adapter.Match("session.jsonl", []byte(`{"sessionId":"claude-session","type":"assistant","message":{"content":"hello"}}`)) {
		t.Fatal("Claude matcher rejected a Claude assistant record")
	}
}

func TestStreamParserDeltaIncludesChangesToEarlierRequests(t *testing.T) {
	p, err := ParserFor("source.jsonl", []byte(`{"type":"session_meta"}`))
	if err != nil {
		t.Fatal(err)
	}
	for i, line := range []string{
		`{"type":"session_meta","payload":{"id":"s"}}`,
		`{"type":"response_item","payload":{"type":"function_call","call_id":"c","name":"shell","arguments":"go test ./..."}}`,
	} {
		if _, err := p.Feed([]byte(line), uint64(i+1)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.Session(); err != nil {
		t.Fatal(err)
	}
	first := p.TakeChanges()
	if len(first) != 1 || first[0].ProjectionKind != model.ProjectionRequest {
		t.Fatalf("request projection missing: %+v", first)
	}
	if _, err := p.Feed([]byte(`{"type":"response_item","payload":{"type":"function_call_output","call_id":"c","output":"exit_code: 0"}}`), 3); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Session(); err != nil {
		t.Fatal(err)
	}
	changes := p.TakeChanges()
	if len(changes) != 1 || changes[0].ID != first[0].ID || changes[0].Tool.ResultLine != 3 {
		t.Fatalf("incremental patch not exposed by interface: %+v", changes)
	}
}

func TestPairedResultKeepsRequestContextSnapshot(t *testing.T) {
	p := NewParser("source.jsonl")
	lines := []string{
		`{"type":"session_meta","payload":{"id":"s","cwd":"/work"}}`,
		`{"type":"turn_context","payload":{"turn_id":"t","cwd":"/work/a"}}`,
		`{"type":"response_item","payload":{"type":"function_call","call_id":"c","name":"Write","arguments":"{\"path\":\"main.go\"}"}}`,
		`{"type":"turn_context","payload":{"turn_id":"t","cwd":"/work/b"}}`,
		`{"type":"response_item","payload":{"type":"function_call_output","call_id":"c","output":"exit_code: 0"}}`,
	}
	var earlier model.Session
	for i, line := range lines {
		if _, err := p.Feed([]byte(line), uint64(i+1)); err != nil {
			t.Fatal(err)
		}
		if i == 2 {
			var err error
			earlier, err = p.Session()
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	s, err := p.Session()
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Events) != 1 || s.Events[0].Tool.ResultLine != 5 || s.Events[0].Context.CWD != "/work/a" || earlier.Events[0].Context.CWD != "/work/a" {
		t.Fatalf("result update changed the call's historical context: %+v", s.Events)
	}
	ref := model.NewPathResolver(s).Resolve(s.Events[0], model.PathTouch{Path: "main.go"})
	if ref.ResolvedPath != "/work/a/main.go" {
		t.Fatalf("request rebound to result-time context: %+v", ref)
	}
}

func TestPublishedTurnMetadataRemainsImmutable(t *testing.T) {
	p := NewParser("snapshot.jsonl")
	lines := []string{`{"type":"session_meta","payload":{"session_id":"s"}}`, `{"type":"turn_context","payload":{"turn_id":"t","cwd":"/before"}}`}
	for i, line := range lines {
		if _, err := p.Feed([]byte(line), uint64(i+1)); err != nil {
			t.Fatal(err)
		}
	}
	before, err := p.Session()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Feed([]byte(`{"type":"turn_context","payload":{"turn_id":"t","cwd":"/after"}}`), 3); err != nil {
		t.Fatal(err)
	}
	after, err := p.Session()
	if err != nil {
		t.Fatal(err)
	}
	if before.Turns[0].CWD != "/before" || after.Turns[0].CWD != "/after" {
		t.Fatalf("published context changed in place: %+v %+v", before.Turns, after.Turns)
	}
}
