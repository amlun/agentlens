package bindings

import "github.com/amlun/agentlens/internal/analyze"

type TurnReviewFile struct {
	Path                 string             `json:"path"`
	ResourceKey          string             `json:"resourceKey"`
	ResolvedPath         string             `json:"resolvedPath,omitempty"`
	Reads                int                `json:"reads"`
	Writes               int                `json:"writes"`
	Deletes              int                `json:"deletes"`
	Unknowns             int                `json:"unknowns"`
	LastTouchedAt        string             `json:"lastTouchedAt,omitempty"`
	LastModifiedAt       string             `json:"lastModifiedAt,omitempty"`
	LastEvidence         TurnReviewEvidence `json:"lastEvidence"`
	LastModifiedEvidence TurnReviewEvidence `json:"lastModifiedEvidence"`
}

type TurnReviewVerificationScope struct {
	Kind     string   `json:"kind"`
	Targets  []string `json:"targets,omitempty"`
	Narrowed bool     `json:"narrowed,omitempty"`
}

type TurnReviewVerification struct {
	Evidence        TurnReviewEvidence          `json:"evidence"`
	ResultEvidence  []TurnReviewEvidence        `json:"resultEvidence,omitempty"`
	Command         string                      `json:"command"`
	Family          string                      `json:"family,omitempty"`
	CWD             string                      `json:"cwd,omitempty"`
	Status          string                      `json:"status"`
	ExitCode        *int64                      `json:"exitCode,omitempty"`
	Output          string                      `json:"output,omitempty"`
	OutputTruncated bool                        `json:"outputTruncated,omitempty"`
	Scope           TurnReviewVerificationScope `json:"scope"`
}

type TurnReviewOperation struct {
	Evidence       TurnReviewEvidence   `json:"evidence"`
	ResultEvidence []TurnReviewEvidence `json:"resultEvidence,omitempty"`
	ToolName       string               `json:"toolName"`
	Command        string               `json:"command,omitempty"`
	Category       string               `json:"category"`
	State          string               `json:"state"`
	RetryOf        *TurnReviewEvidence  `json:"retryOf,omitempty"`
	RecoveredBy    *TurnReviewEvidence  `json:"recoveredBy,omitempty"`
}

func reviewEvidenceDTO(value analyze.ReviewEvidence) TurnReviewEvidence {
	return TurnReviewEvidence{EventID: value.EventID, Line: value.Line}
}

func reviewEvidenceDTOs(values []analyze.ReviewEvidence) []TurnReviewEvidence {
	if len(values) == 0 {
		return nil
	}
	out := make([]TurnReviewEvidence, len(values))
	for index, value := range values {
		out[index] = reviewEvidenceDTO(value)
	}
	return out
}

func optionalReviewEvidenceDTO(value *analyze.ReviewEvidence) *TurnReviewEvidence {
	if value == nil {
		return nil
	}
	out := reviewEvidenceDTO(*value)
	return &out
}

func populateTurnReviewDetails(out *TurnReview, review analyze.TurnReview) {
	out.FileCount, out.VerificationCount, out.OperationCount = review.FileCount, review.VerificationCount, review.OperationCount
	for _, file := range review.Files {
		out.Files = append(out.Files, TurnReviewFile{
			Path: abbreviate(file.Path), ResourceKey: file.ResourceKey, ResolvedPath: abbreviate(file.ResolvedPath),
			Reads: file.Reads, Writes: file.Writes, Deletes: file.Deletes, Unknowns: file.Unknowns,
			LastTouchedAt: formatTime(file.LastTouchedAt), LastModifiedAt: formatTime(file.LastModifiedAt),
			LastEvidence: reviewEvidenceDTO(file.LastEvidence), LastModifiedEvidence: reviewEvidenceDTO(file.LastModifiedEvidence),
		})
	}
	for _, verification := range review.Verifications {
		item := TurnReviewVerification{
			Evidence: reviewEvidenceDTO(verification.Evidence), ResultEvidence: reviewEvidenceDTOs(verification.ResultEvidence),
			Command: abbreviate(verification.Command), Family: verification.Family, CWD: abbreviate(verification.CWD), Status: string(verification.Status),
			Output: abbreviate(verification.Output), OutputTruncated: verification.OutputTruncated,
			Scope: TurnReviewVerificationScope{Kind: verification.Scope.Kind, Narrowed: verification.Scope.Narrowed},
		}
		for _, target := range verification.Scope.Targets {
			item.Scope.Targets = append(item.Scope.Targets, abbreviate(target))
		}
		if verification.ExitCode != nil {
			code := *verification.ExitCode
			item.ExitCode = &code
		}
		out.Verifications = append(out.Verifications, item)
	}
	for _, operation := range review.Operations {
		out.Operations = append(out.Operations, TurnReviewOperation{
			Evidence: reviewEvidenceDTO(operation.Evidence), ResultEvidence: reviewEvidenceDTOs(operation.ResultEvidence),
			ToolName: operation.ToolName, Command: abbreviate(operation.Command), Category: operation.Category, State: string(operation.State),
			RetryOf: optionalReviewEvidenceDTO(operation.RetryOf), RecoveredBy: optionalReviewEvidenceDTO(operation.RecoveredBy),
		})
	}
}
