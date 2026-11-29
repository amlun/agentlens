package discover

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSessionsReportsMissingAndFindsNestedCodexFiles(t *testing.T) {
	root := t.TempDir()
	missing, err := Sessions(filepath.Join(root, "missing"))
	if err != nil {
		t.Fatal(err)
	}
	if len(missing.Files) != 0 || len(missing.Notes) != 1 || !strings.Contains(missing.Notes[0], "path unavailable") {
		t.Fatalf("missing: %#v", missing)
	}

	fileRoot := filepath.Join(root, "not-a-dir")
	if err := os.WriteFile(fileRoot, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	asFile, err := Sessions(fileRoot)
	if err != nil {
		t.Fatal(err)
	}
	if len(asFile.Notes) != 1 || !strings.Contains(asFile.Notes[0], "not a directory") {
		t.Fatalf("file root: %#v", asFile)
	}

	session := filepath.Join(root, "2026", "11", "13", "rollout.jsonl")
	if err := os.MkdirAll(filepath.Dir(session), 0700); err != nil {
		t.Fatal(err)
	}
	body := "{\"type\":\"session_meta\",\"payload\":{\"session_id\":\"s\"}}\n"
	if err := os.WriteFile(session, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "empty.jsonl"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("ignore"), 0600); err != nil {
		t.Fatal(err)
	}
	found, err := Sessions(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(found.Notes) != 0 || len(found.Files) != 1 || found.Files[0].Agent != "codex" || found.Files[0].Path != session {
		t.Fatalf("found: %#v", found)
	}
}
