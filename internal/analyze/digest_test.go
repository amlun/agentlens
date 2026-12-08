package analyze

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/amlun/agentlens/internal/model"
)

func shellTool(input string) *model.ToolOperation {
	return &model.ToolOperation{Name: "shell", Input: input}
}

func TestClassifyToolNilAndEmpty(t *testing.T) {
	if got := ClassifyTool(nil); got != "" {
		t.Fatalf("nil: %q", got)
	}
	if got := ClassifyTool(&model.ToolOperation{}); got != "" {
		t.Fatalf("empty name: %q", got)
	}
}

func TestClassifyToolNamedTools(t *testing.T) {
	cases := map[string]string{
		"file_change":   "mutate",
		"image_view":    "explore",
		"Read":          "explore",
		"grep":          "explore",
		"Glob":          "explore",
		"view":          "explore",
		"search":        "explore",
		"LS":            "explore",
		"list_dir":      "explore",
		"Write":         "mutate",
		"Edit":          "mutate",
		"StrReplace":    "mutate",
		"apply_patch":   "mutate",
		"patch":         "mutate",
		"Delete":        "mutate",
		"create":        "mutate",
		"web_search":    "explore",
		"web.search":    "explore",
		"web.openPage":  "explore",
		"write_stdin":   "other",
		"collab":        "other",
		"update_plan":   "other",
		"custom_things": "other",
	}
	for name, want := range cases {
		if got := ClassifyTool(&model.ToolOperation{Name: name, Input: "{}"}); got != want {
			t.Errorf("%s: got %q want %q", name, got, want)
		}
	}
}

