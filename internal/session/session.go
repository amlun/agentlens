package session

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/amlun/agentlens/internal/adapter"
	"github.com/amlun/agentlens/internal/analyze"
	"github.com/amlun/agentlens/internal/discover"
	"github.com/amlun/agentlens/internal/model"
)

const (
	RecentWindow = 2 * time.Minute
	headBytes    = 64 * 1024
	tailBytes    = 256 * 1024

	objectiveLimit = 90
)

// Summary is the session list row. Freshness comes from file mtime and is not
// evidence that an agent process is still running. Activity comes only from
// lifecycle records visible at the end of the file.
type Summary struct {
	ID      string
	Agent   string
	Path    string
	CWD     string
	Version string
	// Objective is the first user request found in the file head, never a
	// developer or system prompt.
	Objective string
	Size      int64
	UpdatedAt time.Time
	Freshness string
	Activity  string
	Evidence  string
}

type ListResult struct {
	Sessions []Summary
	Notes    []string
}

func List(root string, now time.Time) (ListResult, error) {
	if now.IsZero() {
		now = time.Now()
	}
	scan, err := discover.Sessions(root)
	if err != nil {
		return ListResult{}, err
	}
	result := ListResult{Notes: scan.Notes}
	seen := make(map[string]struct{}, len(scan.Files))
	for _, file := range scan.Files {
		seen[file.Path] = struct{}{}
		if summary, ok := advanceCachedSummary(file, now); ok {
			result.Sessions = append(result.Sessions, summary)
			continue
		}
		summary := Summary{
			Agent: file.Agent, Path: file.Path, Size: file.Size, UpdatedAt: file.ModTime,
			Activity: "unknown", Freshness: freshnessOf(file.ModTime, now),
		}
		id, cwd, version, objective := readMeta(file.Path)
		summary.ID = id
		summary.CWD = cwd
		summary.Version = version
		summary.Objective = objective
		if activity, evidence := readActivity(file.Path); activity != "" {
			summary.Activity = activity
			summary.Evidence = evidence
		}
		if !file.ModTime.IsZero() {
			storeCachedSummary(summary, file.Info)
		}
		result.Sessions = append(result.Sessions, summary)
	}
	pruneSummaryCache(root, seen)
	sort.Slice(result.Sessions, func(i, j int) bool {
		return result.Sessions[i].UpdatedAt.After(result.Sessions[j].UpdatedAt)
	})
	return result, nil
}

func freshnessOf(mod, now time.Time) string {
	if !mod.IsZero() && now.Sub(mod) <= RecentWindow {
		return "recent"
	}
	return "idle"
}

type summaryCacheEntry struct {
	prefixReady    bool
	ticket         uint64
	size           int64
	mtime          int64
	summary        Summary
	info           os.FileInfo
	completeOffset int64
	prefixDigest   [32]byte
}

var summaryCache struct {
	sync.Mutex
	entries    map[string]summaryCacheEntry
	generation uint64
	ticket     uint64
	jobs       map[string]baselineJob
	worker     bool
}

// ResetSummaryCache drops remembered list rows. Benchmarks use it to measure
// a cold scan; the desktop poll relies on the cache.
func ResetSummaryCache() {
	summaryCache.Lock()
	summaryCache.entries = nil
	summaryCache.generation++
	summaryCache.jobs = nil
	summaryCache.Unlock()
}

func storeCachedSummary(sum Summary, info os.FileInfo) {
	summaryCache.Lock()
	defer summaryCache.Unlock()
	if summaryCache.entries == nil {
		summaryCache.entries = map[string]summaryCacheEntry{}
	}
	summaryCache.ticket++
	entry := summaryCacheEntry{size: sum.Size, mtime: sum.UpdatedAt.UnixNano(), summary: sum, info: info, ticket: summaryCache.ticket}
	summaryCache.entries[sum.Path] = entry
	if summaryCache.jobs == nil {
		summaryCache.jobs = map[string]baselineJob{}
	}
	summaryCache.jobs[sum.Path] = baselineJob{path: sum.Path, size: sum.Size, info: info, generation: summaryCache.generation, ticket: entry.ticket}
	if !summaryCache.worker {
		summaryCache.worker = true
		go buildBaselines()
	}
}

func pruneSummaryCache(root string, seen map[string]struct{}) {
	prefixes := []string{root}
	if root == "" {
		var err error
		prefixes, err = discover.DefaultRoots()
		if err != nil {
			return
		}
	}
	summaryCache.Lock()
	defer summaryCache.Unlock()
	for path := range summaryCache.entries {
		inScope := false
		for _, prefix := range prefixes {
			prefix = filepath.Clean(prefix)
			inScope = inScope || path == prefix || strings.HasPrefix(path, prefix+string(filepath.Separator))
		}
		if !inScope {
			continue
		}
		if _, ok := seen[path]; !ok {
			delete(summaryCache.entries, path)
			delete(summaryCache.jobs, path)
		}
	}
}

func Open(path string) (model.Session, error) {
	session, err := adapter.ParseFile(path)
	if err != nil {
		return session, err
	}
	return analyze.Session(session), nil
}

