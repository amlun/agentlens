package session

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/discover"
)

func TestAppendAdvancesLifecycleWithoutRescanningPrefix(t *testing.T) {
	ResetSummaryCache()
	t.Cleanup(ResetSummaryCache)
	root := t.TempDir()
	path := filepath.Join(root, "session.jsonl")
	body := `{"type":"session_meta","payload":{"session_id":"s","cwd":"/repo"}}` + "\n" + `{"type":"event_msg","payload":{"type":"task_started"}}` + "\n" + strings.Repeat(`{"type":"event_msg","payload":{"type":"token_count"}}`+"\n", 12000)
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	list, err := List(root, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if list.Sessions[0].Activity != "started" {
		t.Fatal("initial lifecycle missing")
	}
	waitForBaseline(t, path)
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	f.WriteString(`{"type":"event_msg","payload":{"type":"task_complete"`)
	f.Close()
	list, err = List(root, time.Now())
	if err != nil || list.Sessions[0].Activity != "started" {
		t.Fatalf("partial lifecycle was consumed: %+v %v", list, err)
	}
	waitForBaseline(t, path)
	f, _ = os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	f.WriteString("}}\n")
	f.Close()
	scan, err := discover.Sessions(root)
	if err != nil {
		t.Fatal(err)
	}
	sum, ok := advanceCachedSummary(scan.Files[0], time.Now())
	if !ok || sum.Activity != "ended" {
		t.Fatalf("did not advance cached complete record: %+v %v", sum, ok)
	}
	if err := os.WriteFile(path, []byte(`{"type":"session_meta","payload":{"session_id":"replacement"}}`+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	list, err = List(root, time.Now())
	if err != nil || list.Sessions[0].ID != "replacement" || list.Sessions[0].Activity != "unknown" {
		t.Fatalf("truncated file reused old state: %+v %v", list, err)
	}
}

func TestReplacementWithSameSizeAndMtimeInvalidatesSummary(t *testing.T) {
	ResetSummaryCache()
	t.Cleanup(ResetSummaryCache)
	root := t.TempDir()
	path := filepath.Join(root, "session.jsonl")
	os.WriteFile(path, []byte(`{"type":"session_meta","payload":{"session_id":"old"}}`+"\n"), 0600)
	if _, err := List(root, time.Now()); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(path)
	other := path + ".new"
	os.WriteFile(other, []byte(`{"type":"session_meta","payload":{"session_id":"new"}}`+"\n"), 0600)
	os.Chtimes(other, info.ModTime(), info.ModTime())
	os.Rename(other, path)
	list, err := List(root, time.Now())
	if err != nil || list.Sessions[0].ID != "new" {
		t.Fatalf("file identity ignored: %+v %v", list, err)
	}
}

func TestInPlaceRewriteAndGrowthDoesNotReuseStaleLifecycle(t *testing.T) {
	ResetSummaryCache()
	defer ResetSummaryCache()
	path := filepath.Join(t.TempDir(), "session.jsonl")
	marker := func(s string) string {
		line := `{"type":"event_msg","payload":{"type":"` + s + `"}}`
		return line + strings.Repeat(" ", 100-len(line)) + "\n"
	}
	filler := `{"type":"event_msg","payload":{"type":"token_count"}}` + "\n"
	prefix := `{"type":"session_meta","payload":{"session_id":"s"}}` + "\n" + strings.Repeat(filler, 200)
	suffix := strings.Repeat(filler, 200)
	if err := os.WriteFile(path, []byte(prefix+marker("task_complete")+suffix), 0600); err != nil {
		t.Fatal(err)
	}
	first, err := List(filepath.Dir(path), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if first.Sessions[0].Activity != "ended" {
		t.Fatal("fixture not ended")
	}
	waitForBaseline(t, path)
	// Keep inode, header and old boundary unchanged; rewrite only the middle.
	if err := os.WriteFile(path, []byte(prefix+marker("task_started")+suffix+filler), 0600); err != nil {
		t.Fatal(err)
	}
	cached, err := List(filepath.Dir(path), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	ResetSummaryCache()
	cold, err := List(filepath.Dir(path), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if cached.Sessions[0].Activity != "started" || cached.Sessions[0].Activity != cold.Sessions[0].Activity {
		t.Fatalf("rewrite reused stale lifecycle: cached=%s cold=%s", cached.Sessions[0].Activity, cold.Sessions[0].Activity)
	}
}

func BenchmarkLifecycleAppend(b *testing.B) {
	for _, mb := range []int{10, 100} {
		b.Run(fmt.Sprintf("%dMB", mb), func(b *testing.B) {
			root := b.TempDir()
			path := filepath.Join(root, "session.jsonl")
			f, err := os.Create(path)
			if err != nil {
				b.Fatal(err)
			}
			w := bufio.NewWriterSize(f, 256*1024)
			head := `{"type":"session_meta","payload":{"session_id":"s","cwd":"/repo"}}` + "\n" + `{"type":"response_item","payload":{"type":"message","role":"user","content":"profile"}}` + "\n" + `{"type":"event_msg","payload":{"type":"task_started"}}` + "\n"
			w.WriteString(head)
			written := len(head)
			line := `{"type":"event_msg","payload":{"type":"token_count"}}` + "\n"
			for written < mb*1024*1024 {
				w.WriteString(line)
				written += len(line)
			}
			if err := w.Flush(); err != nil {
				b.Fatal(err)
			}
			f.Close()
			ResetSummaryCache()
			b.Cleanup(ResetSummaryCache)
			if _, err := List(root, time.Now()); err != nil {
				b.Fatal(err)
			}
			waitForBaseline(b, path)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
				if err != nil {
					b.Fatal(err)
				}
				_, err = f.WriteString(line)
				f.Close()
				if err != nil {
					b.Fatal(err)
				}
				if _, err := List(root, time.Now()); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
