package analyze

import (
	"sort"
	"time"

	"github.com/amlun/agentlens/internal/model"
)

// ReviewStatus describes what the available log evidence supports.
type ReviewStatus string

const (
	ReviewVerified        ReviewStatus = "verified"
	ReviewFailed          ReviewStatus = "failed"
	ReviewWaiting         ReviewStatus = "waiting"
	ReviewMissingEvidence ReviewStatus = "missing_evidence"
	ReviewUnknown         ReviewStatus = "unknown"
)

// ReviewEvidence points to a canonical event and its source line.
type ReviewEvidence struct {
	EventID string
	Line    uint64
}

// ReviewCheck is one independently explainable part of a Turn review.
type ReviewCheck struct {
	ID            string
	Status        ReviewStatus
	Title         string
	Detail        string
	EvidenceCount int
	Evidence      []ReviewEvidence
}

const maxTurnReviewEvidence = 8

// TurnReview summarizes one model.Turn. Turns are never joined by matching
// objectives; each result is based only on events carrying that TurnID.
type TurnReview struct {
	TurnID    string
	Objective string
	// MessageCount counts canonical user and assistant message events. Some
	// adapters may project multiple events from one source record.
	MessageCount      int
	Status            ReviewStatus
	Summary           string
	StartedAt         time.Time
	EndedAt           time.Time
	Checks            []ReviewCheck
	FileCount         int
	Files             []ReviewFile
	VerificationCount int
	Verifications     []ReviewVerification
	OperationCount    int
	Operations        []ReviewOperation
}

// ComputeTurnReviews derives evidence-backed review states for each Turn. It
// does not treat a successful tool call or missing output as a passed check.
func ComputeTurnReviews(s model.Session) []TurnReview {
	if len(s.Turns) == 0 {
		return nil
	}
	byTurn := make(map[string][]model.Event, len(s.Turns))
	for _, event := range s.Events {
		if event.TurnID != "" {
			byTurn[event.TurnID] = append(byTurn[event.TurnID], event)
		}
	}
	reviews := make([]TurnReview, 0, len(s.Turns))
	for _, turn := range s.Turns {
		events := byTurn[turn.ID]
		reviews = append(reviews, reviewTurn(s, turn, events))
	}
	return reviews
}