// readMeta scans the file head for session_meta and the first user request.
// Developer, system, and injected-context messages never become the objective.
func readMeta(path string) (id, cwd, version, objective string) {
	data, err := readHead(path, headBytes)
	if err != nil {
		return "", "", "", ""
	}
	haveMeta := false
	for _, line := range bytes.Split(data, []byte{'\n'}) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		if meta, ok := claudeMetadata(line, path); ok {
			haveMeta = true
			if meta.ID != "" {
				id = meta.ID
			}
			if meta.CWD != "" {
				cwd = meta.CWD
			}
			if meta.Version != "" {
				version = meta.Version
			}
			if objective == "" {
				objective = meta.Objective
			}
			if id != "" && cwd != "" && version != "" && objective != "" {
				break
			}
			continue
		}
		if meta, ok := cursorMetadata(line, path); ok {
			haveMeta = true
			if meta.ID != "" {
				id = meta.ID
			}
			if meta.CWD != "" {
				cwd = meta.CWD
			}
			if meta.Version != "" {
				version = meta.Version
			}
			if objective == "" {
				objective = meta.Objective
			}
			if id != "" && cwd != "" && version != "" && objective != "" {
				break
			}
			continue
		}
		var row struct {
			Type    string `json:"type"`
			Payload struct {
				Type       string          `json:"type"`
				Role       string          `json:"role"`
				Content    json.RawMessage `json:"content"`
				SessionID  string          `json:"session_id"`
				ID         string          `json:"id"`
				CWD        string          `json:"cwd"`
				CLIVersion string          `json:"cli_version"`
				Item       struct {
					Type    string          `json:"type"`
					Content json.RawMessage `json:"content"`
				} `json:"item"`
			} `json:"payload"`
		}
		if json.Unmarshal(line, &row) != nil {
			continue
		}
		switch {
		case row.Type == "session_meta" && !haveMeta:
			haveMeta = true
			id = row.Payload.SessionID
			if id == "" {
				id = row.Payload.ID
			}
			cwd, version = row.Payload.CWD, row.Payload.CLIVersion
		case objective == "" && row.Type == "response_item" && row.Payload.Type == "message" && row.Payload.Role == "user":
			objective = analyze.ObjectiveText(contentText(row.Payload.Content), objectiveLimit)
		case objective == "" && row.Type == "event_msg" && row.Payload.Type == "item_completed" && row.Payload.Item.Type == "UserMessage":
			objective = analyze.ObjectiveText(contentText(row.Payload.Item.Content), objectiveLimit)
		}
		if haveMeta && objective != "" {
			break
		}
	}
	return id, cwd, version, objective
}

// contentText reads a message body that is either a string or text blocks.
func contentText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var blocks []struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) == nil {
		parts := make([]string, 0, len(blocks))
		for _, block := range blocks {
			if block.Text != "" {
				parts = append(parts, block.Text)
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

func readActivity(path string) (activity, evidence string) {
	f, err := os.Open(path)
	if err != nil {
		return "", ""
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", ""
	}
	size := info.Size()
	tailStart := size - tailBytes
	if tailStart < 0 {
		tailStart = 0
	}
	if _, err := f.Seek(tailStart, io.SeekStart); err != nil {
		return "", ""
	}
	tail, err := io.ReadAll(f)
	if err != nil {
		return "", ""
	}
	// A marker in the tail is later than anything before it.
	if activity, evidence = lastLifecycle(tail); activity != "" {
		return activity, evidence
	}
	if tailStart == 0 {
		return "", ""
	}
	// The tail has no lifecycle line. The latest marker may sit between the
	// head and the tail; do not treat an older task_started in the head as current.
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", ""
	}
	return lastLifecyclePrefix(f, tailStart)
}

// lastLifecyclePrefix returns the last lifecycle marker in the first n bytes.
func lastLifecyclePrefix(r io.Reader, n int64) (activity, evidence string) {
	reader := bufio.NewReader(io.LimitReader(r, n))
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			if next, why := lifecycleOf(line); next != "" {
				activity, evidence = nextActivity(activity, evidence, next, why)
			}
		}
		if err != nil {
			return activity, evidence
		}
	}
}

func lastLifecycle(data []byte) (activity, evidence string) {
	lines := bytes.Split(data, []byte{'\n'})
	for i := len(lines) - 1; i >= 0; i-- {
		if next, why := lifecycleOf(lines[i]); next != "" {
			if why == "claude/turn_duration" {
				if activity == "" {
					activity, evidence = next, why
				}
				continue
			}
			if activity != "" {
				return nextActivity(next, why, activity, evidence)
			}
			return next, why
		}
	}
	return activity, evidence
}

func nextActivity(previous, previousEvidence, next, evidence string) (string, string) {
	// Claude also writes duration metadata after interrupted turns. Duration
	// proves the turn ended, but must not erase an explicit interruption.
	if previous == "aborted" && evidence == "claude/turn_duration" {
		return previous, previousEvidence
	}
	return next, evidence
}

func lifecycleOf(line []byte) (activity, evidence string) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return "", ""
	}
	if activity, evidence := claudeActivity(line); activity != "" {
		return activity, evidence
	}
	if activity, evidence := cursorActivity(line); activity != "" {
		return activity, evidence
	}
	var row struct {
		Type    string `json:"type"`
		Payload struct {
			Type string `json:"type"`
		} `json:"payload"`
	}
	if json.Unmarshal(line, &row) != nil || row.Type != "event_msg" {
		return "", ""
	}
	switch row.Payload.Type {
	case "turn_aborted":
		return "aborted", "turn_aborted"
	case "task_complete":
		return "ended", "task_complete"
	case "task_started":
		return "started", "task_started"
	default:
		return "", ""
	}
}

func readHead(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, limit))
}

func readTail(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	start := info.Size() - limit
	if start < 0 {
		start = 0
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	if start > 0 {
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			data = data[i+1:]
		} else {
			return nil, nil
		}
	}
	return data, nil
}
