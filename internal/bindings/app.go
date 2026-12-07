package bindings

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/amlun/agentlens/internal/adapter"
	"github.com/amlun/agentlens/internal/analyze"
	"github.com/amlun/agentlens/internal/audit"
	"github.com/amlun/agentlens/internal/guardrails"
	"github.com/amlun/agentlens/internal/model"
	"github.com/amlun/agentlens/internal/session"
	"github.com/amlun/agentlens/internal/store"
	"github.com/amlun/agentlens/internal/tail"
	"github.com/amlun/agentlens/internal/watch"
)

var (
	watchInterval = 500 * time.Millisecond
	// indexQuiet waits for the log to stop growing before rewriting the index.
	indexQuiet = time.Second
	// indexMaxDelay still refreshes a log that keeps growing.
	indexMaxDelay = 5 * time.Second
	// indexWriteAttempts is the number of times a snapshot is committed before
	// the failure is recorded and the job is dropped.
	indexWriteAttempts = 3
	// indexSyncYield is how many sessions a background sync writes before it
	// looks at the interactive queue again.
	indexSyncYield = 2
	indexRetryBase = 20 * time.Millisecond
)

// App is the desktop boundary. Methods return DTOs and do not expose the
// parser, watcher, or source files for writing.
type App struct {
	mu         sync.Mutex
	emit       func(name string, data any)
	cancel     context.CancelFunc
	watchDone  chan struct{}
	cachedPath string
	cached     *model.Session
	prepared   preparedView
	sequence   uint64
	watchEpoch uint64
	indexCalls atomic.Int64
	store      *store.Store

	// One index worker runs either a warehouse sync batch or a single session
	// write. ListSessions only queues the batch so a cold index cannot stall it.
	openFn       func(path string) (model.Session, error)
	pendingIndex []session.Summary
	pendingSkip  []string
	pendingGen   uint64
	syncJob      *store.SyncCursor
	syncGen      uint64

	// Live index writes. The watcher enqueues a snapshot and keeps reading;
	// the same worker coalesces to the latest snapshot per path and writes it.
	watchJobs     map[string]indexJob
	watchQueue    []string
	watchCond     *sync.Cond
	watchOn       bool
	watchExit     chan struct{}
	watchWrite    bool
	watchHigh     map[string]uint64
	watchFailed   map[string]uint64
	watchGen      uint64
	indexSeq      atomic.Uint64
	blockWrite    func()
	indexWriteErr func() error
	onIndexCommit func(session.Summary)
	indexStop     bool
	indexPause    bool
}

// NewApp builds the desktop service. A nil emit (unit tests) always uses a
// private in-memory index so the user's real index.db is never touched; the
// real desktop launch uses the default on-disk index and falls back to memory
// only if it cannot be opened.
func NewApp(emit func(name string, data any)) *App {
	var st *store.Store
	if emit != nil {
		if path, err := store.DefaultPath(); err == nil {
			if opened, openErr := store.Open(path); openErr == nil {
				st = opened
			}
		}
	}
	if st == nil {
		opened, err := store.Open(":memory:")
		if err != nil {
			panic(fmt.Sprintf("agentlens: cannot open in-memory index: %v", err))
		}
		st = opened
	}
	return NewAppWithStore(emit, st)
}

// NewAppWithStore builds the service on a caller-provided index.
func NewAppWithStore(emit func(name string, data any), st *store.Store) *App {
	app := &App{emit: emit, store: st, openFn: session.Open}
	app.watchCond = sync.NewCond(&app.mu)
	app.watchJobs = map[string]indexJob{}
	app.watchHigh = map[string]uint64{}
	app.watchFailed = map[string]uint64{}
	if st != nil {
		st.SetProgressHandler(func(done, total int, running, failed bool) {
			app.emitIndexProgress(done, total, running, failed)
		})
	}
	return app
}

const indexEvent = "agentlens:index"

// IndexPush is streamed while the warehouse catches up in the background.
// Failed means the batch was not committed; the sidebar must not treat that as done.
type IndexPush struct {
	Indexing bool `json:"indexing"`
	Done     int  `json:"done"`
	Total    int  `json:"total"`
	Failed   bool `json:"failed"`
}

func (a *App) emitIndexProgress(done, total int, running, failed bool) {
	if a == nil || a.emit == nil {
		return
	}
	a.emit(indexEvent, IndexPush{Indexing: running, Done: done, Total: total, Failed: failed})
}

// Close stops watching, waits for the background indexer to leave the database,
// then closes the index. The in-flight batch is allowed to finish so a write is
// not abandoned on a closed connection.
func (a *App) Close() error {
	a.StopWatching()
	a.mu.Lock()
	a.indexStop = true
	a.pendingIndex = nil
	a.pendingSkip = nil
	exit := a.watchExit
	a.watchCond.Broadcast()
	a.mu.Unlock()
	if exit != nil {
		<-exit
	}
	if a.store == nil {
		return nil
	}
	return a.store.Close()
}

