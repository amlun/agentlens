package session

import (
	"errors"
	"io"
	"os"
)

type baselineJob struct {
	path               string
	size               int64
	info               os.FileInfo
	generation, ticket uint64
}

var errBaselineCancelled = errors.New("summary baseline superseded")

type baselineReader struct {
	reader io.Reader
	valid  func() bool
}

func (r baselineReader) Read(p []byte) (int, error) {
	if r.valid != nil && !r.valid() {
		return 0, errBaselineCancelled
	}
	return r.reader.Read(p)
}

func baselineCurrent(job baselineJob) bool {
	summaryCache.Lock()
	defer summaryCache.Unlock()
	ent, ok := summaryCache.entries[job.path]
	return ok && summaryCache.generation == job.generation && ent.ticket == job.ticket && !ent.prefixReady
}

// One worker per process bounds open descriptors, hash CPU and allocation.
// Pending work coalesces by path. Reset, deletion and newer versions cancel
// old work on the next buffered read and prevent late publication.
func buildBaselines() {
	for {
		summaryCache.Lock()
		var job baselineJob
		for _, pending := range summaryCache.jobs {
			job = pending
			break
		}
		if job.path == "" {
			summaryCache.worker = false
			summaryCache.Unlock()
			return
		}
		delete(summaryCache.jobs, job.path)
		summaryCache.Unlock()
		if !baselineCurrent(job) {
			continue
		}
		offset, digest, ok := summaryBoundaryUntil(job.path, job.size, job.info, func() bool { return baselineCurrent(job) })
		if !ok {
			continue
		}
		publishBaseline(job, offset, digest)
	}
}

func publishBaseline(job baselineJob, offset int64, digest [32]byte) bool {
	// Check the path too: the file could be atomically replaced while the
	// original open descriptor still has the same size and mtime.
	current, err := os.Stat(job.path)
	if err != nil || job.info == nil || !os.SameFile(job.info, current) || current.Size() != job.size || !current.ModTime().Equal(job.info.ModTime()) {
		return false
	}
	summaryCache.Lock()
	defer summaryCache.Unlock()
	ent, ok := summaryCache.entries[job.path]
	if !ok || summaryCache.generation != job.generation || ent.ticket != job.ticket || ent.size != job.size || ent.mtime != current.ModTime().UnixNano() {
		return false
	}
	ent.completeOffset = offset
	ent.prefixDigest = digest
	ent.prefixReady = true
	summaryCache.entries[job.path] = ent
	return true
}