func reviewTurn(session model.Session, turn model.Turn, events []model.Event) TurnReview {
	ordered := append([]model.Event(nil), events...)
	allSequences, allLines := true, true
	for _, event := range ordered {
		allSequences = allSequences && event.Sequence != 0
		allLines = allLines && event.Source.Line != 0
	}
	if allSequences {
		sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].Sequence < ordered[j].Sequence })
	} else if allLines {
		sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].Source.Line < ordered[j].Source.Line })
	}
	objective := ObjectiveText(firstTurnMessage(ordered), ObjectiveSessionLimit)
	messageCount := 0
	for _, event := range ordered {
		if event.Type == model.UserMessage || event.Type == model.AssistantMessage {
			messageCount++
		}
	}
	turnSession := session
	turnSession.Turns, turnSession.Events = []model.Turn{turn}, ordered
	digest := ComputeDigest(turnSession)

	mutations, verifications, failedVerifications := newReviewEvidenceSet(), newReviewEvidenceSet(), newReviewEvidenceSet()
	incomplete, incompleteVerifications := newReviewEvidenceSet(), newReviewEvidenceSet()
	completedTools, unknownOps, parseIssues := newReviewEvidenceSet(), newReviewEvidenceSet(), newReviewEvidenceSet()
	var lastMutation, lastPassedVerify int = -1, -1
	for i, event := range ordered {
		if event.Type == model.ParseWarning {
			parseIssues.addEvent(event)
		}
		if event.Type != model.ToolEvent || event.Tool == nil || event.Tool.Name == "" {
			continue
		}
		category := ClassifyTool(event.Tool)
		if category == CategoryMutate || hasMutationTouch(event.Tool) {
			mutations.addEvent(event)
			lastMutation = i
		}
		if category == CategoryVerify {
			verifications.addEvent(event)
			if executionSucceeded(event) {
				lastPassedVerify = i
			} else if operationFailed(event) {
				failedVerifications.addEvent(event)
			}
		}
		if toolStillRunning(event.Tool) {
			incomplete.addEvent(event)
			if category == CategoryVerify {
				incompleteVerifications.addEvent(event)
			}
		} else if event.Tool.State == model.Succeeded || event.Tool.State == model.Failed {
			if event.Tool.Outcome == nil || event.Tool.Outcome.OperationState() != model.Unknown {
				completedTools.addEvent(event)
			} else {
				unknownOps.addEvent(event)
			}
		} else {
			unknownOps.addEvent(event)
		}
	}

	verificationStatus, verificationDetail := ReviewUnknown, "没有足够的验证记录"
	unresolvedVerification := false
	unresolvedVerificationEvidence := newReviewEvidenceSet()
	for _, failure := range digest.Failures {
		if failure.Category == CategoryVerify && !failure.Resolved {
			unresolvedVerification = true
			unresolvedVerificationEvidence.add(ReviewEvidence{EventID: failure.EventID, Line: failure.Line})
		}
	}
	switch {
	case unresolvedVerification:
		verificationStatus, verificationDetail = ReviewFailed, "存在尚未恢复的验证失败"
	case len(incompleteVerifications.items) > 0:
		verificationStatus, verificationDetail = ReviewWaiting, "验证调用仍在等待结果"
	case len(verifications.items) == 0 && len(mutations.items) > 0:
		verificationStatus, verificationDetail = ReviewMissingEvidence, "有文件修改，但没有记录验证命令"
	case len(failedVerifications.items) > 0 && lastPassedVerify < 0:
		verificationStatus, verificationDetail = ReviewFailed, "记录到验证命令，但没有明确的成功结果"
	case len(verifications.items) > 0 && lastPassedVerify < 0:
		verificationStatus, verificationDetail = ReviewMissingEvidence, "验证命令缺少可确认的执行结果"
	case lastPassedVerify >= 0 && lastMutation > lastPassedVerify:
		verificationStatus, verificationDetail = ReviewMissingEvidence, "成功验证后又有文件修改"
	case lastPassedVerify >= 0:
		verificationStatus, verificationDetail = ReviewVerified, "有明确成功结果的验证命令"
	case len(mutations.items) > 0:
		verificationStatus, verificationDetail = ReviewMissingEvidence, "文件修改后的验证证据不完整"
	}
	verificationEvidence := appendEvidenceRefs(nil, verifications.items...)
	verificationPriority := appendEvidenceRefs(nil, latestEvidence(unresolvedVerificationEvidence.items)...)
	if lastMutation > lastPassedVerify {
		verificationPriority = appendEvidenceRefs(verificationPriority, latestEvidence(mutations.items)...)
	}
	verificationPriority = appendEvidenceRefs(verificationPriority, latestEvidence(verifications.items)...)
	verificationPriority = appendEvidenceRefs(verificationPriority, unresolvedVerificationEvidence.items...)
	if lastMutation >= 0 && (lastPassedVerify < 0 || lastMutation > lastPassedVerify) {
		verificationEvidence = appendEvidenceRefs(verificationEvidence, mutations.items...)
	}

	failureEvidence := newReviewEvidenceSet()
	unresolvedFailureEvidence := newReviewEvidenceSet()
	for _, failure := range digest.Failures {
		failureEvidence.add(ReviewEvidence{EventID: failure.EventID, Line: failure.Line})
		if !failure.Resolved {
			unresolvedFailureEvidence.add(ReviewEvidence{EventID: failure.EventID, Line: failure.Line})
		}
		if failure.Resolved && failure.ResolvedByEventID != "" {
			failureEvidence.add(ReviewEvidence{EventID: failure.ResolvedByEventID, Line: failure.ResolvedLine})
		}
	}
	if turn.Status == "failed" {
		for _, event := range ordered {
			if event.Type == model.Lifecycle {
				failureEvidence.addEvent(event)
			}
		}
	}
	failureStatus, failureDetail := ReviewUnknown, "没有记录失败"
	switch {
	case len(incomplete.items) > 0:
		failureStatus, failureDetail = ReviewWaiting, "任务中仍有调用等待结果"
	case digest.UnresolvedFailures > 0 || turn.Status == "failed":
		failureStatus, failureDetail = ReviewFailed, "存在尚未恢复的失败记录"
	case digest.ResolvedFailures > 0:
		failureStatus, failureDetail = ReviewVerified, "失败后记录到后续恢复结果"
	}

	changeStatus, changeDetail := ReviewUnknown, "没有可确认的文件修改"
	if len(mutations.items) > 0 && verificationStatus == ReviewVerified {
		changeStatus, changeDetail = ReviewVerified, "修改后有成功验证"
	} else if len(mutations.items) > 0 {
		changeStatus, changeDetail = ReviewMissingEvidence, "记录到文件修改，验证尚未闭环"
	}
	if len(unknownOps.items) > 0 {
		changeStatus, changeDetail = ReviewMissingEvidence, "部分工具调用的结果未知"
	}

	checks := []ReviewCheck{
		newReviewCheck("verification", verificationStatus, "验证", verificationDetail, verificationEvidence, verificationPriority...),
		newReviewCheck("changes", changeStatus, "文件修改", changeDetail, mutations.items, latestEvidence(mutations.items)...),
		newReviewCheck("failures", failureStatus, "失败与恢复", failureDetail, failureEvidence.items, appendEvidenceRefs(unresolvedFailureEvidence.items, latestEvidence(failureEvidence.items)...)...),
	}
	if len(incomplete.items) > 0 {
		checks = append(checks, newReviewCheck("tool_results", ReviewWaiting, "工具结果", "部分工具调用尚未完成", incomplete.items, latestEvidence(incomplete.items)...))
	} else if len(unknownOps.items) > 0 {
		checks = append(checks, newReviewCheck("tool_results", ReviewMissingEvidence, "工具结果", "部分调用没有可确认的结果", unknownOps.items, latestEvidence(unknownOps.items)...))
	} else if len(completedTools.items) > 0 {
		checks = append(checks, newReviewCheck("tool_results", ReviewVerified, "工具结果", "工具调用均有明确的完成状态", completedTools.items, latestEvidence(completedTools.items)...))
	} else {
		checks = append(checks, newReviewCheck("tool_results", ReviewUnknown, "工具结果", "没有足够信息判断工具结果覆盖情况", nil))
	}
	if len(parseIssues.items) > 0 {
		checks = append(checks, newReviewCheck("parsing", ReviewMissingEvidence, "日志解析", "此任务包含解析警告，部分证据可能不可用", parseIssues.items, latestEvidence(parseIssues.items)...))
	}

	status, summary := summarizeTurnReview(turn, verificationStatus, digest, incomplete.items, unknownOps.items, parseIssues.items, len(mutations.items))
	review := TurnReview{TurnID: turn.ID, Objective: objective, MessageCount: messageCount, Status: status, Summary: summary, StartedAt: turn.StartedAt, EndedAt: turn.EndedAt, Checks: checks}
	populateTurnReviewDetails(&review, turnSession, digest)
	return review
}