// rules returns the current guardrail rules, falling back to the built-ins.
func (a *App) rules() []guardrails.Rule {
	rules, err := a.store.ListRules()
	if err != nil || len(rules) == 0 {
		return guardrails.DefaultRules()
	}
	return rules
}

func storeSummary(src sessionSummarySource, activity string) session.Summary {
	if activity == "" {
		activity = src.Activity
	}
	return session.Summary{
		ID: src.ID, Agent: src.Agent, Path: src.Path, CWD: src.CWD, Version: src.Version, Objective: src.Objective,
		Size: src.Size, UpdatedAt: src.UpdatedAt, Freshness: src.Freshness, Activity: activity, Evidence: src.Evidence,
	}
}

// viewAndIndex builds the session view with current rules and waits until that
// same evaluation is stored. The watcher uses enqueueSnapshot instead so a
// slow write does not stall reading.
func (a *App) viewAndIndex(path string, loaded model.Session) SessionView {
	view, job := a.prepareIndex(path, loaded)
	a.submitIndex(job, true)
	return view
}

type preparedView struct {
	analysisRevision uint64
	watch            uint64
	digest           analyze.Digest
	eval             guardrails.Evaluation
	sum              session.Summary
	path             string
	size             int64
	mod              int64
	fp               string
	view             SessionView
}

type fileVersion struct {
	size int64
	mod  time.Time
	ok   bool
}

type indexJob struct {
	progressBase     *session.Summary
	analysisRevision uint64
	seq              uint64
	watch            uint64
	path             string
	loaded           model.Session
	ready            bool
	emit             bool
	attempts         int
	size             int64
	mod              time.Time
	hasVersion       bool
	view             SessionView
	digest           analyze.Digest
	eval             guardrails.Evaluation
	sum              session.Summary
	fp               string
}

func (a *App) prepareIndex(path string, loaded model.Session) (SessionView, indexJob) {
	return a.prepareIndexAt(path, loaded, fileVersion{})
}

func (a *App) prepareIndexAt(path string, loaded model.Session, version fileVersion) (SessionView, indexJob) {
	a.indexCalls.Add(1)
	rules := a.rules()
	src := summarySourceFor(path, loaded)
	if version.ok {
		// The snapshot was read at this size and mtime. A later stat would
		// attach that analysis to bytes the snapshot does not contain.
		src.Size = version.size
		src.UpdatedAt = version.mod
		src.Freshness = "idle"
		if !version.mod.IsZero() && time.Since(version.mod) <= session.RecentWindow {
			src.Freshness = "recent"
		}
	}
	view, digest, eval := sessionViewWithRules(loaded, summaryDTO(src), rules)
	job := indexJob{
		path: path, loaded: loaded, ready: true, view: view, digest: digest, eval: eval,
		sum: storeSummary(src, view.Summary.Activity), fp: guardrails.RulesFingerprint(rules),
		size: version.size, mod: version.mod, hasVersion: version.ok,
	}
	return view, job
}

func (a *App) ListSessions() (SessionList, error) {
	listed, err := session.List("", time.Now())
	if err != nil {
		return SessionList{}, err
	}
	// Paint from the SQLite cache immediately; never block the RPC on a full
	// reparse of every session log. Background sync fills in risk badges for
	// the next poll (and GetSession / GetAnalytics still index on demand).
	cached, _ := a.store.CachedSummaries()
	out := SessionList{Notes: listed.Notes}
	for _, item := range listed.Sessions {
		row := summaryDTO(sessionSummarySource{
			ID: item.ID, Agent: item.Agent, Path: item.Path, CWD: item.CWD, Version: item.Version,
			Size: item.Size, UpdatedAt: item.UpdatedAt, Freshness: item.Freshness, Activity: item.Activity, Evidence: item.Evidence,
			Objective: item.Objective,
		})
		if info, ok := cached[item.Path]; ok {
			row.IndexStatus, row.IndexError = info.IndexStatus, info.IndexError
			row.RiskLevel = info.RiskLevel
			row.FindingCount = info.FindingCount
			row.EstimatedCostUSD = info.EstimatedCostUSD
			if row.Objective == "" {
				row.Objective = info.Objective
			}
		}
		out.Sessions = append(out.Sessions, row)
	}
	a.scheduleIndexSync(listed.Sessions)
	return out, nil
}

// scheduleIndexSync queues one warehouse refresh. A newer list replaces a
// batch that has not started. The index worker runs it only when it is not
// already writing another session or batch.
func (a *App) scheduleIndexSync(summaries []session.Summary) {
	if a.store == nil || len(summaries) == 0 {
		return
	}
	a.mu.Lock()
	watching := a.cachedPath
	a.mu.Unlock()
	var skip []string
	if watching != "" {
		watching = filepath.Clean(watching)
		for _, sum := range summaries {
			if filepath.Clean(sum.Path) == watching {
				skip = []string{sum.Path}
				break
			}
		}
	}
	batch := append([]session.Summary(nil), summaries...)
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.indexStop || a.indexPause {
		return
	}
	a.pendingGen++
	a.pendingIndex = batch
	a.pendingSkip = append([]string(nil), skip...)
	a.ensureWriterLocked()
	a.watchCond.Broadcast()
}

