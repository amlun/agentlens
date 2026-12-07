package analyze

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/model"
)

func reviewTouchEvent(id string, line uint64, name, path string, direction model.PathDirection, state model.OperationState, at time.Time) model.Event {
	return model.Event{ID: id, TurnID: "turn-a", Type: model.ToolEvent, Sequence: line, Time: at, Source: model.SourceReference{Line: line}, Tool: &model.ToolOperation{Name: name, State: state, Paths: []model.PathTouch{{Path: path, Direction: direction}}}}
}

func TestTurnReviewFilesPreserveResourceIdentityAndModificationTime(t *testing.T) {
	start := time.Date(2026, 12, 4, 9, 0, 0, 0, time.FixedZone("synthetic-local", -5*60*60))
	read := reviewTouchEvent("read", 1, "Read", "src/example.go", model.PathRead, model.Succeeded, start)
	write := reviewTouchEvent("write", 2, "Edit", "/synthetic/repository/src/example.go", model.PathWrite, model.Succeeded, start.Add(time.Minute))
	write.Tool.Paths = append(write.Tool.Paths, write.Tool.Paths[0]) // One event must not count the same touch twice.
	remove := reviewTouchEvent("delete", 3, "Delete", "src/example.go", model.PathDelete, model.Succeeded, start.Add(2*time.Minute))
	laterRead := reviewTouchEvent("later-read", 4, "Read", "src/example.go", model.PathRead, model.Succeeded, start.Add(3*time.Minute))
	unknown := reviewTouchEvent("unknown-write", 5, "Edit", "other.go", model.PathWrite, model.Unknown, start.Add(4*time.Minute))
	failed := reviewTouchEvent("failed-write", 6, "Edit", "failed.go", model.PathWrite, model.Failed, start.Add(5*time.Minute))
	paired := reviewTouchEvent("paired-write", 7, "Edit", "paired.go", model.PathWrite, model.Succeeded, start.Add(6*time.Minute))
	paired.Tool.ResultLine = 9 // Completion time was not retained by the canonical request.
	session := model.Session{CWD: "/synthetic/repository", Turns: []model.Turn{{ID: "turn-a", Status: "completed"}}, Events: []model.Event{read, write, remove, laterRead, unknown, failed, paired}}
	review := ComputeTurnReviews(session)[0]
	if review.FileCount != 4 {
		t.Fatalf("file count=%d, want 4", review.FileCount)
	}
	files := map[string]ReviewFile{}
	for _, file := range review.Files {
		files[file.ResolvedPath] = file
	}
	file := files["/synthetic/repository/src/example.go"]
	if file.Reads != 2 || file.Writes != 1 || file.Deletes != 1 || file.LastEvidence.EventID != "later-read" || file.LastModifiedEvidence.EventID != "delete" || !file.LastModifiedAt.Equal(remove.Time) || file.LastModifiedAt.Location() != remove.Time.Location() || !file.LastTouchedAt.Equal(laterRead.Time) {
		t.Fatalf("file summary=%+v", file)
	}
	for _, path := range []string{"other.go", "failed.go", "paired.go"} {
		if file := files["/synthetic/repository/"+path]; !file.LastModifiedAt.IsZero() {
			t.Errorf("%s invented completion time: %+v", path, file)
		}
	}
	if file := files["/synthetic/repository/paired.go"]; file.LastModifiedEvidence.EventID != "paired-write" {
		t.Fatalf("paired write lost completion evidence: %+v", file)
	}
}

func TestTurnReviewFilesRespectExplicitUnknownCWD(t *testing.T) {
	event := reviewTouchEvent("unknown-cwd", 1, "Read", "file.go", model.PathRead, model.Succeeded, time.Time{})
	event.Context = &model.EventContext{}
	review := ComputeTurnReviews(model.Session{CWD: "/synthetic/repository", Turns: []model.Turn{{ID: "turn-a", CWD: "/synthetic/turn"}}, Events: []model.Event{event}})[0]
	if len(review.Files) != 1 || review.Files[0].ResolvedPath != "" || !strings.HasPrefix(review.Files[0].ResourceKey, "unresolved:") {
		t.Fatalf("explicit empty context used final cwd: %+v", review.Files)
	}
}

