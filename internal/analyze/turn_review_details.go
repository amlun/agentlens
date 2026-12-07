package analyze

import (
	"sort"
	"strings"
	"time"

	"github.com/amlun/agentlens/internal/model"
)

const (
	maxTurnReviewDetails = 8
	maxTurnReviewOutput  = 1200
)

// ReviewFile counts logged path touches, not inferred filesystem changes.
// LastModifiedAt is set only for a successful write/delete with a logged time.
type ReviewFile struct {
	Path, ResourceKey, ResolvedPath    string
	Reads, Writes, Deletes, Unknowns   int
	LastTouchedAt, LastModifiedAt      time.Time
	LastEvidence, LastModifiedEvidence ReviewEvidence
}

// ReviewVerificationScope describes command arguments, not measured code or
// test coverage. Repository means a recursive target rooted at the command cwd.
type ReviewVerificationScope struct {
	Kind     string
	Targets  []string
	Narrowed bool
}

type ReviewVerification struct {
	Evidence             ReviewEvidence
	ResultEvidence       []ReviewEvidence
	Command, Family, CWD string
	Status               ReviewStatus
	ExitCode             *int64
	Output               string
	OutputTruncated      bool
	Scope                ReviewVerificationScope
}

// RetryOf is present only after an earlier failed operation with the same
// normalized request. Recovery is restricted to the same logged directory.
type ReviewOperation struct {
	Evidence                    ReviewEvidence
	ResultEvidence              []ReviewEvidence
	ToolName, Command, Category string
	State                       model.OperationState
	RetryOf, RecoveredBy        *ReviewEvidence
}

func populateTurnReviewDetails(review *TurnReview, session model.Session, digest Digest) {
	files := reviewFiles(session)
	review.FileCount = len(files)
	if len(files) > maxTurnReviewDetails {
		files = files[:maxTurnReviewDetails]
	}
	review.Files = files

	failures := make(map[string]FailureDiagnostic, len(digest.Failures))
	for _, failure := range digest.Failures {
		failures[failure.EventID] = failure
	}
	var operations []ReviewOperation
	var verifications []ReviewVerification
	var operationPriorities, verificationPriorities []int
	priorFailures := map[string]ReviewEvidence{}
	directories := newWorkingDirectories(session)
	for _, event := range session.Events {
		tool := event.Tool
		if event.Type != model.ToolEvent || tool == nil || tool.Name == "" {
			continue
		}
		state := reviewOperationState(event)
		operation := ReviewOperation{
			Evidence: reviewEvidence(event), ResultEvidence: reviewResultEvidence(event),
			ToolName: tool.Name, Command: displayCommand(tool), Category: ClassifyTool(tool), State: state,
		}
		context, cwd := recoveryDirectory(directories.cwdOf(event), event)
		key := reviewRetryKey(context, event)
		if previous, exists := priorFailures[key]; key != "" && exists {
			previous := previous
			operation.RetryOf = &previous
		}
		if key != "" {
			if state == model.Failed {
				priorFailures[key] = operation.Evidence
			} else if state == model.Succeeded {
				delete(priorFailures, key)
			}
		}
		failure, failed := failures[event.ID]
		if failed && failure.Resolved {
			operation.RecoveredBy = &ReviewEvidence{EventID: failure.ResolvedByEventID, Line: failure.ResolvedLine}
		}
		priority := reviewDetailPriority(state, failed && failure.Resolved)
		operations = append(operations, operation)
		operationPriorities = append(operationPriorities, priority)
		if operation.Category != CategoryVerify {
			continue
		}
		output, truncated := reviewOutput(tool.Output)
		verification := ReviewVerification{
			Evidence: operation.Evidence, ResultEvidence: append([]ReviewEvidence(nil), operation.ResultEvidence...),
			Command: commandOf(tool), Family: verifyFamily(commandOf(tool)), CWD: cwd,
			Status: reviewVerificationStatus(event), ExitCode: reviewExitCode(tool.Outcome),
			Output: output, OutputTruncated: truncated, Scope: reviewVerificationScope(commandOf(tool)),
		}
		verifications = append(verifications, verification)
		verificationPriorities = append(verificationPriorities, priority)
	}
	review.OperationCount, review.VerificationCount = len(operations), len(verifications)
	review.Operations = retainReviewDetails(operations, operationPriorities)
	review.Verifications = retainReviewDetails(verifications, verificationPriorities)
}

