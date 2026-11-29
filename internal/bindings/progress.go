package bindings

import (
	"slices"
	"time"

	"github.com/amlun/agentlens/internal/guardrails"
	"github.com/amlun/agentlens/internal/model"
	"github.com/amlun/agentlens/internal/session"
)

// Counters and source offsets aren't semantic changes. Unknown records,
// warnings, usage, turns and metadata can change conclusions even without an
// added timeline event, so they must invalidate reuse.
func analysisInputsChanged(a, b model.Session) bool {
	return a.ID != b.ID || a.Agent != b.Agent || a.Path != b.Path || a.CWD != b.CWD || a.Version != b.Version || a.Usage != b.Usage || a.Coverage.Unknown != b.Coverage.Unknown || !slices.Equal(a.Coverage.UnknownTypes, b.Coverage.UnknownTypes) || !slices.Equal(a.Turns, b.Turns) || !slices.Equal(a.Warnings, b.Warnings)
}

func (a *App) reuseProgress(job *indexJob) bool {
	if job.analysisRevision == 0 || job.watch == 0 || !job.hasVersion {
		return false
	}
	fp := guardrails.RulesFingerprint(a.rules())
	a.mu.Lock()
	p := a.prepared
	valid := a.cachedPath == job.path && a.watchEpoch == job.watch && !a.indexPause && !a.indexStop
	a.mu.Unlock()
	if !valid || p.path != job.path || p.watch != job.watch || p.analysisRevision != job.analysisRevision || p.fp != fp {
		return false
	}
	// Guard against an older snapshot accidentally moving the cached source back.
	if job.size < p.size || job.loaded.Position == nil {
		return false
	}
	job.ready = true
	job.fp = fp
	job.digest = p.digest
	job.eval = p.eval
	job.view = p.view
	job.sum = p.sum
	base := p.sum
	job.progressBase = &base
	job.view.Coverage.Records = job.loaded.Coverage.Records
	job.view.Coverage.Ignored = job.loaded.Coverage.Ignored
	job.view.Summary.Size = job.size
	job.view.Summary.UpdatedAt = job.mod.Format(time.RFC3339)
	job.view.Summary.Freshness = "idle"
	if !job.mod.IsZero() && time.Since(job.mod) <= session.RecentWindow {
		job.view.Summary.Freshness = "recent"
	}
	job.sum.Size = job.size
	job.sum.UpdatedAt = job.mod
	job.sum.Freshness = job.view.Summary.Freshness
	return true
}