func TestClassifyToolShellCommands(t *testing.T) {
	cases := []struct {
		name  string
		tool  string
		input string
		want  string
	}{
		// wrappers
		{"plain ls", "shell", "ls -la", "explore"},
		{"zsh wrapper single quotes", "shell", `/bin/zsh -lc 'rg foo internal'`, "explore"},
		{"bash wrapper double quotes", "shell", `/bin/bash -c "go test ./..."`, "verify"},
		{"adapter joined argv without quotes", "shell", `/bin/zsh -lc rm -rf /tmp/fixture`, "mutate"},
		{"json command object", "exec", `{"command":"npm test"}`, "verify"},
		{"json command with wrapper", "bash", `{"command":"/bin/bash -c \"go test ./...\""}`, "verify"},
		{"json cmd key", "exec_command", `{"cmd":"git status"}`, "explore"},
		{"json argv array", "shell", `["/bin/zsh","-lc","npm run build"]`, "verify"},
		{"json argv array command key", "shell", `{"command":["/bin/zsh","-lc","cat README.md"]}`, "explore"},
		{"json string", "shell", `"pwd"`, "explore"},
		{"zsh tool name", "zsh", "ls", "explore"},
		{"sh tool name", "sh", "ls", "explore"},

		// cd is neutral
		{"cd then test", "shell", "cd frontend && npm test", "verify"},
		{"cd test build", "shell", "cd frontend && npm test && npm run build", "verify"},
		{"cd only", "shell", "cd /tmp", "other"},
		{"env prefix", "shell", "CI=1 go test ./...", "verify"},

		// verify commands
		{"go test", "shell", "go test ./... -count=1", "verify"},
		{"go build", "shell", "go build ./cmd/...", "verify"},
		{"go vet", "shell", "go vet ./...", "verify"},
		{"npm run test", "shell", "npm run test", "verify"},
		{"npm run lint", "shell", "npm run lint", "verify"},
		{"npm run typecheck", "shell", "npm run typecheck", "verify"},
		{"pnpm test", "shell", "pnpm test", "verify"},
		{"pnpm build", "shell", "pnpm build", "verify"},
		{"yarn test", "shell", "yarn test", "verify"},
		{"yarn build", "shell", "yarn build", "verify"},
		{"vitest", "shell", "npx vitest run", "verify"},
		{"jest", "shell", "jest --ci", "verify"},
		{"pytest", "shell", "pytest -q tests/", "verify"},
		{"cargo test", "shell", "cargo test --all", "verify"},
		{"cargo check", "shell", "cargo check", "verify"},
		{"cargo clippy", "shell", "cargo clippy", "verify"},
		{"tsc", "shell", "tsc --noEmit", "verify"},
		{"eslint", "shell", "eslint src", "verify"},
		{"golangci-lint", "shell", "golangci-lint run", "verify"},
		{"ruff", "shell", "ruff check .", "verify"},
		{"mypy", "shell", "mypy .", "verify"},
		{"make test", "shell", "make test", "verify"},
		{"test with stderr redirect", "shell", "go test ./... 2>&1", "verify"},
		{"test piped to tail", "shell", "npm test 2>&1 | tail -20", "verify"},

		// git
		{"git status", "shell", "git status --short", "explore"},
		{"git diff", "shell", "git diff HEAD~1", "explore"},
		{"git log", "shell", "git log --oneline -5", "explore"},
		{"git show", "shell", "git show HEAD", "explore"},
		{"git branch", "shell", "git branch --show-current", "explore"},
		{"git rev-parse", "shell", "git rev-parse HEAD", "explore"},
		{"git -C log", "shell", "git -C repo log", "explore"},
		{"git add", "shell", "git add -A", "git"},
		{"git commit", "shell", `git commit -m "feat: x"`, "git"},
		{"git push", "shell", "git push origin dev", "git"},
		{"git pull", "shell", "git pull --rebase", "git"},
		{"git stash", "shell", "git stash", "git"},
		{"git checkout", "shell", "git checkout -b feature", "mutate"},
		{"git reset", "shell", "git reset --hard HEAD", "mutate"},
		{"git restore", "shell", "git restore a.go", "mutate"},
		{"git clean", "shell", "git clean -fd", "mutate"},
		{"git add commit", "shell", `git add . && git commit -m x`, "git"},

		// mutate
		{"rm", "shell", "rm notes.txt", "mutate"},
		{"mv", "shell", "mv a b", "mutate"},
		{"cp", "shell", "cp a b", "mutate"},
		{"mkdir", "shell", "mkdir -p out", "mutate"},
		{"touch", "shell", "touch x", "mutate"},
		{"tee", "shell", "echo hi | tee out.txt", "mutate"},
		{"sed -i", "shell", `sed -i 's/a/b/' f.go`, "mutate"},
		{"sed -i bak", "shell", `sed -i.bak 's/a/b/' f.go`, "mutate"},
		{"perl -i", "shell", `perl -pi -e 's/a/b/' f.go`, "mutate"},
		{"npm install", "shell", "npm install", "mutate"},
		{"pnpm add", "shell", "pnpm add left-pad", "mutate"},
		{"go get", "shell", "go get example.com/x", "mutate"},
		{"go mod tidy", "shell", "go mod tidy", "mutate"},
		{"redirect write", "shell", "cat a.go > b.go", "mutate"},
		{"redirect append", "shell", "echo hi >> notes.txt", "mutate"},
		{"rm then build", "shell", "rm -rf build && npm run build", "mutate"},
		{"mutate beats verify", "shell", "go test ./... && sed -i 's/a/b/' x", "mutate"},

		// redirections that are not writes
		{"dev null", "shell", "ls >/dev/null", "explore"},
		{"stderr dev null", "shell", "ls 2>/dev/null", "explore"},
		{"stderr to stdout", "shell", "ls 2>&1", "explore"},
		{"redirect inside quotes", "shell", `rg "a > b" src`, "explore"},
		{"pipe inside quotes", "shell", `rg "a|b" src`, "explore"},

		// explore
		{"cat", "shell", "cat README.md", "explore"},
		{"rg piped", "shell", "rg foo | head -5", "explore"},
		{"sed -n", "shell", `sed -n '1,20p' f.go`, "explore"},
		{"find", "shell", "find . -name '*.go'", "explore"},
		{"pwd", "shell", "pwd", "explore"},
		{"wc", "shell", "wc -l a.go", "explore"},
		{"jq", "shell", "jq . a.json", "explore"},
		{"explore chain", "shell", "ls && cat a && rg x", "explore"},

		// other
		{"python script", "shell", "python script.py", "other"},
		{"unknown binary", "shell", "my-tool --flag", "other"},
		{"empty", "shell", "", "other"},
	}
	for _, c := range cases {
		got := ClassifyTool(&model.ToolOperation{Name: c.tool, Input: c.input})
		if got != c.want {
			t.Errorf("%s: input=%q got %q want %q", c.name, c.input, got, c.want)
		}
	}
}