func (a *App) GetSession(path string) (SessionView, error) {
	path, err := readableFile(path)
	if err != nil {
		return SessionView{}, err
	}
	if view, ok := a.matchPrepared(path); ok {
		return view, nil
	}
	a.mu.Lock()
	watching := a.cachedPath == path && a.cached != nil
	a.mu.Unlock()
	var loaded model.Session
	if watching {
		// The watched snapshot is behind this stat. Read the file so the view
		// matches the version about to be stored.
		loaded, err = session.Open(path)
	} else {
		loaded, err = a.sessionFor(path)
	}
	if err != nil {
		return SessionView{}, err
	}
	return a.viewAndIndex(path, loaded), nil
}

func (a *App) rememberPrepared(job indexJob) {
	a.mu.Lock()
	if job.watch != 0 && (a.cachedPath != job.path || a.watchEpoch != job.watch) {
		a.mu.Unlock()
		return
	}
	a.prepared = preparedView{
		analysisRevision: job.analysisRevision, watch: job.watch, digest: job.digest, eval: job.eval, sum: job.sum,
		path: job.path, size: job.sum.Size, mod: job.sum.UpdatedAt.UnixNano(), fp: job.fp, view: job.view,
	}
	a.mu.Unlock()
}

func (a *App) matchPrepared(path string) (SessionView, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return SessionView{}, false
	}
	fp := guardrails.RulesFingerprint(a.rules())
	a.mu.Lock()
	defer a.mu.Unlock()
	p := a.prepared
	if p.path != path || p.size != info.Size() || p.mod != info.ModTime().UnixNano() || p.fp != fp || p.view.Summary.Path == "" && p.view.Summary.ID == "" {
		return SessionView{}, false
	}
	return p.view, true
}

// summarySourceFor builds the summary source for a parsed session, filling in
// file size, modification time, and freshness from the file system.
func summarySourceFor(path string, loaded model.Session) sessionSummarySource {
	src := sessionSummarySource{Path: path, ID: loaded.ID, Agent: loaded.Agent, CWD: loaded.CWD, Version: loaded.Version, Freshness: "idle",
		Objective: analyze.FirstObjective(loaded.Events, summaryObjectiveLimit)}
	if info, err := os.Stat(path); err == nil {
		src.Size = info.Size()
		src.UpdatedAt = info.ModTime()
		if time.Since(info.ModTime()) <= session.RecentWindow {
			src.Freshness = "recent"
		}
	}
	return src
}

func (a *App) GetTimeline(path string, before uint64, limit int) (TimelinePage, error) {
	path, err := readableFile(path)
	if err != nil {
		return TimelinePage{}, err
	}
	loaded, err := a.sessionFor(path)
	if err != nil {
		return TimelinePage{}, err
	}
	return pageTimeline(loaded, before, limit), nil
}

func (a *App) GetEvent(path, id string) (Event, error) {
	path, err := readableFile(path)
	if err != nil {
		return Event{}, err
	}
	if id == "" {
		return Event{}, fmt.Errorf("event id is required")
	}
	loaded, err := a.sessionFor(path)
	if err != nil {
		return Event{}, err
	}
	for _, event := range loaded.Events {
		if event.ID == id {
			dto := eventDTO(event, 0, model.NewPathResolver(loaded))
			rawMap, readErr := readEventRaw(path, event)
			if readErr != nil {
				return Event{}, readErr
			}
			dto.RawLine, dto.RawLineTruncated = clip(rawMap[event.Source.Line], maxRawLineRunes)
			if event.Tool != nil && event.Tool.ResultLine > 0 {
				dto.ResultRawLine, dto.ResultRawLineTruncated = clip(rawMap[event.Tool.ResultLine], maxRawLineRunes)
			}
			if event.Tool != nil && event.Tool.Outcome != nil {
				seen := map[uint64]bool{event.Source.Line: true, event.Tool.ResultLine: true}
				forEachOutcomeEvidence(event.Tool.Outcome, func(ref model.OutcomeEvidence) {
					if ref.Line == 0 || seen[ref.Line] {
						return
					}
					seen[ref.Line] = true
					raw, clipped := clip(rawMap[ref.Line], maxRawLineRunes)
					dto.EvidenceRawLines = append(dto.EvidenceRawLines, RawEvidenceLine{Line: ref.Line, RawLine: raw, Truncated: clipped})
				})
			}
			return dto, nil
		}
	}
	return Event{}, fmt.Errorf("event not found: %s", id)
}

