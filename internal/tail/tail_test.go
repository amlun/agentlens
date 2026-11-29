package tail

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReaderKeepsPartialLinesAndResetsOnTruncate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.jsonl")
	if err := os.WriteFile(path, []byte("one\ntwo"), 0600); err != nil {
		t.Fatal(err)
	}
	r := New(path)
	got, err := r.Read()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Lines) != 1 || got.Lines[0].Text != "one" || got.Lines[0].Number != 1 {
		t.Fatalf("first read: %#v", got)
	}
	if err := os.WriteFile(path, []byte("one\ntwo\nthree\n"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err = r.Read()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Lines) != 2 || got.Lines[0].Text != "two" || got.Lines[0].Number != 2 || got.Lines[1].Text != "three" || got.Lines[1].Number != 3 {
		t.Fatalf("second read: %#v", got)
	}
	if err := os.WriteFile(path, []byte("new\n"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err = r.Read()
	if err != nil {
		t.Fatal(err)
	}
	if !got.Reset || len(got.Lines) != 1 || got.Lines[0].Text != "new" || got.Lines[0].Number != 1 {
		t.Fatalf("reset read: %#v", got)
	}
}

func TestStreamOffsetsLongRecordsAndPartialAppend(t *testing.T) {
	path := filepath.Join(t.TempDir(), "large.jsonl")
	first := strings.Repeat("x", 200*1024) + "\r\n"
	if err := os.WriteFile(path, []byte(first+"\npartial"), 0600); err != nil {
		t.Fatal(err)
	}
	r := New(path)
	var records []Record
	result, err := r.ReadEach(func(v Record) error { v.Raw = bytes.Clone(v.Raw); records = append(records, v); return nil })
	if err != nil || result.Count != 2 || len(records) != 2 || string(records[0].Raw) != first || records[1].Offset != int64(len(first)) {
		t.Fatalf("stream: %+v %v", result, err)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("-done\n")
	f.Close()
	result, err = r.ReadEach(func(v Record) error {
		if string(v.Raw) != "partial-done\n" || v.Number != 3 || v.Offset != int64(len(first)+1) {
			t.Fatalf("append location: %+v", v)
		}
		return nil
	})
	if err != nil || result.Count != 1 {
		t.Fatalf("append: %+v %v", result, err)
	}
}

func TestStreamBoundsReadVersionAndDetectsReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "records.jsonl")
	os.WriteFile(path, []byte("one\n"), 0600)
	r := New(path)
	got, err := r.ReadEach(func(v Record) error {
		f, e := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		defer f.Close()
		_, e = f.WriteString("two\n")
		return e
	})
	if err != nil || got.Count != 1 {
		t.Fatalf("read escaped observed size: %+v %v", got, err)
	}
	next, err := r.Read()
	if err != nil || len(next.Lines) != 1 || next.Lines[0].Text != "two" {
		t.Fatalf("appended bytes lost: %+v %v", next, err)
	}
	replacement := path + ".new"
	os.WriteFile(replacement, []byte("new\n"), 0600)
	os.Rename(replacement, path)
	got, err = r.ReadEach(func(v Record) error {
		if !v.Reset || v.Offset != 0 || v.Number != 1 {
			t.Fatalf("replacement not reset: %+v", v)
		}
		return nil
	})
	if err != nil || !got.Reset {
		t.Fatalf("replacement: %+v %v", got, err)
	}
}

func TestReaderSkipsBlankLinesWithoutRenumbering(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.jsonl")
	if err := os.WriteFile(path, []byte("one\n\nthree\n"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := New(path).Read()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Lines) != 2 || got.Lines[0].Number != 1 || got.Lines[1].Number != 3 || got.Lines[1].Text != "three" {
		t.Fatalf("lines: %#v", got.Lines)
	}
}