func reviewFiles(session model.Session) []ReviewFile {
	resolver := model.NewPathResolver(session)
	type fileState struct {
		file ReviewFile
		last int
	}
	byResource := map[string]*fileState{}
	for index, event := range session.Events {
		if event.Type != model.ToolEvent || event.Tool == nil || event.Tool.Name == "" {
			continue
		}
		seen := map[string]bool{}
		for _, touch := range touchesOf(event.Tool) {
			ref := resolver.Resolve(event, touch)
			key := ref.Key + "\x00" + string(touch.Direction)
			if seen[key] {
				continue
			}
			seen[key] = true
			state := byResource[ref.Key]
			if state == nil {
				state = &fileState{file: ReviewFile{ResourceKey: ref.Key, ResolvedPath: ref.ResolvedPath}}
				byResource[ref.Key] = state
			}
			file := &state.file
			file.Path, file.LastTouchedAt, file.LastEvidence, state.last = touch.Path, event.Time, reviewEvidence(event), index
			switch touch.Direction {
			case model.PathRead:
				file.Reads++
			case model.PathWrite:
				file.Writes++
			case model.PathDelete:
				file.Deletes++
			default:
				file.Unknowns++
			}
			if (touch.Direction == model.PathWrite || touch.Direction == model.PathDelete) && operationSucceeded(event) {
				// A paired result establishes completion, but its timestamp is not
				// necessarily the request timestamp. Preserve that uncertainty.
				file.LastModifiedAt = reviewModificationTime(event)
				file.LastModifiedEvidence = reviewEvidence(event)
			}
		}
	}
	states := make([]*fileState, 0, len(byResource))
	for _, state := range byResource {
		states = append(states, state)
	}
	sort.Slice(states, func(i, j int) bool {
		left, right := states[i], states[j]
		leftModified, rightModified := left.file.Writes+left.file.Deletes > 0, right.file.Writes+right.file.Deletes > 0
		if leftModified != rightModified {
			return leftModified
		}
		if left.last != right.last {
			return left.last > right.last
		}
		return left.file.ResourceKey < right.file.ResourceKey
	})
	files := make([]ReviewFile, 0, len(states))
	for _, state := range states {
		files = append(files, state.file)
	}
	return files
}

func reviewModificationTime(event model.Event) time.Time {
	if event.Tool.ResultLine > 0 && event.Tool.ResultLine != event.Source.Line {
		return time.Time{}
	}
	return event.Time
}

func reviewEvidence(event model.Event) ReviewEvidence {
	return ReviewEvidence{EventID: event.ID, Line: event.Source.Line}
}

func reviewResultEvidence(event model.Event) []ReviewEvidence {
	evidence := newReviewEvidenceSet()
	var collect func(*model.ToolOutcome)
	collect = func(outcome *model.ToolOutcome) {
		if outcome == nil {
			return
		}
		for _, ref := range outcome.EvidenceRefs {
			if ref.EventID != "" || ref.Line > 0 {
				evidence.add(ReviewEvidence{EventID: ref.EventID, Line: ref.Line})
			}
		}
		collect(outcome.Execution)
	}
	collect(event.Tool.Outcome)
	line := event.Tool.ResultSource.Line
	if line == 0 {
		line = event.Tool.ResultLine
	}
	if line > 0 {
		evidence.add(ReviewEvidence{EventID: event.ID, Line: line})
	} else if event.Tool.Outcome != nil {
		evidence.add(reviewEvidence(event))
	}
	if len(evidence.items) > maxTurnReviewEvidence {
		return evidence.items[len(evidence.items)-maxTurnReviewEvidence:]
	}
	return evidence.items
}