func (a *App) GetTimelineAround(path, eventID string, limit int) (TimelinePage, error) {
	path, err := readableFile(path)
	if err != nil {
		return TimelinePage{}, err
	}
	if eventID == "" {
		return TimelinePage{}, fmt.Errorf("event id is required")
	}
	loaded, err := a.sessionFor(path)
	if err != nil {
		return TimelinePage{}, err
	}
	return aroundTimeline(loaded, eventID, limit)
}

func readLinesByNumber(path string, wanted map[uint64]struct{}) (map[uint64]string, error) {
	out := make(map[uint64]string, len(wanted))
	if len(wanted) == 0 {
		return out, nil
	}
	var maxLine uint64
	for line := range wanted {
		if line > maxLine {
			maxLine = line
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	br := bufio.NewReaderSize(f, 64*1024)
	var current uint64
	for current < maxLine {
		raw, readErr := br.ReadString('\n')
		if len(raw) > 0 {
			current++
			if _, ok := wanted[current]; ok {
				out[current] = strings.TrimRight(raw, "\r\n")
			}
		}
		if readErr != nil {
			break
		}
	}
	return out, nil
}

// StartWatching tails one session. The returned timeline is the current
// contents; later changes arrive as agentlens:timeline events.
func (a *App) StartWatching(path string) (TimelinePage, error) {
	path, err := readableFile(path)
	if err != nil {
		return TimelinePage{}, err
	}
	a.StopWatching()
	ctx, cancel := context.WithCancel(context.Background())
	reader := tail.New(path)
	parser, err := adapter.NewStreamParser(path)
	if err != nil {
		cancel()
		return TimelinePage{}, err
	}
	_, err = readAndFeed(reader, &parser)
	if err != nil {
		cancel()
		return TimelinePage{}, err
	}
	loaded, _, err := finish(parser, model.Session{})
	if err != nil && loaded.Agent == "" && len(loaded.Events) == 0 {
		cancel()
		return TimelinePage{}, err
	}
	done := make(chan struct{})
	a.mu.Lock()
	a.cancel = cancel
	a.watchDone = done
	a.cachedPath = path
	copied := loaded
	a.cached = &copied
	a.sequence = 0
	a.watchEpoch++
	epoch := a.watchEpoch
	a.mu.Unlock()
	size, mod, ok := reader.Version()
	view, job := a.prepareIndexAt(path, loaded, fileVersion{size: size, mod: mod, ok: ok})
	job.watch = epoch
	job.analysisRevision = 1
	if ok {
		a.rememberPrepared(job)
	}
	// The first screen uses the view above. The commit runs on the index
	// worker and does not block the watcher.
	a.submitIndex(job, false)
	go func() {
		defer close(done)
		a.follow(ctx, path, reader, parser, loaded, epoch)
	}()
	page := pageTimeline(loaded, 0, defaultPageSize)
	page.Session = &view
	page.Watch = epoch
	return page, nil
}

func (a *App) StopWatching() {
	a.mu.Lock()
	cancel := a.cancel
	done := a.watchDone
	a.cancel = nil
	a.watchDone = nil
	a.cached = nil
	a.cachedPath = ""
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}

func (a *App) follow(ctx context.Context, path string, reader *tail.Reader, parser adapter.StreamParser, loaded model.Session, epoch uint64) {
	ticker := time.NewTicker(watchInterval)
	defer ticker.Stop()
	hints, closeHints := watch.FileHints(path)
	defer closeHints()
	var dirty bool
	lastIndex := time.Now()
	var lastChange time.Time
	var pendingReset bool
	analysisRevision := uint64(1)
	defer func() {
		if dirty {
			size, mod, ok := reader.Version()
			a.enqueueSnapshot(path, loaded, size, mod, ok, epoch, analysisRevision)
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-hints:
		}
		now := time.Now()
		{
			result, err := readAndFeed(reader, &parser)
			pendingReset = pendingReset || result.Reset
			grew := err == nil && (pendingReset || result.Count > 0)
			var changed []model.Event
			timelineChanged := false
			metaChanged := false
			if grew {
				previous := loaded
				if pendingReset {
					previous = model.Session{}
				}

				next, delta, finishErr := finish(parser, previous)
				if finishErr != nil && next.Agent == "" && len(next.Events) == 0 {
					grew = false
				} else {
					// A usage record changes session metadata without a timeline
					// event. That still has to refresh the cache and the index.
					timelineChanged = len(delta) > 0 || pendingReset
					semanticChanged := timelineChanged || analysisInputsChanged(previous, next)
					if semanticChanged {
						analysisRevision++
					}
					metaChanged = semanticChanged || previous.Coverage.Records != next.Coverage.Records || previous.Coverage.Ignored != next.Coverage.Ignored || positionChanged(previous.Position, next.Position)
					if timelineChanged || metaChanged {
						loaded = next
						changed = delta
					} else {
						grew = false
					}
				}
			}
			if timelineChanged || metaChanged {
				a.mu.Lock()
				if a.cachedPath != path {
					a.mu.Unlock()
					return
				}
				copied := loaded
				a.cached = &copied
				a.mu.Unlock()
				dirty = true
				lastChange = now
			}
			due := dirty && (now.Sub(lastChange) >= indexQuiet || now.Sub(lastIndex) >= indexMaxDelay)
			if due {
				size, mod, ok := reader.Version()
				if a.enqueueSnapshot(path, loaded, size, mod, ok, epoch, analysisRevision) {
					dirty = false
					lastIndex = now
				}
			}
			if !timelineChanged {
				continue
			}
			result.Reset = pendingReset
			a.emitTimeline(path, loaded, result, changed, nil, epoch)
			pendingReset = false
		}
	}
}

func (a *App) flushWatchedIndex(path string, loaded model.Session, reader *tail.Reader, epoch uint64) {
	if loaded.Agent == "" && len(loaded.Events) == 0 {
		return
	}
	size, mod, ok := reader.Version()
	a.enqueueSnapshot(path, loaded, size, mod, ok, epoch)
}

func (a *App) emitTimeline(path string, loaded model.Session, result tail.Result, changed []model.Event, view *SessionView, epoch uint64) {
	events := make([]Event, 0, len(changed))
	var hasOlder bool
	var oldest uint64
	if result.Reset {
		page := pageTimeline(loaded, 0, defaultPageSize)
		events = page.Events
		hasOlder = page.HasOlder
		oldest = page.Oldest
	} else {
		resolver := model.NewPathResolver(loaded)
		for _, event := range changed {
			events = append(events, eventDTO(event, previewLimit, resolver))
		}
	}
	a.mu.Lock()
	if a.cachedPath != path || epoch == 0 || epoch != a.watchEpoch {
		a.mu.Unlock()
		return
	}
	a.sequence++
	sequence := a.sequence
	emit := a.emit
	a.mu.Unlock()
	if emit == nil {
		return
	}
	emit("agentlens:timeline", TimelinePush{
		Path: path, Watch: epoch, SessionID: loaded.ID, Sequence: sequence, Reset: result.Reset,
		Events: events, HasOlder: hasOlder, Oldest: oldest, Session: view,
	})
}

func (a *App) sessionFor(path string) (model.Session, error) {
	a.mu.Lock()
	if a.cachedPath == path && a.cached != nil {
		loaded := *a.cached
		a.mu.Unlock()
		return loaded, nil
	}
	a.mu.Unlock()
	return session.Open(path)
}

func positionChanged(a, b *model.SourcePosition) bool {
	if a == nil || b == nil {
		return a != b
	}
	return *a != *b
}

func readAndFeed(reader *tail.Reader, parser *adapter.StreamParser) (tail.Result, error) {
	result, err := reader.ReadEach(func(record tail.Record) error {
		if record.Reset || record.Number == 1 || *parser == nil {
			// The file may have been empty or its first record incomplete
			// when opened. Select from the complete bytes the tailer read.
			next, e := adapter.ParserFor(reader.Path, record.Raw)
			if e != nil {
				return e
			}
			*parser = next
		}
		_, e := adapter.FeedAt(*parser, record.Raw, record.Number, record.Offset, record.End)
		return e
	})
	if err == nil && result.Reset && result.Count == 0 {
		next, e := adapter.ParserFor(reader.Path, nil)
		if e != nil {
			return result, e
		}
		*parser = next
	}
	return result, err
}

func feed(parser adapter.StreamParser, result tail.Result) error {
	for _, line := range result.Lines {
		if _, err := adapter.FeedAt(parser, []byte(line.Text), line.Number, line.Offset, line.End); err != nil {
			return err
		}
	}
	return nil
}

func finish(parser adapter.StreamParser, previous model.Session) (model.Session, []model.Event, error) {
	loaded, err := parser.Session()
	changed := parser.TakeChanges()
	if err != nil && loaded.Agent == "" && len(loaded.Events) == 0 {
		return loaded, changed, err
	}
	if !eventsNeedSignals(changed, previous.Events) && previous.Agent != "" && previous.Path == loaded.Path {
		loaded.Signals = previous.Signals
		loaded.SignalsReady = previous.SignalsReady
		return loaded, changed, err
	}
	return analyze.Session(loaded), changed, err
}

func eventsNeedSignals(events, previous []model.Event) bool {
	for _, event := range events {
		if event.Type == model.ToolEvent && event.Tool != nil {
			old, exists := previousEvent(previous, event)
			if !exists || old.Tool == nil || old.Type != event.Type || old.Tool.Name != event.Tool.Name || old.Tool.Input != event.Tool.Input || !old.Time.Equal(event.Time) || !slices.Equal(old.Tool.Paths, event.Tool.Paths) {
				return true
			}
		}
	}
	return false
}

// Parser events retain source sequence order. Resolve a patched event in
// O(log N), including several events emitted by one source line. Legacy
// adapters without a sequence use an allocation-free ID scan.
func previousEvent(previous []model.Event, event model.Event) (model.Event, bool) {
	if event.Sequence != 0 {
		at := sort.Search(len(previous), func(i int) bool { return previous[i].Sequence >= event.Sequence })
		for ; at < len(previous) && previous[at].Sequence == event.Sequence; at++ {
			if previous[at].ID == event.ID {
				return previous[at], true
			}
		}
	} else {
		for _, old := range previous {
			if old.ID == event.ID {
				return old, true
			}
		}
	}
	return model.Event{}, false
}

func readableFile(path string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("path is required")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", fmt.Errorf("path is a directory")
	}
	return abs, nil
}

// ---- governance, analytics and audit ----

// syncIndex scans the discovered sessions and refreshes the SQLite index.
// The background worker is paused first so this scan is the only index task.
func (a *App) syncIndex() {
	if listed, err := session.List("", time.Now()); err == nil {
		openFn := a.openFn
		if openFn == nil {
			openFn = session.Open
		}
		a.pauseIndex()
		_, _ = a.store.SyncSessions(listed.Sessions, openFn)
		a.resumeIndex()
	}
}

// queryAnalytics returns the raw (unabbreviated) dashboard from rows already
// in the warehouse. An empty index starts the background scan and returns
// immediately, so opening the page never parses session logs on the UI call.
func (a *App) queryAnalytics(project string, days int) (store.AnalyticsDashboard, error) {
	if status, err := a.store.Status(); err == nil && status.IndexedSessions == 0 {
		if listed, listErr := session.List("", time.Now()); listErr == nil {
			a.scheduleIndexSync(listed.Sessions)
		}
	}
	if strings.HasPrefix(project, "~"+string(filepath.Separator)) {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			project = filepath.Join(home, project[2:])
		}
	}
	return a.store.QueryAnalytics(project, days)
}

