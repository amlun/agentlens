package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestListReportsUnavailableAndFindsSessions(t *testing.T) {
	root := t.TempDir()
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"list", "--root", filepath.Join(root, "missing")}, &stdout, &stderr); code != 0 {
		t.Fatalf("code %d stderr %s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "path unavailable") || !strings.Contains(stdout.String(), "No supported session files found.") {
		t.Fatalf("stdout %q stderr %q", stdout.String(), stderr.String())
	}

	session := filepath.Join(root, "rollout.jsonl")
	if err := os.WriteFile(session, []byte("{\"type\":\"session_meta\",\"payload\":{\"session_id\":\"s\"}}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run([]string{"list", "--root", root}, &stdout, &stderr); code != 0 {
		t.Fatalf("code %d stderr %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), session) || strings.Contains(stdout.String(), "No supported") {
		t.Fatalf("stdout %q", stdout.String())
	}
}

func TestReplayRefusesSourceDirectoryAndWritesHTMLOutsideIt(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "rollout.jsonl")
	if err := os.WriteFile(source, []byte("{\"type\":\"session_meta\",\"payload\":{\"session_id\":\"s\",\"cwd\":\"/tmp/fixture\"}}\n{\"type\":\"response_item\",\"payload\":{\"type\":\"message\",\"role\":\"user\",\"content\":\"hi\"}}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(dir, "out.html")
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"replay", "--format", "html", "--out", inside, source}, &stdout, &stderr); code == 0 {
		t.Fatalf("wrote inside source dir: %s", stderr.String())
	}
	if _, err := os.Stat(inside); !os.IsNotExist(err) {
		t.Fatalf("output file exists: %v", err)
	}

	outside := filepath.Join(t.TempDir(), "out.html")
	stdout.Reset()
	stderr.Reset()
	if code := Run([]string{"replay", "--format", "html", "--out", outside, source}, &stdout, &stderr); code != 0 {
		t.Fatalf("code %d stderr %s", code, stderr.String())
	}
	body, err := os.ReadFile(outside)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "<script") || strings.Contains(string(body), "https://") {
		t.Fatalf("html is not offline:\n%s", body)
	}
	if !strings.Contains(string(body), "hi") {
		t.Fatalf("html missing event:\n%s", body)
	}
}

func TestWatchKeepsSourceLineNumbers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rollout.jsonl")
	body := "{\"type\":\"session_meta\",\"payload\":{\"session_id\":\"s\"}}\n\n{\"type\":\"response_item\",\"payload\":{\"type\":\"message\",\"role\":\"user\",\"content\":\"hi\"}}\n"
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"watch", "--once", path}, &stdout, &stderr); code != 0 {
		t.Fatalf("code %d stderr %s\nstdout %s", code, stderr.String(), stdout.String())
	}
	if !strings.Contains(stdout.String(), "L3") || strings.Contains(stdout.String(), "L2") {
		t.Fatalf("stdout %s", stdout.String())
	}
}

func TestInspectSeparatesTurnAndCall(t *testing.T) {
	var stdout, stderr bytes.Buffer
	fixture := filepath.Join("..", "testdata", "codex", "basic.jsonl")
	if code := Run([]string{"inspect", "--turn", "turn-1", "--call", "call-1", fixture}, &stdout, &stderr); code != 2 {
		t.Fatalf("code %d stderr %s", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run([]string{"inspect", "--call", "call-1", fixture}, &stdout, &stderr); code != 0 {
		t.Fatalf("code %d stderr %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "hello") || !strings.Contains(stdout.String(), "Result: line 8") {
		t.Fatalf("stdout %s", stdout.String())
	}
}

func TestHelpAndArgumentValidation(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"--help"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "usage:") {
		t.Fatalf("help code %d stdout %q stderr %q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run([]string{"watc"}, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "usage:") {
		t.Fatalf("unknown command code %d stdout %q stderr %q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run([]string{"list", "unexpected"}, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "usage:") {
		t.Fatalf("unexpected list argument code %d stdout %q stderr %q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run([]string{"watch", "--interval", "0", "file.jsonl"}, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "--interval must be greater than 0") {
		t.Fatalf("invalid watch interval code %d stderr %q", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run([]string{"inspect", "--max-text", "-1", "file.jsonl"}, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "--max-text must be 0 or greater") {
		t.Fatalf("invalid text limit code %d stderr %q", code, stderr.String())
	}
}

func TestReplayRefusesSymlinkToSource(t *testing.T) {
	sourceDir := t.TempDir()
	source := filepath.Join(sourceDir, "rollout.jsonl")
	if err := os.WriteFile(source, []byte("{\"type\":\"session_meta\",\"payload\":{\"session_id\":\"s\"}}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	linkDir := t.TempDir()
	link := filepath.Join(linkDir, "output.html")
	if err := os.Symlink(source, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"replay", "--format", "html", "--out", link, source}, &stdout, &stderr); code == 0 || !strings.Contains(stderr.String(), "refusing to overwrite source log") {
		t.Fatalf("symlink overwrite code %d stdout %q stderr %q", code, stdout.String(), stderr.String())
	}
}
