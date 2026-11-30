package guardrails

import (
	"math"
	"testing"

	"github.com/amlun/agentlens/internal/model"
)

func TestClaudeNormalizedInputDoesNotPriceCacheCreationTwice(t *testing.T) {
	u := model.Usage{Input: 200, CachedInput: 100, CacheWrite: 80, Output: 20, Basis: "claude_message_usage"}
	est := EstimateCost(u, 1)
	want := (20*rateInputUSD + 100*rateCachedUSD + 80*rateCacheWriteUSD + 20*rateOutputUSD) / 1_000_000.0
	if math.Abs(est.TotalUSD-want) > 1e-12 || est.CacheHitRatio != 0.5 {
		t.Fatalf("cost: %+v want %f", est, want)
	}
}
