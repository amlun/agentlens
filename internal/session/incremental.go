package session

import (
	"bufio"
	"crypto/sha256"
	"io"
	"os"
	"time"

	"github.com/amlun/agentlens/internal/discover"
)

// A full prefix digest is intentional: inode, size growth and a few sampled
// blocks cannot distinguish append from an in-place rewrite in the middle.
func summaryBoundaryUntil(path string, size int64, expected os.FileInfo, valid func() bool) (int64, [32]byte, bool) {
	f, err := os.Open(path)
	if err != nil {
		return 0, [32]byte{}, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() != size || expected == nil || !os.SameFile(expected, info) || !info.ModTime().Equal(expected.ModTime()) {
		return 0, [32]byte{}, false
	}
	hash := sha256.New()
	reader := bufio.NewReaderSize(io.TeeReader(baselineReader{reader: io.NewSectionReader(f, 0, size), valid: valid}, hash), 64*1024)
	var offset, consumed int64
	for {
		part, readErr := reader.ReadSlice('\n')
		consumed += int64(len(part))
		if len(part) > 0 && part[len(part)-1] == '\n' {
			offset = consumed
		}
		if readErr == bufio.ErrBufferFull {
			continue
		}
		if readErr != nil {
			if readErr != io.EOF {
				return 0, [32]byte{}, false
			}
			break
		}
	}
	if consumed != size {
		return 0, [32]byte{}, false
	}
	after, err := f.Stat()
	if err != nil || after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) {
		return 0, [32]byte{}, false
	}
	var digest [32]byte
	copy(digest[:], hash.Sum(nil))
	return offset, digest, true
}

func advanceCachedSummary(file discover.File, now time.Time) (Summary, bool) {
	summaryCache.Lock()
	ent, ok := summaryCache.entries[file.Path]
	summaryCache.Unlock()
	if !ok || ent.info == nil || file.Info == nil || !os.SameFile(ent.info, file.Info) {
		return Summary{}, false
	}
	if ent.size == file.Size && ent.mtime == file.ModTime.UnixNano() {
		sum := ent.summary
		sum.Freshness = freshnessOf(file.ModTime, now)
		return sum, true
	}
	if file.Size <= ent.size {
		return Summary{}, false
	}
	if !ent.prefixReady {
		return Summary{}, false
	}
	f, err := os.Open(file.Path)
	if err != nil {
		return Summary{}, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !os.SameFile(file.Info, info) || info.Size() < file.Size {
		return Summary{}, false
	}
	hash := sha256.New()
	n, err := io.CopyBuffer(hash, io.NewSectionReader(f, 0, ent.size), make([]byte, 64*1024))
	if err != nil || n != ent.size {
		return Summary{}, false
	}
	var oldDigest [32]byte
	copy(oldDigest[:], hash.Sum(nil))
	if oldDigest != ent.prefixDigest {
		return Summary{}, false
	}
	sum := ent.summary
	if ent.size < headBytes || sum.Objective == "" || sum.ID == "" {
		sum.ID, sum.CWD, sum.Version, sum.Objective = readMeta(file.Path)
	}
	reader := bufio.NewReaderSize(io.NewSectionReader(f, ent.completeOffset, file.Size-ent.completeOffset), 64*1024)
	offset := ent.completeOffset
	consumed := ent.completeOffset
	for {
		line, readErr := reader.ReadBytes('\n')
		// The unfinished previous record was already hashed. Feed only the truly
		// new bytes into the next prefix digest, including a new partial suffix.
		skip := max(int64(0), min(int64(len(line)), ent.size-consumed))
		hash.Write(line[skip:])
		consumed += int64(len(line))
		if len(line) > 0 && line[len(line)-1] == '\n' {
			offset = consumed
			if activity, evidence := lifecycleOf(line); activity != "" {
				sum.Activity, sum.Evidence = nextActivity(sum.Activity, sum.Evidence, activity, evidence)
			}
		}
		if readErr != nil {
			if readErr != io.EOF {
				return Summary{}, false
			}
			break
		}
	}
	if consumed != file.Size {
		return Summary{}, false
	}
	sum.Size = file.Size
	sum.UpdatedAt = file.ModTime
	sum.Freshness = freshnessOf(file.ModTime, now)
	var digest [32]byte
	copy(digest[:], hash.Sum(nil))
	next := summaryCacheEntry{size: file.Size, mtime: file.ModTime.UnixNano(), summary: sum, info: file.Info, completeOffset: offset, prefixDigest: digest, prefixReady: true, ticket: ent.ticket}
	summaryCache.Lock()
	if old, exists := summaryCache.entries[file.Path]; exists && old.ticket == ent.ticket && old.size == ent.size && old.mtime == ent.mtime {
		summaryCache.entries[file.Path] = next
	}
	summaryCache.Unlock()
	return sum, true
}
