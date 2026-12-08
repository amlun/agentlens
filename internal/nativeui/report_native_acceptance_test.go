//go:build darwin && nativeacceptance

package nativeui

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/plugins/automation"
	"github.com/egoist/mygo/ui"
)

const nativeExportAcceptanceEnv = "AGENTLENS_NATIVE_EXPORT_ACCEPTANCE"

var nativeExportSocket string

func nativeExportProcess(command *exec.Cmd) ([]byte, error) {
	output, err := command.CombinedOutput()
	if err != nil {
		return output, err
	}
	proof := fmt.Sprintf("\nAGENTLENS_NATIVE_EXPORT_COMPLETED:%d\n", command.Process.Pid)
	if !bytes.Contains(output, []byte(proof)) {
		return output, fmt.Errorf("native export process exited without completed tests and a returned App.Run")
	}
	return output, nil
}

func TestNativeExportProcessRejectsEarlyExit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestNativeReportExportAcceptance$")
	for _, value := range os.Environ() {
		if !strings.HasPrefix(value, "MYGO_AUTOMATION=") {
			child.Env = append(child.Env, value)
		}
	}
	child.Env = append(child.Env, nativeExportAcceptanceEnv+"=1", "AGENTLENS_NATIVE_EXPORT_CHILD=1", "AGENTLENS_NATIVE_EXPORT_QUIT=1", "AGENTLENS_NATIVE_EXPORT_INJECT_EARLY_EXIT=1")
	output, err := nativeExportProcess(child)
	if err == nil {
		t.Fatalf("zero exit without completed tests was accepted: %s", output)
	}
}