func TestClassifyToolReadOnlyPathsFallback(t *testing.T) {
	tool := &model.ToolOperation{Name: "shell", Input: "my-tool --flag", Paths: []model.PathTouch{{Path: "/a", Direction: model.PathRead}}}
	if got := ClassifyTool(tool); got != "explore" {
		t.Fatalf("read-only paths: %q", got)
	}
	tool.Paths = append(tool.Paths, model.PathTouch{Path: "/b", Direction: model.PathWrite})
	if got := ClassifyTool(tool); got != "other" {
		t.Fatalf("mixed paths: %q", got)
	}
	// A command with a verify token is never downgraded by read paths.
	tool = &model.ToolOperation{Name: "shell", Input: "go test ./...", Paths: []model.PathTouch{{Path: "/a", Direction: model.PathRead}}}
	if got := ClassifyTool(tool); got != "verify" {
		t.Fatalf("verify with read paths: %q", got)
	}
}

func toolEvent(id string, line uint64, turn string, tool *model.ToolOperation) model.Event {
	return model.Event{ID: id, TurnID: turn, Type: model.ToolEvent, Tool: tool, Source: model.SourceReference{Line: line}}
}

func cmd(command string, state model.OperationState) *model.ToolOperation {
	return &model.ToolOperation{Name: "shell", Input: command, State: state}
}

func TestDigestFailureResolvedThenBrokenAgain(t *testing.T) {
	s := model.Session{Events: []model.Event{
		toolEvent("e10", 10, "t1", cmd("/bin/zsh -lc 'go test ./...'", model.Failed)),
		toolEvent("e20", 20, "t1", cmd("/bin/zsh -lc 'go test ./...'", model.Succeeded)),
		toolEvent("e30", 30, "t1", cmd("/bin/zsh -lc 'go test ./...'", model.Failed)),
	}}
	d := ComputeDigest(s)
	if d.ResolvedFailures != 1 || d.UnresolvedFailures != 1 || len(d.Failures) != 2 {
		t.Fatalf("digest: %+v", d)
	}
	first, second := d.Failures[0], d.Failures[1]
	if first.EventID != "e10" || !first.Resolved || first.ResolvedByEventID != "e20" || first.ResolvedLine != 20 || first.Line != 10 {
		t.Fatalf("first: %+v", first)
	}
	if second.EventID != "e30" || second.Resolved || second.ResolvedByEventID != "" || second.ResolvedLine != 0 {
		t.Fatalf("second: %+v", second)
	}
	if first.Command != "go test ./..." || first.Category != "verify" || first.ToolName != "shell" {
		t.Fatalf("first fields: %+v", first)
	}
	if d.VerifyRuns != 3 || d.VerifyPassed != 1 {
		t.Fatalf("verify counts: runs=%d passed=%d", d.VerifyRuns, d.VerifyPassed)
	}
}

func TestDigestFailureResolvedByRunnerFamily(t *testing.T) {
	s := model.Session{CWD: "/synthetic/repo", Events: []model.Event{
		toolEvent("a", 5, "t1", cmd("go test ./internal/bindings/... -v", model.Failed)),
		toolEvent("b", 9, "t1", cmd("go test ./...", model.Succeeded)),
	}}
	d := ComputeDigest(s)
	if d.ResolvedFailures != 1 || d.UnresolvedFailures != 0 || d.Failures[0].ResolvedByEventID != "b" {
		t.Fatalf("digest: %+v", d)
	}
}

func TestDigestFailureNotResolvedByOtherPackageSameRunner(t *testing.T) {
	s := model.Session{Events: []model.Event{
		toolEvent("a", 5, "t1", cmd("go test ./pkg/a", model.Failed)),
		toolEvent("b", 9, "t1", cmd("go test ./pkg/b", model.Succeeded)),
	}}
	d := ComputeDigest(s)
	if d.UnresolvedFailures != 1 || d.ResolvedFailures != 0 || d.Failures[0].Resolved {
		t.Fatalf("digest: %+v", d)
	}
}