func reviewOperationState(event model.Event) model.OperationState {
	if operationFailed(event) {
		return model.Failed
	}
	if toolStillRunning(event.Tool) {
		return model.Pending
	}
	if operationSucceeded(event) {
		return model.Succeeded
	}
	return model.Unknown
}

func reviewVerificationStatus(event model.Event) ReviewStatus {
	switch reviewOperationState(event) {
	case model.Failed:
		return ReviewFailed
	case model.Pending:
		return ReviewWaiting
	}
	if executionSucceeded(event) {
		return ReviewVerified
	}
	return ReviewMissingEvidence
}

func reviewExitCode(outcome *model.ToolOutcome) *int64 {
	if outcome == nil {
		return nil
	}
	if outcome.Kind == model.OutcomeExecution && outcome.ExitCode != nil {
		code := *outcome.ExitCode
		return &code
	}
	return reviewExitCode(outcome.Execution)
}

func reviewRetryKey(context recoveryContext, event model.Event) string {
	key := recoveryKey(event.Tool)
	if isShellName(event.Tool.Name) {
		// Retain explicit cd prefixes: two commands in different directories
		// must not be presented as the same retried request.
		command := collapse(commandOf(event.Tool))
		if command != "" {
			key = "sh\x00" + command
		}
	}
	if key == "" {
		return ""
	}
	return context.cwd + "\x00" + context.directoryCommand + "\x00" + context.requestDirectory + "\x00" + key
}

func reviewVerificationScope(command string) ReviewVerificationScope {
	if verifyFamily(command) == "" {
		return ReviewVerificationScope{Kind: "unknown"}
	}
	segments := splitCommand(command)
	if len(segments) != 1 || segments[0].redirect {
		// A compound shell result does not establish coverage of each segment,
		// and a preceding cd changes the meaning of relative target arguments.
		return ReviewVerificationScope{Kind: "command"}
	}
	scope := verifyScopeOf(command)
	result := ReviewVerificationScope{Kind: "command", Targets: append([]string(nil), scope.Targets...), Narrowed: scope.Narrowed}
	if len(result.Targets) > 0 {
		result.Kind = "targets"
		return result
	}
	// Only an explicit Go recursive target supports the repository label.
	// Other runners may treat the same token as a filter or script argument.
	tokens := head(segments[0].tokens)
	if len(tokens) < 2 || baseName(tokens[0]) != "go" {
		return result
	}
	for index := 2; index < len(tokens); index++ {
		token := tokens[index]
		if strings.HasPrefix(token, "-") {
			flag, _, hasValue := strings.Cut(token, "=")
			if !hasValue && (verifyValueFlags[flag] || verifyNarrowFlags[flag]) {
				index++
			}
			continue
		}
		if token == "./..." || token == "..." {
			result.Kind = "repository"
			if result.Narrowed {
				result.Kind, result.Targets = "targets", []string{token}
			}
		}
	}
	return result
}

func reviewOutput(output string) (string, bool) {
	count, cut := 0, 0
	for index := range output {
		if count == maxTurnReviewOutput-1 {
			cut = index
		}
		if count == maxTurnReviewOutput {
			return output[:cut] + "…", true
		}
		count++
	}
	return output, false
}

func reviewDetailPriority(state model.OperationState, recovered bool) int {
	switch {
	case state == model.Failed && !recovered:
		return 0
	case state == model.Pending:
		return 1
	case state == model.Unknown:
		return 2
	case state == model.Failed:
		return 3
	default:
		return 4
	}
}

func retainReviewDetails[T any](items []T, priorities []int) []T {
	if len(items) <= maxTurnReviewDetails {
		return items
	}
	indexes := make([]int, len(items))
	for index := range indexes {
		indexes[index] = index
	}
	sort.Slice(indexes, func(i, j int) bool {
		left, right := indexes[i], indexes[j]
		if priorities[left] != priorities[right] {
			return priorities[left] < priorities[right]
		}
		return left > right
	})
	indexes = indexes[:maxTurnReviewDetails]
	sort.Ints(indexes)
	retained := make([]T, 0, len(indexes))
	for _, index := range indexes {
		retained = append(retained, items[index])
	}
	return retained
}
