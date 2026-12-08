package analyze

import (
	"fmt"
	"testing"

	"github.com/amlun/agentlens/internal/model"
)

func BenchmarkComputeTurnReviews(b *testing.B) {
	for _, count := range []int{1000, 10000} {
		b.Run(fmt.Sprintf("events-%d", count), func(b *testing.B) {
			session := model.Session{ID: "synthetic-benchmark", CWD: "/synthetic/repository", Turns: []model.Turn{{ID: "synthetic-turn", Status: "completed"}}}
			for index := 0; index < count; index++ {
				session.Events = append(session.Events, reviewExecutionEvent(fmt.Sprintf("event-%d", index), "synthetic-turn", uint64(index+1), "go test ./...", model.Succeeded))
			}
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				result := ComputeTurnReviews(session)
				if len(result) != 1 || result[0].VerificationCount != count {
					b.Fatal("incomplete synthetic review")
				}
			}
		})
	}
}

func BenchmarkComputeDigestRecovery(b *testing.B) {
	for _, count := range []int{1000, 10000} {
		b.Run(fmt.Sprintf("turns-%d", count), func(b *testing.B) {
			session := model.Session{ID: "synthetic-recovery", CWD: "/synthetic/repository"}
			for index := 0; index < count; index++ {
				turnID := fmt.Sprintf("task-%d", index)
				session.Turns = append(session.Turns, model.Turn{ID: turnID, CWD: fmt.Sprintf("/synthetic/repository-%d", index%128), Status: "completed"})
				session.Events = append(session.Events,
					reviewExecutionEvent(fmt.Sprintf("failed-%d", index), turnID, uint64(2*index+1), "go test ./pkg/example", model.Failed),
					reviewExecutionEvent(fmt.Sprintf("success-%d", index), turnID, uint64(2*index+2), "go test ./...", model.Succeeded),
				)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				result := ComputeDigest(session)
				if result.ResolvedFailures != count || result.UnresolvedFailures != 0 || result.TotalTools != count*2 {
					b.Fatal("incomplete synthetic recovery")
				}
			}
		})
	}
}
