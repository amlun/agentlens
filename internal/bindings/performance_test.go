package bindings

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amlun/agentlens/internal/adapter"
	"github.com/amlun/agentlens/internal/model"
	"github.com/amlun/agentlens/internal/tail"
)

func TestRawEvidenceOffsetIsValidatedAgainstSameLengthRewrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	raw := `{"type":"session_meta","payload":{"session_id":"s"}}` + "\n" + `{"type":"response_item","payload":{"type":"message","role":"user","content":"old"}}` + "\r\n"
	os.WriteFile(path, []byte(raw), 0600)
	s, err := adapter.ParseFile(path)
	if err != nil {
		t.Fatal(err)
	}
	e := s.Events[0]
	if e.Source.Offset == 0 || e.Source.Length == 0 {
		t.Fatal("location not recorded")
	}
	lines, err := readEventRaw(path, e)
	if err != nil || !strings.Contains(lines[2], "old") {
		t.Fatalf("raw: %+v %v", lines, err)
	}
	os.WriteFile(path, []byte(strings.Replace(raw, "old", "new", 1)), 0600)
	if _, err = readEventRaw(path, e); !errors.Is(err, errSourceChanged) {
		t.Fatalf("stale source evidence displayed: %v", err)
	}
}

func TestResultAndContinuationOffsetsMatchRawRecords(t *testing.T) {
	s, err := adapter.ParseFile("../testdata/codex/tool_result_compat.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	e := s.Events[0]
	lines, err := readEventRaw(s.Path, e)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []uint64{2, 3, 4, 5} {
		if lines[line] == "" {
			t.Fatalf("missing evidence at %d", line)
		}
	}
	if e.Tool.ResultSource.Line != 5 || e.Tool.ResultSource.Length == 0 {
		t.Fatalf("completion source not captured: %+v", e.Tool.ResultSource)
	}
}

func TestOutcomeOnlyPatchReusesSignalInputs(t *testing.T) {
	old := model.Event{ID: "a", Type: model.ToolEvent, Tool: &model.ToolOperation{Name: "shell", Input: "rm -rf scratch", Paths: []model.PathTouch{{Path: "scratch", Direction: model.PathDelete}}}}
	next := old
	tool := *old.Tool
	tool.State = model.Succeeded
	tool.Output = "ok"
	next.Tool = &tool
	if eventsNeedSignals([]model.Event{next}, []model.Event{old}) {
		t.Fatal("output-only change recomputes all input signals")
	}
	tool.Input = "rm -rf elsewhere"
	if !eventsNeedSignals([]model.Event{next}, []model.Event{old}) {
		t.Fatal("input mutation failed to invalidate signals")
	}
}

func TestSignalLookupHandlesSharedSequencesAndLegacyEvents(t *testing.T) {
	a := model.Event{ID: "a", Sequence: 3, Type: model.ToolEvent, Tool: &model.ToolOperation{Name: "shell", Input: "pwd"}}
	b := a
	b.ID = "b"
	b.Tool = &model.ToolOperation{Name: "shell", Input: "ls"}
	if eventsNeedSignals([]model.Event{b}, []model.Event{a, b}) {
		t.Fatal("same-sequence sibling was mistaken for an input change")
	}
	b.Sequence = 0
	a.Sequence = 0
	if eventsNeedSignals([]model.Event{b}, []model.Event{a, b}) {
		t.Fatal("legacy ID fallback failed")
	}
	b.Sequence = 4
	if !eventsNeedSignals([]model.Event{b}, []model.Event{a}) {
		t.Fatal("new event failed to invalidate")
	}
}

func BenchmarkOutcomePatchInvalidation(b *testing.B) {
	for _, count := range []int{20000, 100000} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			previous := make([]model.Event, count)
			for i := range previous {
				previous[i] = model.Event{ID: fmt.Sprint(i), Sequence: uint64(i + 1), Type: model.ToolEvent, Tool: &model.ToolOperation{Name: "shell", Input: "pwd"}}
			}
			changed := previous[count/2]
			tool := *changed.Tool
			tool.Output = "done"
			changed.Tool = &tool
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if eventsNeedSignals([]model.Event{changed}, previous) {
					b.Fatal("outcome patch invalidated")
				}
			}
		})
	}
}

func BenchmarkRawEvidenceByOffset(b *testing.B) {
	path := filepath.Join(b.TempDir(), "large.jsonl")
	padding := bytes.Repeat([]byte(" \n"), 50*1024*1024)
	meta := []byte(`{"type":"session_meta","payload":{"session_id":"s"}}` + "\n")
	line := []byte(`{"type":"response_item","payload":{"type":"message","role":"user","content":"target"}}` + "\n")
	f, _ := os.Create(path)
	f.Write(meta)
	f.Write(padding)
	f.Write(line)
	f.Close()
	padding = nil
	p := adapter.NewParser(path)
	p.FeedAt(meta, 1, 0, int64(len(meta)))
	p.FeedAt(line, 50*1024*1024+2, 100*1024*1024+int64(len(meta)), 100*1024*1024+int64(len(meta)+len(line)))
	s, err := p.Session()
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := readEventRaw(path, s.Events[0]); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkStreamingInitialWatch(b *testing.B) {
	path := filepath.Join(b.TempDir(), "session.jsonl")
	f, err := os.Create(path)
	if err != nil {
		b.Fatal(err)
	}
	w := bufio.NewWriterSize(f, 256*1024)
	meta := `{"type":"session_meta","payload":{"session_id":"s"}}` + "\n"
	line := `{"type":"event_msg","payload":{"type":"token_count"},"padding":"` + strings.Repeat("x", 160) + `"}` + "\n"
	w.WriteString(meta)
	size := len(meta)
	for size < 100*1024*1024 {
		w.WriteString(line)
		size += len(line)
	}
	if err := w.Flush(); err != nil {
		b.Fatal(err)
	}
	f.Close()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var parser adapter.StreamParser = adapter.NewParser(path)
		if _, err := readAndFeed(tail.New(path), &parser); err != nil {
			b.Fatal(err)
		}
		if _, err := parser.Session(); err != nil {
			b.Fatal(err)
		}
	}
}