func summarizeTurnReview(turn model.Turn, verification ReviewStatus, digest Digest, incomplete, unknownOps, parseIssues []ReviewEvidence, mutationCount int) (ReviewStatus, string) {
	if turn.Status == "failed" {
		return ReviewFailed, "任务记录为失败"
	}
	if len(incomplete) > 0 || turn.Status == "running" {
		return ReviewWaiting, "任务仍在进行或等待工具结果"
	}
	if digest.UnresolvedFailures > 0 {
		return ReviewFailed, "存在尚未恢复的失败记录"
	}
	if len(unknownOps) > 0 || len(parseIssues) > 0 {
		return ReviewMissingEvidence, "任务包含结果未知或解析不完整的记录"
	}
	if turn.Status == "unknown" || turn.Status == "aborted" {
		return ReviewUnknown, "现有日志不足以确定任务结果"
	}
	if verification == ReviewVerified {
		return ReviewVerified, "有明确成功的验证记录"
	}
	if mutationCount > 0 || len(unknownOps) > 0 {
		return ReviewMissingEvidence, "部分修改或工具结果缺少验证证据"
	}
	return ReviewUnknown, "没有足够证据判断任务结果"
}

func firstTurnMessage(events []model.Event) string {
	for _, event := range events {
		if event.Type == model.UserMessage && ObjectiveText(event.Text, ObjectiveSessionLimit) != "" {
			return event.Text
		}
	}
	return ""
}