func TestDigestFailureResolvedByRepoWideSuperset(t *testing.T) {
	for _, ok := range []string{"go test ./...", "go test -count=1 ./..."} {
		s := model.Session{Events: []model.Event{
			toolEvent("a", 5, "t1", cmd("go test ./pkg/a", model.Failed)),
			toolEvent("b", 9, "t1", cmd(ok, model.Succeeded)),
		}}
		d := ComputeDigest(s)
		if d.ResolvedFailures != 1 || !d.Failures[0].Resolved || d.Failures[0].ResolvedByEventID != "b" {
			t.Fatalf("%s: %+v", ok, d)
		}
	}
	for _, pair := range [][2]string{
		{"npm test -- src/a.test.ts", "npm run test"},
		{"vitest run src/a.test.ts", "npx vitest run"},
		{"pytest tests/a", "pytest"},
		{"cargo test -p a", "cargo test"},
		{"tsc -p tsconfig.app.json", "tsc"},
		{"npm run build:web", "npm run build:web"},
	} {
		s := model.Session{Events: []model.Event{
			toolEvent("a", 5, "t1", cmd(pair[0], model.Failed)),
			toolEvent("b", 9, "t1", cmd(pair[1], model.Succeeded)),
		}}
		if d := ComputeDigest(s); d.ResolvedFailures != 1 {
			t.Fatalf("%q -> %q: %+v", pair[0], pair[1], d)
		}
	}
}

func TestDigestFailureNotResolvedByNarrowedOrReverseScope(t *testing.T) {
	for _, pair := range [][2]string{
		{"go test ./...", "go test ./pkg/a"},
		{"go test ./...", "go test -run TestX ./..."},
		{"npm test", "npm test -- src/a.test.ts"},
	} {
		s := model.Session{Events: []model.Event{
			toolEvent("a", 5, "t1", cmd(pair[0], model.Failed)),
			toolEvent("b", 9, "t1", cmd(pair[1], model.Succeeded)),
		}}
		if d := ComputeDigest(s); d.ResolvedFailures != 0 || d.UnresolvedFailures != 1 {
			t.Fatalf("%q -> %q: %+v", pair[0], pair[1], d)
		}
	}
}

func TestDigestFailureResolvedBySameTargetToken(t *testing.T) {
	s := model.Session{Events: []model.Event{
		toolEvent("a", 5, "t1", cmd("go test -run TestX ./pkg/a", model.Failed)),
		toolEvent("b", 9, "t1", cmd("go test -v ./pkg/a", model.Succeeded)),
	}}
	if d := ComputeDigest(s); d.ResolvedFailures != 1 {
		t.Fatalf("digest: %+v", d)
	}
}

func TestDigestEmptyCommandsNeverResolveEachOther(t *testing.T) {
	s := model.Session{Events: []model.Event{
		toolEvent("a", 5, "t1", &model.ToolOperation{Name: "shell", Input: "{}", State: model.Failed}),
		toolEvent("b", 9, "t1", &model.ToolOperation{Name: "shell", Input: "", State: model.Succeeded}),
	}}
	d := ComputeDigest(s)
	if d.ResolvedFailures != 0 || d.UnresolvedFailures != 1 {
		t.Fatalf("digest: %+v", d)
	}
	if got := recoveryKey(&model.ToolOperation{Name: "shell", Input: "{}"}); got != "" {
		t.Fatalf("empty command key: %q", got)
	}
}

func TestDigestMutatedAfterVerify(t *testing.T) {
	edit := &model.ToolOperation{Name: "file_change", Paths: []model.PathTouch{{Path: "/a.go", Direction: model.PathWrite}}}
	s := model.Session{Events: []model.Event{
		toolEvent("v", 1, "t1", cmd("go test ./...", model.Succeeded)),
		toolEvent("m", 2, "t1", edit),
	}}
	if d := ComputeDigest(s); !d.MutatedAfterVerify || d.VerifyPassed != 1 {
		t.Fatalf("mutate after verify: %+v", d)
	}
	s = model.Session{Events: []model.Event{
		toolEvent("m", 1, "t1", edit),
		toolEvent("v", 2, "t1", cmd("go test ./...", model.Succeeded)),
	}}
	if d := ComputeDigest(s); d.MutatedAfterVerify {
		t.Fatalf("verify after mutate: %+v", d)
	}
	s = model.Session{Events: []model.Event{
		toolEvent("v", 1, "t1", cmd("go test ./...", model.Failed)),
		toolEvent("m", 2, "t1", edit),
	}}
	if d := ComputeDigest(s); d.MutatedAfterVerify {
		t.Fatalf("no passing verify: %+v", d)
	}
}

