package nativeui

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteReportFileCreatesAndReplacesPrivateFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "report.md")
	for _, content := range []string{"synthetic first report", "synthetic replacement"} {
		if err := writeReportFile(path, []byte(content)); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(path)
		if err != nil || string(got) != content {
			t.Fatalf("saved report differs: %q, %v", got, err)
		}
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("saved report must be private: %v", err)
		}
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 1 || entries[0].Name() != "report.md" {
			t.Fatalf("save left temporary files: %v, %v", entries, err)
		}
	}
}

func TestWriteReportFileRenameFailurePreservesDestination(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "report.md")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(path, "synthetic-existing-file")
	if err := os.WriteFile(marker, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeReportFile(path, []byte("synthetic replacement")); err == nil {
		t.Fatal("saving over a directory must fail")
	}
	got, err := os.ReadFile(marker)
	if err != nil || string(got) != "keep" {
		t.Fatalf("failed save changed the destination: %q, %v", got, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "report.md" {
		t.Fatalf("failed save left temporary files: %v, %v", entries, err)
	}
}
