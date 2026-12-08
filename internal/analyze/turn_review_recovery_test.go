package analyze

import (
	"testing"

	"github.com/amlun/agentlens/internal/model"
)

func TestTurnReviewWaitsForNestedExecution(t *testing.T) {
	for _, phase := range []model.OutcomePhase{model.PhaseRunning, model.PhaseAccepted} {
		for _, depth := range []int{1, 2} {
			t.Run(string(phase)+string(rune('0'+depth)), func(t *testing.T) {
				outer := reviewExecutionEvent("script", "turn-a", 1, "go test ./...", model.Succeeded)
				outer.Tool.Outcome = &model.ToolOutcome{Kind: model.OutcomeTool, Phase: model.PhaseFinished, State: model.Succeeded, Complete: true, EvidenceKind: model.EvidenceToolResult}
				child := &model.ToolOutcome{Kind: model.OutcomeExecution, Phase: phase, State: model.Unknown}
				if depth == 2 {
					child = &model.ToolOutcome{Kind: model.OutcomeTool, Phase: model.PhaseFinished, State: model.Succeeded, Complete: true, Execution: child}
				}
				outer.Tool.Outcome.Execution = child
				passed := reviewExecutionEvent("later-verification", "turn-a", 2, "go test ./...", model.Succeeded)
				review := ComputeTurnReviews(model.Session{Turns: []model.Turn{{ID: "turn-a", Status: "completed"}}, Events: []model.Event{outer, passed}})[0]
				if review.Status != ReviewWaiting || findReviewCheck(t, review, "tool_results").Status != ReviewWaiting || findReviewCheck(t, review, "verification").Status != ReviewWaiting {
					t.Fatalf("nested process was treated as complete: %+v", review)
				}
				if review.Operations[0].State != model.Pending || review.Verifications[0].Status != ReviewWaiting {
					t.Fatalf("nested process detail disagrees: %+v / %+v", review.Operations[0], review.Verifications[0])
				}
			})
		}
	}
}

func TestTurnReviewRecoveryRequiresSameDirectory(t *testing.T) {
	for _, tc := range []struct {
		name, failedCWD, successCWD, failedCommand, successCommand string
		wantRecovered                                              bool
	}{
		{"same directory", "/synthetic/one", "/synthetic/one", "go test ./...", "go test ./...", true},
		{"different directory", "/synthetic/one", "/synthetic/two", "go test ./...", "go test ./...", false},
		{"same lexical directory", "/synthetic/one/../two/", "/synthetic/two", "go test ./...", "go test ./...", true},
		{"explicit unknown cwd", "", "/synthetic/one", "go test ./...", "go test ./...", false},
		{"same package recovered in directory", "/synthetic/one", "/synthetic/one", "go test ./pkg/example", "go test ./...", true},
		{"package success in other directory", "/synthetic/one", "/synthetic/two", "go test ./pkg/example", "go test ./...", false},
		{"same cd request", "/synthetic", "/synthetic", "cd one && go test ./...", "cd one && go test ./...", true},
		{"different cd requests", "/synthetic", "/synthetic", "cd one && go test ./...", "cd two && go test ./...", false},
		{"different quoted directory whitespace", "/synthetic", "/synthetic", "cd 'one  two' && go test ./...", "cd 'one two' && go test ./...", false},
		{"cd and parent directory", "/synthetic", "/synthetic", "cd one && go test ./...", "go test ./...", false},
		{"cd and different package run", "/synthetic", "/synthetic", "cd one && go test ./pkg/example", "cd two && go test ./...", false},
		{"same cd in different cwd", "/synthetic/one", "/synthetic/two", "cd nested && go test ./...", "cd nested && go test ./...", false},
		{"different pushd requests", "/synthetic", "/synthetic", "pushd one && go test ./...", "pushd two && go test ./...", false},
		{"different popd requests", "/synthetic", "/synthetic", "popd && go test ./...", "go test ./...", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			failed := reviewExecutionEvent("failed", "turn-a", 1, tc.failedCommand, model.Failed)
			passed := reviewExecutionEvent("passed", "turn-a", 2, tc.successCommand, model.Succeeded)
			failed.Context, passed.Context = &model.EventContext{CWD: tc.failedCWD}, &model.EventContext{CWD: tc.successCWD}
			session := model.Session{CWD: "/synthetic/final-cwd", Turns: []model.Turn{{ID: "turn-a", CWD: "/synthetic/turn-cwd", Status: "completed"}}, Events: []model.Event{failed, passed}}
			review := ComputeTurnReviews(session)[0]
			wantStatus := ReviewFailed
			if tc.wantRecovered {
				wantStatus = ReviewVerified
			}
			if review.Status != wantStatus || findReviewCheck(t, review, "verification").Status != wantStatus || findReviewCheck(t, review, "failures").Status != wantStatus {
				t.Fatalf("recovery statuses disagree: %+v", review)
			}
			if (review.Operations[0].RecoveredBy != nil) != tc.wantRecovered {
				t.Fatalf("incorrect recovery reference: %+v", review.Operations[0])
			}
			if !tc.wantRecovered && review.Operations[1].RetryOf != nil {
				t.Fatalf("different directory was called a retry: %+v", review.Operations[1])
			}
			digest := ComputeDigest(session)
			if len(digest.Failures) != 1 || digest.Failures[0].Resolved != tc.wantRecovered || digest.ResolvedFailures+digest.UnresolvedFailures != 1 {
				t.Fatalf("session aggregate and Turn review disagree: %+v", digest)
			}
		})
	}
}

func TestTurnReviewSelectsRecoveryFromMatchingDirectory(t *testing.T) {
	for _, command := range []string{"go test ./...", "cat synthetic.txt"} {
		t.Run(command, func(t *testing.T) {
			failed := reviewExecutionEvent("failed", "turn-a", 1, command, model.Failed)
			other := reviewExecutionEvent("other-directory", "turn-a", 2, command, model.Succeeded)
			recovered := reviewExecutionEvent("same-directory", "turn-a", 3, command, model.Succeeded)
			failed.Context, other.Context, recovered.Context = &model.EventContext{CWD: "/synthetic/one"}, &model.EventContext{CWD: "/synthetic/two"}, &model.EventContext{CWD: "/synthetic/one"}
			recovered.Tool.ResultLine = 4
			session := model.Session{Turns: []model.Turn{{ID: "turn-a", Status: "completed"}}, Events: []model.Event{failed, other}}
			if review := ComputeTurnReviews(session)[0]; review.Status != ReviewFailed || review.Operations[0].RecoveredBy != nil {
				t.Fatalf("other directory recovered failure: %+v", review)
			}
			if digest := ComputeDigest(session); digest.UnresolvedFailures != 1 || digest.ResolvedFailures != 0 {
				t.Fatalf("other directory recovered session failure: %+v", digest)
			}
			session.Events = append(session.Events, recovered)
			review := ComputeTurnReviews(session)[0]
			ref := review.Operations[0].RecoveredBy
			if ref == nil || ref.EventID != recovered.ID || ref.Line != 4 || findReviewCheck(t, review, "failures").Status != ReviewVerified {
				t.Fatalf("matching directory recovery lost: %+v", review)
			}
			if digest := ComputeDigest(session); digest.ResolvedFailures != 1 || digest.Failures[0].ResolvedByEventID != recovered.ID || digest.Failures[0].ResolvedLine != 4 {
				t.Fatalf("matching directory recovery lost from session: %+v", digest)
			}
		})
	}
}