// GetAnalyticsRevision identifies committed changes without querying the index.
func (a *App) GetAnalyticsRevision() uint64 {
	return a.store.AnalyticsRevision()
}

// GetAnalytics aggregates the warehouse. Hotspot paths and project working
// directories are home-abbreviated to match SessionView.Digest.Files paths.
func (a *App) GetAnalytics(project string, days int) (store.AnalyticsDashboard, error) {
	dash, err := a.queryAnalytics(project, days)
	if err != nil {
		return dash, err
	}
	// Echo the caller's filter, even when queryAnalytics expands a ~/ path.
	// The UI uses this identity to reject responses for stale filters.
	dash.ProjectFilter = project
	for i := range dash.Projects {
		dash.Projects[i].CWD = abbreviate(dash.Projects[i].CWD)
	}
	for i := range dash.Hotspots {
		dash.Hotspots[i].Path = abbreviate(dash.Hotspots[i].Path)
		dash.Hotspots[i].ResolvedPath = abbreviate(dash.Hotspots[i].ResolvedPath)
	}
	for i := range dash.Findings {
		dash.Findings[i].Title = abbreviate(dash.Findings[i].Title)
		dash.Findings[i].Message = abbreviate(dash.Findings[i].Message)
	}
	return dash, nil
}

func (a *App) ListGuardrailRules() ([]guardrails.Rule, error) {
	return a.store.ListRules()
}