func TestTurnReviewVerificationDetailsPreserveResultsAndUnknowns(t *testing.T) {
	passed := reviewExecutionEvent("passed", "turn-a", 1, "go test ./pkg/example -run TestSynthetic", model.Succeeded)
	passed.Tool.Output = "synthetic test passed"
	passed.Tool.ResultLine = 3
	passed.Tool.ResultSource.Line = 3
	passed.Tool.Outcome.EvidenceRefs = []model.OutcomeEvidence{{EventID: "synthetic-first-result", Line: 2}, {EventID: "synthetic-continuation", Line: 3}}
	unknown := reviewExecutionEvent("unknown", "turn-a", 4, "make check", model.Unknown)
	unknown.Tool.Outcome = nil
	unknown.Tool.Output = ""
	unknown.ProjectionKind = model.ProjectionRequest
	toolResult := reviewExecutionEvent("tool-result", "turn-a", 5, "go test ./...", model.Succeeded)
	toolResult.Tool.Outcome.EvidenceKind = model.EvidenceToolResult
	toolResult.Tool.Outcome.ExitCode = nil
	long := reviewExecutionEvent("long-output", "turn-a", 6, "npm test", model.Succeeded)
	long.Tool.Output = strings.Repeat("合成", 1000)
	review := ComputeTurnReviews(model.Session{CWD: "/synthetic/repository", Turns: []model.Turn{{ID: "turn-a", Status: "completed"}}, Events: []model.Event{passed, unknown, toolResult, long}})[0]
	if review.VerificationCount != 4 || len(review.Verifications) != 4 {
		t.Fatalf("verification count=%d / %d", review.VerificationCount, len(review.Verifications))
	}
	first := review.Verifications[0]
	if first.Status != ReviewVerified || first.ExitCode == nil || *first.ExitCode != 0 || first.Output != passed.Tool.Output || first.Family != "go test" || first.CWD != "/synthetic/repository" || first.Scope.Kind != "targets" || !first.Scope.Narrowed || !reflect.DeepEqual(first.Scope.Targets, []string{"pkg/example"}) {
		t.Fatalf("passed verification detail=%+v", first)
	}
	for _, expected := range []ReviewEvidence{{EventID: "synthetic-first-result", Line: 2}, {EventID: "synthetic-continuation", Line: 3}, {EventID: "passed", Line: 3}} {
		found := false
		for _, evidence := range first.ResultEvidence {
			found = found || evidence == expected
		}
		if !found {
			t.Errorf("lost result source %+v from %+v", expected, first.ResultEvidence)
		}
	}
	if second := review.Verifications[1]; second.Status != ReviewMissingEvidence || second.ExitCode != nil || len(second.ResultEvidence) != 0 || second.Scope.Kind != "command" {
		t.Fatalf("unknown result invented evidence: %+v", second)
	}
	if third := review.Verifications[2]; third.Status != ReviewVerified || third.ExitCode != nil || third.Scope.Kind != "repository" {
		t.Fatalf("tool result without exit code=%+v", third)
	}
	if last := review.Verifications[3]; !last.OutputTruncated || len([]rune(last.Output)) > maxTurnReviewOutput || !strings.HasSuffix(last.Output, "…") {
		t.Fatalf("unbounded output preview: %+v", last)
	}
	*first.ExitCode = 7
	if *passed.Tool.Outcome.ExitCode != 0 {
		t.Fatal("review mutated canonical exit code")
	}
}

func TestTurnReviewRetryClassificationRequiresFailureAndSameRequest(t *testing.T) {
	for _, tc := range []struct {
		name      string
		states    []model.OperationState
		wantRetry []bool
	}{
		{"failed then succeeded", []model.OperationState{model.Failed, model.Succeeded}, []bool{false, true}},
		{"succeeded repeated", []model.OperationState{model.Succeeded, model.Succeeded}, []bool{false, false}},
		{"unknown repeated", []model.OperationState{model.Unknown, model.Succeeded}, []bool{false, false}},
		{"pending repeated", []model.OperationState{model.Pending, model.Succeeded}, []bool{false, false}},
		{"recovery clears retry chain", []model.OperationState{model.Failed, model.Succeeded, model.Succeeded}, []bool{false, true, false}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			session := model.Session{Turns: []model.Turn{{ID: "turn-a", Status: "completed"}}}
			for index, state := range tc.states {
				event := reviewExecutionEvent(fmt.Sprintf("run-%d", index), "turn-a", uint64(index+1), "go test ./...", state)
				if state == model.Pending {
					event.Tool.Outcome = &model.ToolOutcome{Kind: model.OutcomeExecution, Phase: model.PhaseRunning}
				}
				session.Events = append(session.Events, event)
			}
			review := ComputeTurnReviews(session)[0]
			for index, operation := range review.Operations {
				if (operation.RetryOf != nil) != tc.wantRetry[index] {
					t.Errorf("operation %d RetryOf=%+v, want retry %t", index, operation.RetryOf, tc.wantRetry[index])
				}
			}
			if tc.states[0] == model.Failed && tc.states[1] == model.Succeeded && review.Operations[0].RecoveredBy == nil {
				t.Fatal("lost explicit failure recovery")
			}
		})
	}
	first := reviewExecutionEvent("first", "turn-a", 1, "go test ./...", model.Failed)
	second := reviewExecutionEvent("second", "turn-a", 2, "go test ./...", model.Succeeded)
	first.Context, second.Context = &model.EventContext{CWD: "/synthetic/one"}, &model.EventContext{CWD: "/synthetic/two"}
	review := ComputeTurnReviews(model.Session{Turns: []model.Turn{{ID: "turn-a"}}, Events: []model.Event{first, second}})[0]
	if review.Operations[1].RetryOf != nil {
		t.Fatal("different directories were called a retry")
	}
	first.Context, second.Context = nil, nil
	first.Tool.Input, second.Tool.Input = "cd one && go test ./...", "cd two && go test ./..."
	review = ComputeTurnReviews(model.Session{Turns: []model.Turn{{ID: "turn-a"}}, Events: []model.Event{first, second}})[0]
	if review.Operations[1].RetryOf != nil {
		t.Fatal("different explicit cd commands were called a retry")
	}
}

