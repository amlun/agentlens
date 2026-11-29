package perf

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/adapter"
	"github.com/amlun/agentlens/internal/analyze"
	"github.com/amlun/agentlens/internal/model"
	"github.com/amlun/agentlens/internal/session"
	"github.com/amlun/agentlens/internal/store"
)

// These benchmarks measure the two hot paths called out for large logs:
// opening one session, repeating a watch tick after the first correlation,
// and listing session files. List times the cached poll; ListLarge forgets
// the cache so it still measures a cold head/tail scan.
//
// Default sizes stay small so a normal -bench run finishes quickly.
// Larger samples:
//
//	AGENTLENS_BENCH_MB=100,1000 go test ./internal/perf -bench=BenchmarkOpen -benchtime=1x -benchmem
//	AGENTLENS_BENCH_FILES=200,800 go test ./internal/perf -bench=BenchmarkList -benchtime=1x -benchmem

func TestBenchSmoke(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "session.jsonl")
	if err := writeSession(path, 64*1024, ignoredLine); err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.ParseFile(path); err != nil {
		t.Fatal(err)
	}
}

func BenchmarkOpen(b *testing.B) {
	for _, mb := range benchMegabytes() {
		b.Run(fmt.Sprintf("%dMB", mb), func(b *testing.B) {
			path := filepath.Join(b.TempDir(), "session.jsonl")
			if err := writeSession(path, int64(mb)<<20, ignoredLine); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.SetBytes(int64(mb) << 20)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := adapter.ParseFile(path); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkWatchTick is the cost of correlating events already in memory and
// recomputing signals. It uses ordinary user messages, so it does not cover
// tool pairing, digest, rule evaluation, or the SQLite write. Those are
// BenchmarkIndexTick. Neither benchmark re-reads the file.
func BenchmarkWatchTick(b *testing.B) {
	for _, mb := range benchMegabytes() {
		b.Run(fmt.Sprintf("%dMB", mb), func(b *testing.B) {
			path := filepath.Join(b.TempDir(), "session.jsonl")
			if err := writeUniqueMessages(path, int64(mb)<<20); err != nil {
				b.Fatal(err)
			}
			parser := adapter.NewParser(path)
			if err := feedFile(parser, path); err != nil {
				b.Fatal(err)
			}
			if _, err := parser.Session(); err != nil {
				b.Fatal(err)
			}
			info, err := os.Stat(path)
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.SetBytes(info.Size())
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				view, err := parser.Session()
				if err != nil {
					b.Fatal(err)
				}
				_ = analyze.Session(view)
			}
		})
	}
}

// BenchmarkIndexTick times the quiet-window index of a session made of tool
// calls: digest, guardrail evaluation, and one SQLite write. The log is parsed
// before the timer starts.
func BenchmarkIndexTick(b *testing.B) {
	for _, mb := range benchMegabytes() {
		b.Run(fmt.Sprintf("%dMB", mb), func(b *testing.B) {
			root := b.TempDir()
			path := filepath.Join(root, "session.jsonl")
			if err := writeToolCalls(path, int64(mb)<<20); err != nil {
				b.Fatal(err)
			}
			loaded, err := adapter.ParseFile(path)
			if err != nil {
				b.Fatal(err)
			}
			loaded = analyze.Session(loaded)
			info, err := os.Stat(path)
			if err != nil {
				b.Fatal(err)
			}
			st, err := store.Open(filepath.Join(root, "index.db"))
			if err != nil {
				b.Fatal(err)
			}
			defer st.Close()
			sum := session.Summary{
				ID: loaded.ID, Agent: loaded.Agent, Path: path, CWD: loaded.CWD,
				Size: info.Size(), UpdatedAt: info.ModTime(), Activity: "started",
			}
			b.ReportAllocs()
			b.SetBytes(info.Size())
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, _, err := st.IndexOne(loaded, sum); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkPairResult times one more tool result after a history of calls.
// Pairing that result copies the published event slice so the previous
// snapshot stays stable. AGENTLENS_BENCH_CALLS sets how many calls are
// already in memory (default 20000).
func BenchmarkPairResult(b *testing.B) {
	for _, n := range benchInts("AGENTLENS_BENCH_CALLS", []int{20000}) {
		b.Run(fmt.Sprintf("%dcalls", n), func(b *testing.B) {
			parser := adapter.NewParser("bench.jsonl")
			if _, err := parser.Feed([]byte(metaLine), 1); err != nil {
				b.Fatal(err)
			}
			for i := 0; i < n; i++ {
				line := fmt.Sprintf("{\"timestamp\":\"2026-11-13T00:00:02Z\",\"type\":\"response_item\",\"payload\":{\"type\":\"function_call\",\"name\":\"shell\",\"call_id\":\"c%d\",\"arguments\":\"{\\\"command\\\":\\\"pwd %d\\\"}\"}}", i, i)
				if _, err := parser.Feed([]byte(line), uint64(i+2)); err != nil {
					b.Fatal(err)
				}
			}
			if _, err := parser.Session(); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				call := n + i
				lineNo := uint64(n + 2 + i*2)
				callLine := fmt.Sprintf("{\"timestamp\":\"2026-11-13T00:00:02Z\",\"type\":\"response_item\",\"payload\":{\"type\":\"function_call\",\"name\":\"shell\",\"call_id\":\"n%d\",\"arguments\":\"{\\\"command\\\":\\\"pwd %d\\\"}\"}}", call, call)
				resultLine := fmt.Sprintf("{\"timestamp\":\"2026-11-13T00:00:03Z\",\"type\":\"response_item\",\"payload\":{\"type\":\"function_call_output\",\"call_id\":\"n%d\",\"output\":\"ok\"}}", call)
				if _, err := parser.Feed([]byte(callLine), lineNo); err != nil {
					b.Fatal(err)
				}
				if _, err := parser.Feed([]byte(resultLine), lineNo+1); err != nil {
					b.Fatal(err)
				}
				if _, err := parser.Session(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkListLarge times one file whose lifecycle marker is only at the
// start, so List has to scan everything before the tail.
func BenchmarkListLarge(b *testing.B) {
	for _, mb := range benchMegabytes() {
		b.Run(fmt.Sprintf("%dMB", mb), func(b *testing.B) {
			root := b.TempDir()
			path := filepath.Join(root, "session.jsonl")
			if err := writeSession(path, int64(mb)<<20, ignoredLine); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.SetBytes(int64(mb) << 20)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				session.ResetSummaryCache()
				if _, err := session.List(root, time.Now()); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkList(b *testing.B) {
	for _, n := range benchFiles() {
		b.Run(fmt.Sprintf("%dfiles", n), func(b *testing.B) {
			root := b.TempDir()
			for i := 0; i < n; i++ {
				path := filepath.Join(root, fmt.Sprintf("session-%04d.jsonl", i))
				if err := writeSession(path, 8*1024, ignoredLine); err != nil {
					b.Fatal(err)
				}
			}
			if _, err := session.List(root, time.Now()); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := session.List(root, time.Now()); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

const (
	metaLine = `{"timestamp":"2026-11-13T00:00:00Z","type":"session_meta","payload":{"session_id":"bench","cwd":"/tmp/bench","cli_version":"0.0.0"}}` + "\n"
	// token_count is recognized and ignored, so the open benchmark measures
	// JSON scanning without retaining an event per line.
	ignoredLine = `{"timestamp":"2026-11-13T00:00:01Z","type":"event_msg","payload":{"type":"token_count"}}` + "\n"
	taskStarted = `{"timestamp":"2026-11-13T00:00:03Z","type":"event_msg","payload":{"type":"task_started"}}` + "\n"
)

func writeSession(path string, size int64, repeated string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.WriteString(metaLine); err != nil {
		return err
	}
	if _, err := f.WriteString(taskStarted); err != nil {
		return err
	}
	written := int64(len(metaLine) + len(taskStarted))
	line := []byte(repeated)
	for written < size {
		if _, err := f.Write(line); err != nil {
			return err
		}
		written += int64(len(line))
	}
	return nil
}

func writeToolCalls(path string, size int64) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.WriteString(metaLine + taskStarted); err != nil {
		return err
	}
	written := int64(len(metaLine) + len(taskStarted))
	n := 0
	for written < size {
		line := fmt.Sprintf("{\"timestamp\":\"2026-11-13T00:00:02Z\",\"type\":\"response_item\",\"payload\":{\"type\":\"function_call\",\"name\":\"shell\",\"call_id\":\"c%d\",\"arguments\":\"{\\\"command\\\":\\\"pwd %d\\\"}\"}}\n", n, n)
		n++
		if _, err := f.WriteString(line); err != nil {
			return err
		}
		written += int64(len(line))
	}
	return nil
}

func writeUniqueMessages(path string, size int64) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.WriteString(metaLine + taskStarted); err != nil {
		return err
	}
	written := int64(len(metaLine) + len(taskStarted))
	n := 0
	for written < size {
		line := fmt.Sprintf("{\"timestamp\":\"2026-11-13T00:00:02Z\",\"type\":\"response_item\",\"payload\":{\"type\":\"message\",\"role\":\"user\",\"content\":\"ping-%d\"}}\n", n)
		n++
		if _, err := f.WriteString(line); err != nil {
			return err
		}
		written += int64(len(line))
	}
	return nil
}

func feedFile(parser *adapter.Parser, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	buf := make([]byte, 64*1024)
	var pending []byte
	lineNo := uint64(0)
	for {
		n, readErr := f.Read(buf)
		pending = append(pending, buf[:n]...)
		for {
			i := indexByte(pending, '\n')
			if i < 0 {
				break
			}
			lineNo++
			if _, err := parser.Feed(pending[:i], lineNo); err != nil {
				return err
			}
			pending = pending[i+1:]
		}
		if readErr != nil {
			if len(pending) > 0 {
				lineNo++
				_, err := parser.Feed(pending, lineNo)
				return err
			}
			return nil
		}
	}
}

// BenchmarkOpenDuringColdSync times an interactive index while a cold sync is
// blocked parsing a later file. The wait should be a single commit, not the
// rest of the batch.
func BenchmarkOpenDuringColdSync(b *testing.B) {
	s, err := store.Open(filepath.Join(b.TempDir(), "index.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	first := session.Summary{Path: "/logs/first.jsonl", ID: "first", Agent: "codex", Size: 1, UpdatedAt: time.Now()}
	blocked := session.Summary{Path: "/logs/blocked.jsonl", ID: "blocked", Agent: "codex", Size: 2, UpdatedAt: time.Now()}
	open := func(path string) (model.Session, error) {
		return model.Session{Path: path, Agent: "codex", ID: path}, nil
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		if err := s.Clear(); err != nil {
			b.Fatal(err)
		}
		started := make(chan struct{})
		release := make(chan struct{})
		done := make(chan struct{})
		go func() {
			_, _ = s.SyncSessions([]session.Summary{first, blocked}, func(path string) (model.Session, error) {
				if path == blocked.Path {
					close(started)
					<-release
				}
				return open(path)
			})
			close(done)
		}()
		<-started
		b.StartTimer()
		if _, _, err := s.IndexOne(model.Session{Path: first.Path, Agent: "codex", ID: "first"}, first); err != nil {
			b.Fatal(err)
		}
		b.StopTimer()
		close(release)
		<-done
	}
}

// BenchmarkAppendGC reports allocation and GC while tool results keep arriving.
func BenchmarkAppendGC(b *testing.B) {
	n := benchInts("AGENTLENS_BENCH_CALLS", []int{2000})[0]
	parser := adapter.NewParser("bench.jsonl")
	if _, err := parser.Feed([]byte(metaLine), 1); err != nil {
		b.Fatal(err)
	}
	for i := 0; i < n; i++ {
		line := fmt.Sprintf("{\"timestamp\":\"2026-11-13T00:00:02Z\",\"type\":\"response_item\",\"payload\":{\"type\":\"function_call\",\"name\":\"shell\",\"call_id\":\"c%d\",\"arguments\":\"{\\\"command\\\":\\\"pwd %d\\\"}\"}}", i, i)
		if _, err := parser.Feed([]byte(line), uint64(i+2)); err != nil {
			b.Fatal(err)
		}
	}
	if _, err := parser.Session(); err != nil {
		b.Fatal(err)
	}
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		id := n + i
		call := fmt.Sprintf("{\"timestamp\":\"2026-11-13T00:00:02Z\",\"type\":\"response_item\",\"payload\":{\"type\":\"function_call\",\"name\":\"shell\",\"call_id\":\"n%d\",\"arguments\":\"{\\\"command\\\":\\\"pwd %d\\\"}\"}}", id, id)
		result := fmt.Sprintf("{\"timestamp\":\"2026-11-13T00:00:03Z\",\"type\":\"response_item\",\"payload\":{\"type\":\"function_call_output\",\"call_id\":\"n%d\",\"output\":\"ok\"}}", id)
		if _, err := parser.Feed([]byte(call), uint64(n+2+i*2)); err != nil {
			b.Fatal(err)
		}
		if _, err := parser.Feed([]byte(result), uint64(n+3+i*2)); err != nil {
			b.Fatal(err)
		}
		if _, err := parser.Session(); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	runtime.GC()
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	b.ReportMetric(float64(after.TotalAlloc-before.TotalAlloc)/float64(b.N), "B/op-total")
	b.ReportMetric(float64(after.NumGC-before.NumGC), "gc")
	b.ReportMetric(float64(after.HeapAlloc), "B/heap")
}

func indexByte(b []byte, c byte) int {
	for i, v := range b {
		if v == c {
			return i
		}
	}
	return -1
}

func benchMegabytes() []int {
	return benchInts("AGENTLENS_BENCH_MB", []int{8})
}

func benchFiles() []int {
	return benchInts("AGENTLENS_BENCH_FILES", []int{40})
}

func benchInts(env string, fallback []int) []int {
	raw := strings.TrimSpace(os.Getenv(env))
	if raw == "" {
		return fallback
	}
	var out []int
	for _, part := range strings.Split(raw, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || n <= 0 {
			continue
		}
		out = append(out, n)
	}
	if len(out) == 0 {
		return fallback
	}
	return out
}