func TestDigestFailureNotResolvedByDifferentRunner(t *testing.T) {
	s := model.Session{Events: []model.Event{
		toolEvent("a", 5, "t1", cmd("go test ./...", model.Failed)),
		toolEvent("b", 9, "t1", cmd("npm test", model.Succeeded)),
		toolEvent("c", 12, "t1", cmd("go build ./...", model.Succeeded)),
	}}
	d := ComputeDigest(s)
	if d.UnresolvedFailures != 1 || d.ResolvedFailures != 0 {
		t.Fatalf("digest: %+v", d)
	}
}

func TestDigestFailureNotResolvedByDroppingCd(t *testing.T) {
	s := model.Session{Events: []model.Event{
		toolEvent("a", 5, "t1", cmd("cd  /repo   &&  make deploy --dry", model.Failed)),
		toolEvent("b", 7, "t1", cmd("make   deploy --dry", model.Succeeded)),
	}}
	d := ComputeDigest(s)
	if d.ResolvedFailures != 0 || d.UnresolvedFailures != 1 || d.Failures[0].ResolvedByEventID != "" {
		t.Fatalf("digest: %+v", d)
	}
}

func TestDigestFailureIgnoresEarlierSuccessAndUsesResultLine(t *testing.T) {
	success := cmd("go test ./...", model.Succeeded)
	success.ResultLine = 77
	s := model.Session{Events: []model.Event{
		toolEvent("early", 1, "t1", cmd("go test ./...", model.Succeeded)),
		toolEvent("fail", 3, "t1", cmd("go test ./...", model.Failed)),
		toolEvent("fix", 70, "t1", success),
	}}
	d := ComputeDigest(s)
	if len(d.Failures) != 1 || !d.Failures[0].Resolved || d.Failures[0].ResolvedLine != 77 {
		t.Fatalf("failures: %+v", d.Failures)
	}
}

func TestDigestFailureEvidenceAndTurnIndex(t *testing.T) {
	failed := cmd("npm test", model.Failed)
	failed.StateEvidence = "exit_code 1; status failed"
	s := model.Session{
		Turns: []model.Turn{{ID: "t1"}, {ID: "t2"}},
		Events: []model.Event{
			toolEvent("a", 5, "t2", failed),
		},
	}
	d := ComputeDigest(s)
	f := d.Failures[0]
	if f.TurnID != "t2" || f.TurnIndex != 2 || f.Evidence != "exit_code 1; status failed" {
		t.Fatalf("failure: %+v", f)
	}
}

func TestDigestCountsToolsLikeTurnToolCounter(t *testing.T) {
	s := model.Session{Events: []model.Event{
		toolEvent("req", 1, "t1", &model.ToolOperation{Name: "exec_command", Input: `{"cmd":"go test ./..."}`, State: model.Pending}),
		toolEvent("out", 2, "t1", &model.ToolOperation{State: model.Unknown}), // tool_result has no name
		toolEvent("run", 3, "t1", cmd("go test ./...", model.Succeeded)),
		toolEvent("fc", 4, "t1", &model.ToolOperation{Name: "file_change", Paths: []model.PathTouch{{Path: "/a.go", Direction: model.PathWrite}}}),
		{ID: "u", Type: model.UserMessage, Text: "hi"},
	}}
	d := ComputeDigest(s)
	if d.TotalTools != 3 {
		t.Fatalf("total tools: %d", d.TotalTools)
	}
	want := PhaseCounts{Verify: 2, Mutate: 1}
	if d.Phases != want {
		t.Fatalf("phases: %+v", d.Phases)
	}
	if d.VerifyRuns != 2 || d.VerifyPassed != 1 {
		t.Fatalf("verify: %+v", d)
	}
}