// SaveGuardrailRule validates and saves a rule. The watched session is
// re-indexed so its risk reflects the change immediately.
func (a *App) SaveGuardrailRule(rule guardrails.Rule) ([]guardrails.Rule, error) {
	rules, err := a.store.SaveRule(rule)
	if err != nil {
		return nil, err
	}
	a.reindexCached()
	return rules, nil
}

func (a *App) DeleteGuardrailRule(id string) ([]guardrails.Rule, error) {
	rules, err := a.store.DeleteCustomRule(id)
	if err != nil {
		return nil, err
	}
	a.reindexCached()
	return rules, nil
}

func (a *App) ResetGuardrailRules() ([]guardrails.Rule, error) {
	rules, err := a.store.ResetRules()
	if err != nil {
		return nil, err
	}
	a.reindexCached()
	return rules, nil
}

func (a *App) reindexCached() {
	a.mu.Lock()
	path := a.cachedPath
	var loaded *model.Session
	if a.cached != nil {
		copied := *a.cached
		loaded = &copied
	}
	a.mu.Unlock()
	if loaded != nil {
		a.viewAndIndex(path, *loaded)
	}
}

// BuildSessionAuditReport renders the PR-ready audit summary of one session.
func (a *App) BuildSessionAuditReport(path string, redact bool) (audit.Report, error) {
	path, err := readableFile(path)
	if err != nil {
		return audit.Report{}, err
	}
	loaded, err := a.sessionFor(path)
	if err != nil {
		return audit.Report{}, err
	}
	src := summarySourceFor(path, loaded)
	view, digest, eval := sessionViewWithRules(loaded, summaryDTO(src), a.rules())
	sum := storeSummary(src, view.Summary.Activity)
	return audit.BuildSessionReport(loaded, sum, digest, eval, redact), nil
}

