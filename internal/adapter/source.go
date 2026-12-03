package adapter

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/amlun/agentlens/internal/model"
)

// Bump when canonical decoding or source-to-operation mapping changes.
const ParserVersion = "14"

// StreamParser is the common contract used by the watcher. New agents can
// implement this contract without changing tailing, rendering, or analysis.
type StreamParser interface {
	Feed(line []byte, lineNo uint64) ([]model.Event, error)
	Session() (model.Session, error)
	// TakeChanges includes appended events and patches to earlier tool calls.
	TakeChanges() []model.Event
}

// LocatedParser is optional; other adapters can retain the basic streaming
// contract and fall back to line-based evidence reads.
type LocatedParser interface {
	FeedAt(line []byte, lineNo uint64, offset, end int64) ([]model.Event, error)
}

func FeedAt(parser StreamParser, line []byte, lineNo uint64, offset, end int64) ([]model.Event, error) {
	if located, ok := parser.(LocatedParser); ok {
		return located.FeedAt(line, lineNo, offset, end)
	}
	return parser.Feed(line, lineNo)
}

type SourceAdapter interface {
	Name() string
	Match(path string, firstLine []byte) bool
	NewParser(path string) StreamParser
}

type CodexAdapter struct{}

func (CodexAdapter) Name() string { return "codex" }

func (CodexAdapter) Match(path string, firstLine []byte) bool {
	if strings.Contains(path, "/.codex/sessions/") {
		return true
	}
	var row struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(firstLine, &row) != nil {
		return false
	}
	switch row.Type {
	case "session_meta", "turn_context", "response_item", "event_msg", "token_usage_record", "compacted", "world_state":
		return true
	}
	return false
}

func (CodexAdapter) NewParser(path string) StreamParser { return NewCodexParser(path) }

func Adapters() []SourceAdapter {
	// Cursor and Claude both use JSONL records with message/session fields.
	// Check Cursor first so a Cursor record carrying sessionId cannot be
	// claimed by Claude's broader legacy metadata matcher.
	return []SourceAdapter{CursorAdapter{}, ClaudeAdapter{}, CodexAdapter{}}
}

func selectParser(path string, firstLine []byte, candidates []SourceAdapter) (StreamParser, error) {
	for _, candidate := range candidates {
		if candidate.Match(path, firstLine) {
			return candidate.NewParser(path), nil
		}
	}
	// Codex also supports metadata-free fixtures, empty growing files and
	// recovery after malformed first records. Retain that behavior while it
	// is the sole adapter; multiple adapters must match explicitly.
	if len(candidates) == 1 {
		return candidates[0].NewParser(path), nil
	}
	return nil, fmt.Errorf("unsupported session format: %s", path)
}

// ParserFor selects from bytes already read by the tailer. Resetting a log
// must not open the path again and accidentally select a newer replacement.
func ParserFor(path string, firstLine []byte) (StreamParser, error) {
	parser, err := selectParser(path, firstLine, Adapters())
	if err != nil {
		// Preserve the pre-registry Codex recovery behavior for empty files,
		// malformed prefixes and metadata-free logs. Discovery still requires
		// a positive format match, so unrelated JSONL files aren't listed.
		return NewCodexParser(path), nil
	}
	return parser, nil
}

// NewStreamParser is the common file-backed entry point for CLI and desktop.
func NewStreamParser(path string) (StreamParser, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	line, err := bufio.NewReader(f).ReadBytes('\n')
	if err != nil && err != io.EOF {
		return nil, err
	}
	return ParserFor(path, line)
}