func TestDigestObjectiveFirstUserMessageCollapsedAndClipped(t *testing.T) {
	long := strings.Repeat("修", 150)
	s := model.Session{Events: []model.Event{
		{ID: "d", Type: model.SystemMessage, Text: "developer policy"},
		{ID: "u1", Type: model.UserMessage, Text: "  fix\n\n  the   refund\tlock  "},
		{ID: "u2", Type: model.UserMessage, Text: "second"},
	}}
	if d := ComputeDigest(s); d.Objective != "fix the refund lock" {
		t.Fatalf("objective: %q", d.Objective)
	}
	s.Events[1].Text = long
	got := ComputeDigest(s).Objective
	if n := utf8.RuneCountInString(got); n != 100 || !strings.HasSuffix(got, "…") {
		t.Fatalf("clip: %d %q", n, got)
	}
	if got := ObjectiveText("<environment_context>\n<cwd>/x</cwd>", 90); got != "" {
		t.Fatalf("injected context leaked: %q", got)
	}
}

func TestDigestFileImpactAggregationAndSorting(t *testing.T) {
	s := model.Session{
		Turns: []model.Turn{{ID: "t1"}, {ID: "t2"}, {ID: "t3"}},
		Events: []model.Event{
			toolEvent("e1", 1, "t1", &model.ToolOperation{Name: "shell", Input: "cat a", Paths: []model.PathTouch{{Path: "/p/read.go", Direction: model.PathRead}}}),
			toolEvent("e2", 2, "t1", &model.ToolOperation{Name: "shell", Input: "cat a", Paths: []model.PathTouch{{Path: "/p/read.go", Direction: model.PathRead}, {Path: "/p/hot.go", Direction: model.PathRead}}}),
			toolEvent("e3", 3, "t2", &model.ToolOperation{Name: "shell", Input: "cat a", Paths: []model.PathTouch{{Path: "/p/hot.go", Direction: model.PathRead}}}),
			toolEvent("e4", 4, "t2", &model.ToolOperation{Name: "shell", Input: "cat a", Paths: []model.PathTouch{{Path: "/p/hot.go", Direction: model.PathRead}}}),
			toolEvent("e5", 5, "t2", &model.ToolOperation{Name: "file_change", Paths: []model.PathTouch{{Path: "/p/mod.go", Direction: model.PathWrite}}}),
			toolEvent("e6", 6, "t3", &model.ToolOperation{Name: "file_change", Paths: []model.PathTouch{{Path: "/p/mod.go", Direction: model.PathWrite}, {Path: "/p/.env", Direction: model.PathUnknown}}}),
			toolEvent("e7", 7, "t3", &model.ToolOperation{Name: "shell", Input: "rm x", Paths: []model.PathTouch{{Path: "/p/gone.go", Direction: model.PathDelete}}}),
			toolEvent("e8", 8, "t3", &model.ToolOperation{Name: "shell", Input: "cat a", Paths: []model.PathTouch{{Path: "/p/mod.go", Direction: model.PathRead}}}),
			toolEvent("e9", 9, "t3", &model.ToolOperation{Name: "file_change", Paths: []model.PathTouch{{Path: "/p/once.go", Direction: model.PathWrite}}}),
		},
	}
	d := ComputeDigest(s)
	if d.FilesModified != 3 || d.FilesRead != 2 {
		t.Fatalf("counts modified=%d read=%d", d.FilesModified, d.FilesRead)
	}
	var order []string
	for _, f := range d.Files {
		order = append(order, f.Path)
	}
	// modified by Writes+Deletes desc then LastLine desc; then reads by Reads+Unknowns desc.
	want := []string{"/p/mod.go", "/p/once.go", "/p/gone.go", "/p/hot.go", "/p/read.go", "/p/.env"}
	if !reflect.DeepEqual(order, want) {
		t.Fatalf("order: %v want %v", order, want)
	}
	mod := d.Files[0]
	if mod.Writes != 2 || mod.Reads != 1 || mod.Deletes != 0 || !reflect.DeepEqual(mod.Turns, []int{2, 3}) || mod.LastEventID != "e8" || mod.LastLine != 8 || mod.Sensitive {
		t.Fatalf("mod: %+v", mod)
	}
	hot := d.Files[3]
	if hot.Reads != 3 || !reflect.DeepEqual(hot.Turns, []int{1, 2}) {
		t.Fatalf("hot: %+v", hot)
	}
	env := d.Files[5]
	if env.Unknowns != 1 || !env.Sensitive || env.LastEventID != "e6" {
		t.Fatalf("env: %+v", env)
	}
	if d.Files[2].Deletes != 1 {
		t.Fatalf("gone: %+v", d.Files[2])
	}
}