func toolStillRunning(tool *model.ToolOperation) bool {
	if tool == nil {
		return false
	}
	if tool.State == model.Pending {
		return true
	}
	for outcome := tool.Outcome; outcome != nil; outcome = outcome.Execution {
		if outcome.Phase == model.PhaseRunning || outcome.Phase == model.PhaseAccepted {
			return true
		}
	}
	return false
}

func operationFailed(event model.Event) bool {
	if event.Tool == nil {
		return false
	}
	if event.Tool.State == model.Failed {
		return true
	}
	return event.Tool.Outcome != nil && event.Tool.Outcome.OperationState() == model.Failed
}

func hasMutationTouch(tool *model.ToolOperation) bool {
	for _, touch := range touchesOf(tool) {
		if touch.Direction == model.PathWrite || touch.Direction == model.PathDelete {
			return true
		}
	}
	return false
}

func appendEvidence(dst []ReviewEvidence, event model.Event) []ReviewEvidence {
	for _, current := range dst {
		if current.EventID == event.ID && current.Line == event.Source.Line {
			return dst
		}
	}
	return append(dst, ReviewEvidence{EventID: event.ID, Line: event.Source.Line})
}

func appendEvidenceRefs(dst []ReviewEvidence, events ...ReviewEvidence) []ReviewEvidence {
	seen := make(map[ReviewEvidence]struct{}, len(dst)+len(events))
	for _, event := range dst {
		seen[event] = struct{}{}
	}
	for _, event := range events {
		if _, exists := seen[event]; !exists {
			dst = append(dst, event)
			seen[event] = struct{}{}
		}
	}
	return dst
}

type reviewEvidenceSet struct {
	items []ReviewEvidence
	seen  map[ReviewEvidence]struct{}
}

func newReviewEvidenceSet() reviewEvidenceSet {
	return reviewEvidenceSet{seen: map[ReviewEvidence]struct{}{}}
}

func (s *reviewEvidenceSet) addEvent(event model.Event) { s.add(reviewEvidence(event)) }

func (s *reviewEvidenceSet) add(evidence ReviewEvidence) {
	if _, exists := s.seen[evidence]; !exists {
		s.seen[evidence] = struct{}{}
		s.items = append(s.items, evidence)
	}
}

func latestEvidence(evidence []ReviewEvidence) []ReviewEvidence {
	if len(evidence) == 0 {
		return nil
	}
	return []ReviewEvidence{evidence[len(evidence)-1]}
}

func newReviewCheck(id string, status ReviewStatus, title, detail string, evidence []ReviewEvidence, priority ...ReviewEvidence) ReviewCheck {
	all := appendEvidenceRefs(nil, evidence...)
	selected := make([]ReviewEvidence, 0, min(maxTurnReviewEvidence, len(all)))
	for _, item := range priority {
		selected = appendEvidenceRefs(selected, item)
		if len(selected) == maxTurnReviewEvidence {
			break
		}
	}
	for i := len(all) - 1; i >= 0 && len(selected) < maxTurnReviewEvidence; i-- {
		selected = appendEvidenceRefs(selected, all[i])
	}
	return ReviewCheck{ID: id, Status: status, Title: title, Detail: detail, EvidenceCount: len(all), Evidence: selected}
}