// Normal tests and release builds never start this app or enable automation.
func TestMain(m *testing.M) {
	if os.Getenv(nativeExportAcceptanceEnv) != "1" {
		os.Exit(m.Run())
	}
	if os.Getenv("AGENTLENS_NATIVE_EXPORT_CHILD") != "1" {
		dir, err := os.MkdirTemp("", "agentlens-export-")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		// The plugin reads its socket during init, before TestMain runs.
		child := exec.Command(os.Args[0], os.Args[1:]...)
		for _, value := range os.Environ() {
			if !strings.HasPrefix(value, "MYGO_AUTOMATION=") {
				child.Env = append(child.Env, value)
			}
		}
		child.Env = append(child.Env, "AGENTLENS_NATIVE_EXPORT_CHILD=1", "MYGO_AUTOMATION="+filepath.Join(dir, "ui.sock"))
		output, err := nativeExportProcess(child)
		_, _ = os.Stdout.Write(output)
		_ = os.RemoveAll(dir)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	if os.Getenv("AGENTLENS_NATIVE_EXPORT_INJECT_EARLY_EXIT") == "1" && os.Getenv("AGENTLENS_NATIVE_EXPORT_QUIT") == "1" {
		// Simulate a framework force-stop that bypasses TestMain's result check.
		os.Exit(0)
	}
	nativeExportSocket = os.Getenv("MYGO_AUTOMATION")
	mygo.App.SetName("AgentLens Export Acceptance")
	result := make(chan int, 1)
	mygo.App.WhenReady(func() {
		go func() {
			result <- m.Run()
			mygo.App.Quit()
		}()
	})
	if err := mygo.App.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	select {
	case code := <-result:
		if code == 0 {
			fmt.Printf("\nAGENTLENS_NATIVE_EXPORT_COMPLETED:%d\n", os.Getpid())
		}
		os.Exit(code)
	case <-time.After(10 * time.Second):
		fmt.Fprintln(os.Stderr, "native export test did not finish after app exit")
		os.Exit(1)
	}
}

func nativeExportCall(t *testing.T, method string, params any) map[string]any {
	t.Helper()
	conn, err := net.DialTimeout("unix", nativeExportSocket, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if err := json.NewEncoder(conn).Encode(map[string]any{"id": 1, "method": method, "params": params}); err != nil {
		t.Fatal(err)
	}
	var reply struct {
		Result map[string]any `json:"result"`
		Error  any            `json:"error"`
	}
	if err := json.NewDecoder(bufio.NewReader(conn)).Decode(&reply); err != nil {
		t.Fatal(err)
	}
	if reply.Error != nil {
		t.Fatalf("native %s: %v", method, reply.Error)
	}
	return reply.Result
}

func nativeExportPress(t *testing.T, key string) {
	t.Helper()
	nativeExportCall(t, "idle", map[string]any{"timeout": 3000})
	nativeExportCall(t, "act", map[string]any{"key": key, "action": "press"})
	nativeExportCall(t, "idle", map[string]any{"timeout": 3000})
}

func nativeExportScript(t *testing.T, body string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	script := fmt.Sprintf("tell application \"System Events\"\n tell first process whose unix id is %d\n%s\n end tell\nend tell", os.Getpid(), body)
	output, err := exec.CommandContext(ctx, "osascript", "-e", script).CombinedOutput()
	if err != nil {
		t.Fatalf("native save panel: %v: %s", err, output)
	}
	return strings.TrimSpace(string(output))
}

func nativeExportWait(t *testing.T, description string, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if ready() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", description)
}

func nativeExportChoose(t *testing.T, path string) {
	t.Helper()
	nativeExportScript(t, `
repeat 100 times
 if exists sheet 1 of window 1 then exit repeat
 delay 0.05
end repeat
if value of pop up button "Where:" of splitter group 1 of sheet 1 of window 1 is not `+strconv.Quote(filepath.Base(filepath.Dir(path)))+` then
 set frontmost to true
 keystroke "g" using {command down, shift down}
 repeat 100 times
  if exists sheet 1 of sheet 1 of window 1 then exit repeat
  delay 0.05
 end repeat
 if not (exists sheet 1 of sheet 1 of window 1) then error "Go to Folder did not open"
 set value of text field 1 of sheet 1 of sheet 1 of window 1 to `+strconv.Quote(filepath.Dir(path))+`
 key code 36
 repeat 100 times
  if not (exists sheet 1 of sheet 1 of window 1) then exit repeat
  delay 0.05
 end repeat
 if exists sheet 1 of sheet 1 of window 1 then error "Go to Folder did not close"
end if
set value of text field 1 of splitter group 1 of sheet 1 of window 1 to `+strconv.Quote(filepath.Base(path))+`
click button "Save" of splitter group 1 of sheet 1 of window 1`)
}

func nativeExportReplace(t *testing.T, confirm bool) {
	t.Helper()
	button := "Cancel"
	if confirm {
		button = "Replace"
	}
	nativeExportScript(t, `
repeat 100 times
 if exists button `+strconv.Quote(button)+` of sheet 1 of sheet 1 of window 1 then exit repeat
 delay 0.05
end repeat
click button `+strconv.Quote(button)+` of sheet 1 of sheet 1 of window 1`)
}

func TestNativeReportExportAcceptance(t *testing.T) {
	if os.Getenv(nativeExportAcceptanceEnv) != "1" {
		t.Skip("set AGENTLENS_NATIVE_EXPORT_ACCEPTANCE=1 and enable macOS Accessibility")
	}
	if os.Getenv("AGENTLENS_NATIVE_EXPORT_QUIT") == "1" {
		nativeExportQuitAcceptance(t)
		return
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "synthetic.jsonl")
	fixture := `{"timestamp":"2026-12-07T10:00:00Z","type":"session_meta","payload":{"id":"synthetic-export","cwd":"/synthetic/project"}}
{"timestamp":"2026-12-07T10:00:01Z","type":"turn_context","payload":{"turn_id":"synthetic-turn","cwd":"/synthetic/project"}}
{"timestamp":"2026-12-07T10:00:02Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Verify a synthetic task"}]}}
{"timestamp":"2026-12-07T10:00:03Z","type":"response_item","payload":{"type":"function_call","name":"shell_command","call_id":"synthetic-call","arguments":"{\"command\":\"go test ./...\",\"workdir\":\"/synthetic/project\"}"}}
{"timestamp":"2026-12-07T10:00:04Z","type":"response_item","payload":{"type":"function_call_output","call_id":"synthetic-call","output":"Process exited with code 0\nOutput:\nok synthetic/project"}}
{"timestamp":"2026-12-07T10:00:05Z","type":"event_msg","payload":{"type":"task_complete","turn_id":"synthetic-turn"}}
`
	if err := os.WriteFile(path, []byte(fixture), 0o600); err != nil {
		t.Fatal(err)
	}
	backend := bindings.NewApp(nil)
	a := &App{backend: backend, selected: path, report: reportPreviewState{Redact: true}}
	t.Cleanup(func() { _ = a.Close() })
	mygo.App.OnQuit(func() { _ = a.Close() })
	mygo.RunOnMain(func() {
		a.window = mygo.NewWindow(mygo.WindowOptions{Title: "AgentLens Export Acceptance", Width: 980, Height: 820, Content: ui.View(a.reportPreview)})
		a.window.Show()
		a.openSessionReport()
	})
	nativeExportWait(t, "synthetic report", func() bool {
		a.mu.RLock()
		defer a.mu.RUnlock()
		return a.report.Report != nil && !a.report.Loading
	})
	a.mu.RLock()
	report := *a.report.Report
	a.mu.RUnlock()
	waitExport := func(t *testing.T) {
		t.Helper()
		nativeExportWait(t, "export completion", func() bool {
			a.mu.RLock()
			defer a.mu.RUnlock()
			return !a.report.Exporting
		})
	}
	run := func(name string, body func(*testing.T)) {
		t.Helper()
		if !t.Run(name, body) {
			t.FailNow()
		}
	}
	run("formats and snapshot", func(t *testing.T) {
		for _, format := range []string{"markdown", "json", "html", "manifest", "zip"} {
			if format != "zip" {
				nativeExportPress(t, "report-format-"+format)
			}
			want, ext, _, err := reportExportData(report, format)
			if err != nil {
				t.Fatal(err)
			}
			key := "export-report"
			if format == "zip" {
				key = "export-share-package"
			}
			nativeExportPress(t, key)
			target := filepath.Join(dir, format+ext)
			nativeExportChoose(t, target)
			waitExport(t)
			got, err := os.ReadFile(target)
			if err != nil || !bytes.Equal(got, want) {
				t.Fatalf("%s save differs from preview: %v", format, err)
			}
			info, err := os.Stat(target)
			if err != nil || info.Mode().Perm() != 0o600 {
				t.Fatalf("%s file permissions: %v", format, err)
			}
			a.mu.RLock()
			success := a.report.ExportMessage == "审计报告已导出" && a.report.ExportError == ""
			a.mu.RUnlock()
			if !success {
				t.Fatalf("%s save did not show success in the preview", format)
			}
			t.Logf("%s saved from the displayed snapshot (%d bytes)", format, len(got))
		}
	})
	run("cancel", func(t *testing.T) {
		nativeExportPress(t, "export-report")
		nativeExportScript(t, `click button "Cancel" of splitter group 1 of sheet 1 of window 1`)
		waitExport(t)
		a.mu.RLock()
		defer a.mu.RUnlock()
		if a.report.ExportMessage != "" || a.report.ExportError != "" || a.report.Report == nil {
			t.Fatal("cancel changed the preview or showed feedback")
		}
	})
	run("overwrite confirmation", func(t *testing.T) {
		target := filepath.Join(dir, "overwrite.md")
		original := []byte("synthetic existing report")
		if err := os.WriteFile(target, original, 0o600); err != nil {
			t.Fatal(err)
		}
		nativeExportPress(t, "report-format-markdown")
		nativeExportPress(t, "export-report")
		nativeExportChoose(t, target)
		got, err := os.ReadFile(target)
		if err != nil || !bytes.Equal(got, original) {
			t.Fatalf("file changed before overwrite approval: %v", err)
		}
		nativeExportReplace(t, false)
		nativeExportScript(t, `click button "Cancel" of splitter group 1 of sheet 1 of window 1`)
		waitExport(t)
		got, err = os.ReadFile(target)
		if err != nil || !bytes.Equal(got, original) {
			t.Fatalf("canceling overwrite changed existing file: %v", err)
		}
		nativeExportPress(t, "export-report")
		nativeExportChoose(t, target)
		nativeExportReplace(t, true)
		waitExport(t)
		got, err = os.ReadFile(target)
		if err != nil || string(got) != report.Markdown {
			t.Fatalf("confirmed overwrite differs from preview: %v", err)
		}
	})
	run("write failure preserves existing report and retry", func(t *testing.T) {
		target := filepath.Join(dir, "write-failure.md")
		original := []byte("synthetic existing report must survive a write failure")
		if err := os.WriteFile(target, original, 0o600); err != nil {
			t.Fatal(err)
		}
		var limit syscall.Rlimit
		if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
			t.Fatal(err)
		}
		restricted := limit
		restricted.Cur = 1
		signal.Ignore(syscall.SIGXFSZ)
		defer signal.Reset(syscall.SIGXFSZ)
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &restricted); err != nil {
			t.Fatal(err)
		}
		defer syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limit)
		nativeExportPress(t, "export-report")
		nativeExportChoose(t, target)
		nativeExportReplace(t, true)
		waitExport(t)
		if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &limit); err != nil {
			t.Fatal(err)
		}
		a.mu.RLock()
		failed, samePreview := a.report.ExportError != "", a.report.Report != nil && *a.report.Report == report
		a.mu.RUnlock()
		if !failed || !samePreview {
			t.Fatal("real disk write failure did not retain preview and offer retry")
		}
		tree := nativeExportCall(t, "tree", nil)
		foundError := false
		for _, value := range tree["nodes"].([]any) {
			node := value.(map[string]any)
			label, _ := node["label"].(string)
			foundError = foundError || node["role"] == "alert" && strings.HasPrefix(label, "导出失败：")
		}
		if !foundError {
			t.Fatal("real write error is missing from the rendered preview")
		}
		got, err := os.ReadFile(target)
		if err != nil || !bytes.Equal(got, original) {
			t.Fatalf("failed overwrite corrupted the existing report: %v (got %q)", err, got)
		}
		temporary, err := filepath.Glob(filepath.Join(dir, ".agentlens-report-*"))
		if err != nil || len(temporary) != 0 {
			t.Fatalf("failed save left temporary files: %v, %v", temporary, err)
		}
		nativeExportPress(t, "export-report")
		nativeExportChoose(t, target)
		nativeExportReplace(t, true)
		waitExport(t)
		got, err = os.ReadFile(target)
		if err != nil || string(got) != report.Markdown {
			t.Fatalf("retry did not save the same report: %v", err)
		}
	})
	run("close and reopen while save panel is open", func(t *testing.T) {
		nativeExportPress(t, "export-report")
		nativeExportScript(t, `
repeat 100 times
 if exists sheet 1 of window 1 then exit repeat
 delay 0.05
end repeat
if not (exists sheet 1 of window 1) then error "Save panel did not open"`)
		mygo.RunOnMain(func() {
			a.closeReport()
			a.openSessionReport()
		})
		nativeExportWait(t, "reopened report", func() bool {
			a.mu.RLock()
			defer a.mu.RUnlock()
			return a.report.Report != nil && !a.report.Loading
		})
		target := filepath.Join(dir, "closed-preview.md")
		nativeExportChoose(t, target)
		nativeExportWait(t, "old snapshot save", func() bool {
			got, err := os.ReadFile(target)
			return err == nil && string(got) == report.Markdown
		})
		nativeExportCall(t, "idle", map[string]any{"timeout": 3000})
		a.mu.RLock()
		defer a.mu.RUnlock()
		if a.report.Exporting || a.report.ExportError != "" || a.report.ExportMessage != "" {
			t.Fatal("old save feedback leaked into the reopened preview")
		}
	})
	if target := os.Getenv("AGENTLENS_NATIVE_EXPORT_SCREENSHOT"); target != "" {
		capture := nativeExportCall(t, "capture", nil)
		png, err := base64.StdEncoding.DecodeString(capture["png"].(string))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, png, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	run("quit while save panel is open", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestNativeReportExportAcceptance$", "-test.v", "-test.timeout=25s")
		for _, value := range os.Environ() {
			if !strings.HasPrefix(value, "MYGO_AUTOMATION=") {
				child.Env = append(child.Env, value)
			}
		}
		child.Env = append(child.Env, "AGENTLENS_NATIVE_EXPORT_QUIT=1", "MYGO_AUTOMATION="+filepath.Join(filepath.Dir(nativeExportSocket), "quit.sock"))
		output, err := nativeExportProcess(child)
		if err != nil {
			t.Fatalf("quit during export: %v\n%s", err, output)
		}
		t.Logf("%s", output)
	})
	mygo.RunOnMain(a.window.Destroy)
}

func nativeExportQuitAcceptance(t *testing.T) {
	a := readyReportApp()
	mygo.App.OnQuit(func() { _ = a.Close() })
	mygo.RunOnMain(func() {
		a.window = mygo.NewWindow(mygo.WindowOptions{Title: "AgentLens Export Acceptance", Width: 980, Height: 820, Content: ui.View(a.reportPreview)})
		a.window.Show()
	})
	nativeExportPress(t, "export-report")
	nativeExportScript(t, `
repeat 100 times
 if exists sheet 1 of window 1 then exit repeat
 delay 0.05
end repeat
if not (exists sheet 1 of window 1) then error "Save panel did not open"`)
	mygo.App.Quit()
	nativeExportWait(t, "application shutdown", func() bool {
		a.mu.RLock()
		defer a.mu.RUnlock()
		return a.closed
	})
	a.mu.RLock()
	defer a.mu.RUnlock()
	if !a.closed || a.report.ExportMessage != "" {
		t.Fatal("quit did not close the application cleanly")
	}
}