func TestDigestFileImpactFallsBackToStructuredPathKeys(t *testing.T) {
	s := model.Session{Events: []model.Event{
		toolEvent("r", 1, "", &model.ToolOperation{Name: "Read", Input: `{"file_path":"/tmp/a.go"}`}),
		toolEvent("w", 2, "", &model.ToolOperation{Name: "Write", Input: `{"path":"/tmp/b.go","content":"x"}`}),
		toolEvent("d", 3, "", &model.ToolOperation{Name: "Delete", Input: `{"target":"/tmp/c.go"}`}),
		toolEvent("sh", 4, "", &model.ToolOperation{Name: "shell", Input: `{"command":"cat /tmp/z.go","path":"/tmp/z.go"}`}),
	}}
	d := ComputeDigest(s)
	got := map[string]FileImpact{}
	for _, f := range d.Files {
		got[f.Path] = f
	}
	if got["/tmp/a.go"].Reads != 1 || got["/tmp/b.go"].Writes != 1 || got["/tmp/c.go"].Deletes != 1 {
		t.Fatalf("files: %+v", d.Files)
	}
	if _, ok := got["/tmp/z.go"]; ok {
		t.Fatalf("shell command JSON must not become a path touch: %+v", d.Files)
	}
}

func TestDigestPreservesCompleteFileFacts(t *testing.T) {
	var events []model.Event
	for i := 0; i < 100; i++ {
		events = append(events, toolEvent(fmt.Sprintf("m%d", i), uint64(i+1), "", &model.ToolOperation{
			Name: "file_change", Paths: []model.PathTouch{{Path: fmt.Sprintf("/m/%d.go", i), Direction: model.PathWrite}},
		}))
	}
	for i := 0; i < 30; i++ {
		events = append(events, toolEvent(fmt.Sprintf("r%d", i), uint64(200+i), "", &model.ToolOperation{
			Name: "shell", Input: "cat x", Paths: []model.PathTouch{{Path: fmt.Sprintf("/r/%d.go", i), Direction: model.PathRead}},
		}))
	}
	d := ComputeDigest(model.Session{Events: events})
	if len(d.Files) != 130 || d.FilesModified != 100 || d.FilesRead != 30 {
		t.Fatalf("files=%d modified=%d read=%d", len(d.Files), d.FilesModified, d.FilesRead)
	}
}

func TestDigestDeduplicatesResourceAliasesOnlyWithinOneEventAndDirection(t *testing.T) {
	s := model.Session{CWD: "/work", Events: []model.Event{{ID: "one", Type: model.ToolEvent, Tool: &model.ToolOperation{Name: "file_change", Paths: []model.PathTouch{
		{Path: "main.go", Direction: model.PathWrite}, {Path: "/work/main.go", Direction: model.PathWrite}, {Path: "main.go", Direction: model.PathRead},
	}}}}}
	d := ComputeDigest(s)
	if len(d.Files) != 1 || d.Files[0].Writes != 1 || d.Files[0].Reads != 1 {
		t.Fatalf("single-event aliases inflated touch counts: %+v", d.Files)
	}
	s.Events = append(s.Events, model.Event{ID: "two", Type: model.ToolEvent, Tool: &model.ToolOperation{Name: "file_change", Paths: []model.PathTouch{{Path: "main.go", Direction: model.PathWrite}}}})
	d = ComputeDigest(s)
	if d.Files[0].Writes != 2 || d.Files[0].Reads != 1 {
		t.Fatalf("distinct operations were deduplicated: %+v", d.Files)
	}
}

func TestIsSensitivePath(t *testing.T) {
	for path, want := range map[string]bool{
		"/tmp/project/.env":       true,
		".env.local":              true,
		"/home/u/.ssh/id_rsa":     true,
		"/tmp/project/README.md":  false,
		"/tmp/project/envconfig":  false,
		"/tmp/project/.envrc.txt": false,
	} {
		if got := IsSensitivePath(path); got != want {
			t.Errorf("%s: got %v want %v", path, got, want)
		}
	}
}