func TestTurnReviewVerificationScopeDoesNotClaimMeasuredCoverage(t *testing.T) {
	for _, tc := range []struct {
		command, kind string
		narrowed      bool
	}{
		{"go test ./...", "repository", false},
		{"go test ./... -run TestSynthetic", "targets", true},
		{"go test -run ./...", "command", true},
		{"go test ./pkg/example", "targets", false},
		{"go test", "command", false},
		{"make check", "command", false},
		{"npm test", "command", false},
		{"npm test -- --grep ./...", "command", true},
		{"cd nested && go test ./...", "command", false},
		{"go test ./... || true", "command", false},
	} {
		t.Run(tc.command, func(t *testing.T) {
			scope := reviewVerificationScope(tc.command)
			if scope.Kind != tc.kind || scope.Narrowed != tc.narrowed {
				t.Fatalf("scope=%+v, want %q narrowed %t", scope, tc.kind, tc.narrowed)
			}
		})
	}
}

func TestTurnReviewDetailLimitsKeepUnresolvedFailureAndLatestMutation(t *testing.T) {
	failed := reviewExecutionEvent("unresolved", "turn-a", 1, "go test ./unresolved", model.Failed)
	events := []model.Event{failed}
	for index := 2; index <= 20; index++ {
		events = append(events, reviewExecutionEvent(fmt.Sprintf("unrelated-%d", index), "turn-a", uint64(index), "npm test", model.Succeeded))
	}
	events = append(events, reviewTouchEvent("last-mutation", 21, "Edit", "final.go", model.PathWrite, model.Succeeded, time.Time{}))
	review := ComputeTurnReviews(model.Session{Turns: []model.Turn{{ID: "turn-a", Status: "completed"}}, Events: events})[0]
	if review.OperationCount != 21 || len(review.Operations) != maxTurnReviewDetails || review.VerificationCount != 20 || len(review.Verifications) != maxTurnReviewDetails {
		t.Fatalf("unbounded details: operations %d/%d verifications %d/%d", review.OperationCount, len(review.Operations), review.VerificationCount, len(review.Verifications))
	}
	if review.Verifications[0].Evidence.EventID != "unresolved" {
		t.Fatal("detail limit hid unresolved failure")
	}
	verification := findReviewCheck(t, review, "verification")
	if len(verification.Evidence) > maxTurnReviewEvidence || verification.Evidence[0].EventID != "unresolved" {
		t.Fatalf("check limit hid deciding failure: %+v", verification)
	}
	seenMutation := false
	for _, evidence := range verification.Evidence {
		seenMutation = seenMutation || evidence.EventID == "last-mutation"
	}
	if !seenMutation {
		t.Fatal("check limit hid latest modification")
	}
}

func TestTurnReviewMutationAfterVerificationMatrix(t *testing.T) {
	for _, tc := range []struct {
		name          string
		before, after string
		state         model.OperationState
		verifyAgain   bool
		want          ReviewStatus
	}{
		{"same file changed", "one.go", "one.go", model.Succeeded, false, ReviewMissingEvidence},
		{"different file changed", "one.go", "two.go", model.Succeeded, false, ReviewMissingEvidence},
		{"change result unknown", "one.go", "one.go", model.Unknown, false, ReviewMissingEvidence},
		{"change still running", "one.go", "one.go", model.Pending, false, ReviewWaiting},
		{"change failed", "one.go", "one.go", model.Failed, false, ReviewFailed},
		{"verified after latest change", "one.go", "two.go", model.Succeeded, true, ReviewVerified},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events := []model.Event{
				reviewTouchEvent("first-change", 1, "Edit", tc.before, model.PathWrite, model.Succeeded, time.Time{}),
				reviewExecutionEvent("verification", "turn-a", 2, "go test ./...", model.Succeeded),
				reviewTouchEvent("later-change", 3, "Edit", tc.after, model.PathWrite, tc.state, time.Time{}),
			}
			if tc.verifyAgain {
				events = append(events, reviewExecutionEvent("latest-verification", "turn-a", 4, "go test ./...", model.Succeeded))
			}
			// Source order, not slice order or timestamps, defines this check.
			events[0], events[len(events)-1] = events[len(events)-1], events[0]
			review := ComputeTurnReviews(model.Session{Turns: []model.Turn{{ID: "turn-a", Status: "completed"}}, Events: events})[0]
			if review.Status != tc.want {
				t.Fatalf("status=%q, want %q", review.Status, tc.want)
			}
		})
	}
}
