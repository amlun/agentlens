package bindings

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/store"
)

// BenchmarkToolResultPush times a new tool result from the log append to the
// timeline event the UI receives. The index commit is not on this path.
func BenchmarkToolResultPush(b *testing.B) {
	prevInterval := watchInterval
	watchInterval = 15 * time.Millisecond
	b.Cleanup(func() { watchInterval = prevInterval })

	dir := b.TempDir()
	path := filepath.Join(dir, "session.jsonl")
	meta := "{\"timestamp\":\"2026-11-13T00:00:00Z\",\"type\":\"session_meta\",\"payload\":{\"session_id\":\"bench\",\"cwd\":\"/tmp/bench\",\"cli_version\":\"0.0.0\"}}\n"
	if err := os.WriteFile(path, []byte(meta), 0o644); err != nil {
		b.Fatal(err)
	}
	const calls = 2000
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		b.Fatal(err)
	}
	for i := 0; i < calls; i++ {
		if _, err := fmt.Fprintf(f, "{\"timestamp\":\"2026-11-13T00:00:02Z\",\"type\":\"response_item\",\"payload\":{\"type\":\"function_call\",\"name\":\"shell\",\"call_id\":\"c%d\",\"arguments\":\"{\\\"command\\\":\\\"pwd %d\\\"}\"}}\n", i, i); err != nil {
			b.Fatal(err)
		}
	}
	f.Close()

	pushed := make(chan string, 8)
	st, err := store.Open(filepath.Join(dir, "index.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer st.Close()
	app := NewAppWithStore(func(name string, data any) {
		if name != "agentlens:timeline" {
			return
		}
		push, ok := data.(TimelinePush)
		if !ok {
			return
		}
		for _, event := range push.Events {
			if event.Tool != nil && event.Tool.CallID != "" && event.Tool.Output == "ok" {
				select {
				case pushed <- event.Tool.CallID:
				default:
				}
			}
		}
	}, st)
	defer app.Close()
	if _, err := app.StartWatching(path); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		id := fmt.Sprintf("n%d", i)
		for {
			select {
			case <-pushed:
			default:
				goto drained
			}
		}
	drained:
		out, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
		if _, err := fmt.Fprintf(out, "{\"timestamp\":\"2026-11-13T00:00:02Z\",\"type\":\"response_item\",\"payload\":{\"type\":\"function_call\",\"name\":\"shell\",\"call_id\":%q,\"arguments\":\"{\\\"command\\\":\\\"pwd %s\\\"}\"}}\n", id, id); err != nil {
			b.Fatal(err)
		}
		if _, err := fmt.Fprintf(out, "{\"timestamp\":\"2026-11-13T00:00:04Z\",\"type\":\"response_item\",\"payload\":{\"type\":\"function_call_output\",\"call_id\":%q,\"output\":\"ok\"}}\n", id); err != nil {
			b.Fatal(err)
		}
		out.Close()
		deadline := time.After(2 * time.Second)
		for {
			select {
			case got := <-pushed:
				if got == id {
					goto paired
				}
			case <-deadline:
				b.Fatalf("paired result for %s did not arrive", id)
			}
		}
	paired:
	}
}
