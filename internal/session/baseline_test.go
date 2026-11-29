package session

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/discover"
)

func waitForBaseline(t testing.TB, path string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		summaryCache.Lock()
		entry, ok := summaryCache.entries[path]
		summaryCache.Unlock()
		if ok && entry.prefixReady {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("background summary baseline did not become ready")
}

func TestMissingBaselineFallsBackToFreshLifecycle(t *testing.T) {
	ResetSummaryCache()
	defer ResetSummaryCache()
	path := filepath.Join(t.TempDir(), "session.jsonl")
	old := `{"type":"session_meta","payload":{"session_id":"s"}}` + "\n" + `{"type":"event_msg","payload":{"type":"task_started"}}` + "\n"
	if err := os.WriteFile(path, []byte(old), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	// A cold result whose background hash has not run yet.
	summaryCache.Lock()
	summaryCache.ticket++
	summaryCache.entries = map[string]summaryCacheEntry{path: {size: info.Size(), mtime: info.ModTime().UnixNano(), info: info, ticket: summaryCache.ticket, summary: Summary{Path: path, ID: "s", Activity: "started", Size: info.Size(), UpdatedAt: info.ModTime()}}}
	summaryCache.Unlock()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(`{"type":"event_msg","payload":{"type":"task_complete"}}` + "\n")
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	scan, err := discover.Sessions(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := advanceCachedSummary(scan.Files[0], time.Now()); ok {
		t.Fatal("unbuilt digest was used as append evidence")
	}
	list, err := List(filepath.Dir(path), time.Now())
	if err != nil || len(list.Sessions) != 1 || list.Sessions[0].Activity != "ended" {
		t.Fatalf("fallback reused stale lifecycle: %+v %v", list, err)
	}
}

func TestBaselinePublicationRejectsSupersededResetAndDeletedEntries(t *testing.T) {
	ResetSummaryCache()
	defer ResetSummaryCache()
	path := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(path, []byte("record\n"), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := Summary{Path: path, Size: info.Size(), UpdatedAt: info.ModTime(), Activity: "started"}
	storeCachedSummary(sum, info)
	summaryCache.Lock()
	entry := summaryCache.entries[path]
	gen := summaryCache.generation
	summaryCache.Unlock()
	job := baselineJob{path: path, size: info.Size(), info: info, generation: gen, ticket: entry.ticket}
	// A newer cached result may have identical filesystem metadata but a new
	// summary. Tickets, not just size/mtime, protect its publication.
	sum.Activity = "ended"
	storeCachedSummary(sum, info)
	if publishBaseline(job, 7, [32]byte{1}) {
		t.Fatal("old job published over a newer summary")
	}
	ResetSummaryCache()
	storeCachedSummary(sum, info)
	if publishBaseline(job, 7, [32]byte{1}) {
		t.Fatal("old generation published after reset")
	}
	summaryCache.Lock()
	entry = summaryCache.entries[path]
	gen = summaryCache.generation
	summaryCache.Unlock()
	job = baselineJob{path: path, size: info.Size(), info: info, generation: gen, ticket: entry.ticket}
	pruneSummaryCache(filepath.Dir(path), map[string]struct{}{})
	if publishBaseline(job, 7, [32]byte{1}) {
		t.Fatal("removed cache entry was resurrected")
	}
}

func TestBaselineRejectsAtomicReplacementAndCancelsBufferedReads(t *testing.T) {
	ResetSummaryCache()
	defer ResetSummaryCache()
	path := filepath.Join(t.TempDir(), "session.jsonl")
	os.WriteFile(path, []byte("before\n"), 0600)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	storeCachedSummary(Summary{Path: path, Size: info.Size(), UpdatedAt: info.ModTime()}, info)
	summaryCache.Lock()
	entry := summaryCache.entries[path]
	gen := summaryCache.generation
	summaryCache.Unlock()
	job := baselineJob{path: path, size: info.Size(), info: info, generation: gen, ticket: entry.ticket}
	other := path + ".new"
	os.WriteFile(other, []byte("after!\n"), 0600)
	os.Chtimes(other, info.ModTime(), info.ModTime())
	if err := os.Rename(other, path); err != nil {
		t.Fatal(err)
	}
	if publishBaseline(job, 7, [32]byte{1}) {
		t.Fatal("baseline for replaced file published")
	}
	reader := baselineReader{reader: bytes.NewReader([]byte("data")), valid: func() bool { return false }}
	if _, err := reader.Read(make([]byte, 4)); !errors.Is(err, errBaselineCancelled) {
		t.Fatalf("cancelled worker continued I/O: %v", err)
	}
}

func BenchmarkColdListWithTailLifecycle(b *testing.B) {
	root := b.TempDir()
	path := filepath.Join(root, "session.jsonl")
	f, err := os.Create(path)
	if err != nil {
		b.Fatal(err)
	}
	if err = f.Truncate(100 * 1024 * 1024); err != nil {
		b.Fatal(err)
	}
	if _, err = f.WriteAt([]byte(`{"type":"session_meta","payload":{"session_id":"s","cwd":"/repo"}}`+"\n"), 0); err != nil {
		b.Fatal(err)
	}
	end := []byte("\n" + `{"type":"event_msg","payload":{"type":"task_complete"}}` + "\n")
	if _, err = f.WriteAt(end, 100*1024*1024-int64(len(end))); err != nil {
		b.Fatal(err)
	}
	f.Close()
	b.Cleanup(ResetSummaryCache)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ResetSummaryCache()
		list, err := List(root, time.Now())
		if err != nil || len(list.Sessions) != 1 || list.Sessions[0].Activity != "ended" {
			b.Fatalf("cold list: %+v %v", list, err)
		}
	}
}