// BuildProjectAuditReport renders the governance report of a dashboard slice.
func (a *App) BuildProjectAuditReport(project string, days int, redact bool) (audit.Report, error) {
	dash, err := a.queryAnalytics(project, days)
	if err != nil {
		return audit.Report{}, err
	}
	return audit.BuildProjectReport(dash, redact), nil
}

func (a *App) GetStoreStatus() (store.Status, error) {
	status, err := a.store.Status()
	status.DBPath = abbreviate(status.DBPath)
	return status, err
}

func snapshotSession(loaded model.Session) model.Session {
	loaded.Events = append([]model.Event(nil), loaded.Events...)
	loaded.Turns = append([]model.Turn(nil), loaded.Turns...)
	loaded.Warnings = append([]string(nil), loaded.Warnings...)
	loaded.Signals = append([]model.Signal(nil), loaded.Signals...)
	return loaded
}

// enqueueSnapshot queues the latest watched session for indexing and returns
// without waiting for the write. size and mod are the file version of the
// bytes already read into loaded.
func (a *App) enqueueSnapshot(path string, loaded model.Session, size int64, mod time.Time, hasVersion bool, epoch uint64, revisions ...uint64) bool {
	var revision uint64
	if len(revisions) > 0 {
		revision = revisions[0]
	}
	return a.submitIndex(indexJob{
		analysisRevision: revision,
		path:             path, loaded: snapshotSession(loaded), emit: true, watch: epoch,
		size: size, mod: mod, hasVersion: hasVersion,
	}, false)
}

func (a *App) submitIndex(job indexJob, wait bool) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.indexPause || a.indexStop || a.store == nil || job.path == "" {
		return false
	}
	a.ensureWriterLocked()
	job.seq = a.indexSeq.Add(1)
	if _, ok := a.watchJobs[job.path]; !ok {
		a.watchQueue = append(a.watchQueue, job.path)
	}
	a.watchJobs[job.path] = job
	seq, path, gen := job.seq, job.path, a.watchGen
	a.watchCond.Broadcast()
	if !wait {
		return true
	}
	for a.watchHigh[path] < seq && a.watchGen == gen && !a.indexStop {
		if failed := a.watchFailed[path]; failed >= seq {
			if pending, ok := a.watchJobs[path]; !ok || pending.seq < seq {
				break
			}
		}
		a.watchCond.Wait()
	}
	return a.watchHigh[path] >= seq
}

func (a *App) ensureWriterLocked() {
	if a.watchOn {
		return
	}
	a.watchOn = true
	a.watchExit = make(chan struct{})
	go a.runIndexWriter()
}

func (a *App) runIndexWriter() {
	defer close(a.watchExit)
	openFn := a.openFn
	if openFn == nil {
		openFn = session.Open
	}
	for {
		a.mu.Lock()
		for len(a.watchQueue) == 0 && a.pendingIndex == nil && !a.indexStop {
			a.watchCond.Wait()
		}
		if a.indexStop && len(a.watchQueue) == 0 && a.pendingIndex == nil {
			a.watchWrite = false
			a.watchCond.Broadcast()
			a.mu.Unlock()
			return
		}
		// A session write that is already queued goes before the library sync,
		// so opening one log does not wait behind every other file. The sync
		// stays queued and runs when this write finishes.
		if len(a.watchQueue) == 0 && (a.pendingIndex != nil || (a.syncJob != nil && a.syncGen == a.pendingGen)) {
			if a.syncJob == nil || a.syncGen != a.pendingGen {
				batch := a.pendingIndex
				skip := append([]string(nil), a.pendingSkip...)
				gen := a.pendingGen
				// Opening the cursor reads the index too. Pause/clear must wait
				// for this phase and invalidate it before it can start writing.
				a.watchWrite = true
				a.mu.Unlock()
				cursor, err := a.store.OpenSync(batch, skip...)
				a.mu.Lock()
				if err != nil || a.pendingGen != gen || a.indexPause || a.indexStop {
					if a.pendingGen == gen {
						a.pendingIndex = nil
						a.pendingSkip = nil
					}
					a.syncJob = nil
					a.watchWrite = false
					a.watchCond.Broadcast()
					a.mu.Unlock()
					continue
				}
				a.syncJob = cursor
				a.syncGen = gen
			}
			cursor := a.syncJob
			gen := a.syncGen
			a.watchWrite = true
			a.mu.Unlock()
			more, err := cursor.Advance(openFn, indexSyncYield)
			a.mu.Lock()
			a.watchWrite = false
			if err != nil || !more || a.pendingGen != gen || a.indexPause || a.indexStop {
				if a.pendingGen == gen {
					a.pendingIndex = nil
					a.pendingSkip = nil
				}
				a.syncJob = nil
			}
			a.watchCond.Broadcast()
			a.mu.Unlock()
			continue
		}
		path := a.watchQueue[0]
		a.watchQueue = a.watchQueue[1:]
		job := a.watchJobs[path]
		delete(a.watchJobs, path)
		a.watchWrite = true
		blockWrite := a.blockWrite
		writeErr := a.indexWriteErr
		gen := a.watchGen
		a.mu.Unlock()

		if blockWrite != nil {
			blockWrite()
		}
		if !job.ready {
			filled := job
			if !a.reuseProgress(&filled) {
				_, filled = a.prepareIndexAt(job.path, job.loaded, fileVersion{size: job.size, mod: job.mod, ok: job.hasVersion})
			}
			filled.analysisRevision = job.analysisRevision
			filled.seq = job.seq
			filled.watch = job.watch
			filled.attempts = job.attempts
			filled.emit = job.emit
			job = filled
		}
		var err error
		if writeErr != nil {
			err = writeErr()
		}
		if err == nil {
			updated := false
			if job.progressBase != nil {
				updated, err = a.store.IndexProgress(job.loaded, job.sum, *job.progressBase, job.fp)
			}
			if err == nil && !updated {
				err = a.store.IndexPrepared(job.loaded, job.sum, job.digest, job.eval, job.fp)
			}
		}
		a.finishIndexAttempt(job, err, gen)
	}
}

func indexBackoff(attempt int) time.Duration {
	delay := indexRetryBase
	for i := 1; i < attempt; i++ {
		delay *= 2
	}
	return delay
}

// finishIndexAttempt records a commit only when err is nil. A failed attempt
// keeps the same snapshot and retries with backoff, unless a newer snapshot
// was queued or the attempt budget is spent.
func (a *App) finishIndexAttempt(job indexJob, err error, gen uint64) {
	if err == nil {
		a.rememberPrepared(job)
		if job.emit {
			view := job.view
			a.emitTimeline(job.path, job.loaded, tail.Result{}, nil, &view, job.watch)
		}
		a.mu.Lock()
		if a.watchHigh[job.path] < job.seq {
			a.watchHigh[job.path] = job.seq
		}
		commit := a.onIndexCommit
		a.watchWrite = false
		a.watchCond.Broadcast()
		a.mu.Unlock()
		if commit != nil {
			commit(job.sum)
		}
		return
	}

	a.mu.Lock()
	a.watchWrite = false
	newer, hasNewer := a.watchJobs[job.path]
	giveUp := a.indexStop || a.indexPause || a.watchGen != gen || hasNewer || job.attempts+1 >= indexWriteAttempts
	if giveUp {
		if !hasNewer || newer.seq < job.seq {
			if a.watchFailed[job.path] < job.seq {
				a.watchFailed[job.path] = job.seq
			}
		}
		a.watchCond.Broadcast()
		a.mu.Unlock()
		return
	}
	job.attempts++
	delay := indexBackoff(job.attempts)
	a.watchCond.Broadcast()
	a.mu.Unlock()

	timer := time.NewTimer(delay)
	<-timer.C

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.indexStop || a.indexPause || a.watchGen != gen {
		if a.watchFailed[job.path] < job.seq {
			a.watchFailed[job.path] = job.seq
		}
		a.watchCond.Broadcast()
		return
	}
	if _, ok := a.watchJobs[job.path]; ok {
		return
	}
	a.watchJobs[job.path] = job
	a.watchQueue = append(a.watchQueue, job.path)
	a.watchCond.Broadcast()
}

// pauseIndex drops any queued batch and waits until the index worker leaves
// the database. scheduleIndexSync does nothing until resumeIndex.
func (a *App) pauseIndex() {
	a.mu.Lock()
	a.indexPause = true
	a.pendingGen++
	a.pendingIndex = nil
	a.pendingSkip = nil
	a.syncJob = nil
	a.watchJobs = map[string]indexJob{}
	a.watchQueue = nil
	a.watchGen++
	a.watchCond.Broadcast()
	for a.watchWrite {
		a.watchCond.Wait()
	}
	a.mu.Unlock()
}

func (a *App) resumeIndex() {
	a.mu.Lock()
	a.indexPause = false
	a.mu.Unlock()
}

// ClearIndex drops the derived index and leaves session logs and rules in place.
// Indexing is paused first so a batch queued before the clear cannot write the
// rows back as soon as the delete commits.
func (a *App) ClearIndex() (store.Status, error) {
	a.pauseIndex()
	defer a.resumeIndex()
	if err := a.store.Clear(); err != nil {
		return store.Status{}, err
	}
	status, err := a.store.Status()
	status.DBPath = abbreviate(status.DBPath)
	return status, err
}

// RebuildIndex clears the derived index and re-indexes every session log.
// The background worker is paused so rebuild is the only index task.
func (a *App) RebuildIndex() (store.Status, error) {
	listed, err := session.List("", time.Now())
	if err != nil {
		return store.Status{}, err
	}
	a.pauseIndex()
	defer a.resumeIndex()
	status, err := a.store.Rebuild(listed.Sessions, session.Open)
	status.DBPath = abbreviate(status.DBPath)
	return status, err
}
