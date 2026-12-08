// Package store keeps a local SQLite warehouse of indexed agent sessions. The
// source JSONL logs stay the only source of truth: every row here is derived
// from them and can be rebuilt at any time. The index is keyed by file path and
// guarded by (size, mtime, rules fingerprint) so unchanged sessions are never
// parsed twice.
package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite" // pure-Go SQLite driver

	"github.com/amlun/agentlens/internal/adapter"
	"github.com/amlun/agentlens/internal/analyze"
	"github.com/amlun/agentlens/internal/guardrails"
	"github.com/amlun/agentlens/internal/model"
	"github.com/amlun/agentlens/internal/session"
)

const (
	schemaVersion    = "2"
	memoryPath       = ":memory:"
	IndexReady       = "ready"
	IndexPartial     = "partial"
	IndexFailed      = "failed"
	failedRetryDelay = 30 * time.Second
)

// Store is a SQLite-backed session warehouse. It is safe for concurrent use:
// the database is limited to a single connection and every logical operation
// holds mu, so SQLITE_BUSY cannot occur even with background polling. Parsing
// session logs happens outside mu so readers are not blocked by slow files.
type Store struct {
	db         *sql.DB
	path       string
	mu         sync.Mutex // serializes database access
	syncGate   sync.Mutex // one SyncSessions / Rebuild / Clear at a time
	syncMu     sync.Mutex // one index commit at a time; released between batches
	onProgress ProgressFunc

	indexing   bool
	indexDone  int
	indexTotal int

	analyticsCache    map[string]AnalyticsDashboard
	analyticsRevision atomic.Uint64
}

// IndexedSummary is the cached per-session result shown in the session list.
type IndexedSummary struct {
	IndexStatus      string
	IndexError       string
	RiskLevel        string
	FindingCount     int
	EstimatedCostUSD float64
	Objective        string
}

// Status describes the warehouse for the maintenance card and live index progress.
type Status struct {
	DBPath          string `json:"dbPath"`
	FileSize        int64  `json:"fileSize"`
	IndexedSessions int    `json:"indexedSessions"`
	TotalFindings   int    `json:"totalFindings"`
	LastSyncedAt    string `json:"lastSyncedAt"`
	// Live background / rebuild progress (zero when idle).
	Indexing   bool `json:"indexing"`
	IndexDone  int  `json:"indexDone"`
	IndexTotal int  `json:"indexTotal"`
}

// ProgressFunc is notified as SyncSessions / Rebuild evaluates sessions that
// need a reparse. total is the number of stale/new files in the batch.
// failed is set on the final call when the batch was not committed.
type ProgressFunc func(done, total int, running, failed bool)

// DefaultPath returns <UserConfigDir>/AgentLens/index.db and creates the
// parent directory with owner-only permissions.
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir = filepath.Join(dir, "AgentLens")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return filepath.Join(dir, "index.db"), nil
}

// Open opens (creating if needed) the warehouse at dbPath. ":memory:" gives a
// private in-memory database.
func Open(dbPath string) (*Store, error) {
	if dbPath == "" {
		return nil, errors.New("数据库路径不能为空")
	}
	dsn := dbPath + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	if dbPath != memoryPath {
		if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
			return nil, err
		}
		dsn += "&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// One connection: serializes all access and keeps :memory: coherent.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)
	s := &Store{db: db, path: dbPath}
	if err := s.init(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.Close()
}

const schemaSQL = `
CREATE TABLE IF NOT EXISTS meta (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS guardrail_rules (
	id              TEXT PRIMARY KEY,
	name            TEXT NOT NULL DEFAULT '',
	description     TEXT NOT NULL DEFAULT '',
	category        TEXT NOT NULL DEFAULT '',
	severity        TEXT NOT NULL,
	enabled         INTEGER NOT NULL,
	built_in        INTEGER NOT NULL,
	target          TEXT NOT NULL DEFAULT '',
	pattern         TEXT NOT NULL DEFAULT '',
	threshold       REAL NOT NULL DEFAULT 0,
	threshold_unit  TEXT NOT NULL DEFAULT '',
	action_template TEXT NOT NULL DEFAULT '',
	sort_order      INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS sessions (
	path                 TEXT PRIMARY KEY,
	id                   TEXT NOT NULL DEFAULT '',
	agent                TEXT NOT NULL DEFAULT '',
	cwd                  TEXT NOT NULL DEFAULT '',
	project              TEXT NOT NULL DEFAULT '',
	version              TEXT NOT NULL DEFAULT '',
	objective            TEXT NOT NULL DEFAULT '',
	activity             TEXT NOT NULL DEFAULT '',
	file_size            INTEGER NOT NULL DEFAULT 0,
	mtime_ns             INTEGER NOT NULL DEFAULT 0,
	rules_fingerprint    TEXT NOT NULL DEFAULT '',
	processing_fingerprint TEXT NOT NULL DEFAULT '',
	index_status         TEXT NOT NULL DEFAULT 'ready',
	index_error          TEXT NOT NULL DEFAULT '',
	retry_after_ns       INTEGER NOT NULL DEFAULT 0,
	revision             INTEGER NOT NULL DEFAULT 0,
	risk_level           TEXT NOT NULL DEFAULT 'none',
	risk_score           INTEGER NOT NULL DEFAULT 0,
	finding_count        INTEGER NOT NULL DEFAULT 0,
	p0_count             INTEGER NOT NULL DEFAULT 0,
	p1_count             INTEGER NOT NULL DEFAULT 0,
	estimated_cost_usd   REAL NOT NULL DEFAULT 0,
	cache_saved_usd      REAL NOT NULL DEFAULT 0,
	input_tokens         INTEGER NOT NULL DEFAULT 0,
	cached_tokens        INTEGER NOT NULL DEFAULT 0,
	output_tokens        INTEGER NOT NULL DEFAULT 0,
	total_tools          INTEGER NOT NULL DEFAULT 0,
	files_modified       INTEGER NOT NULL DEFAULT 0,
	files_read           INTEGER NOT NULL DEFAULT 0,
	verify_runs          INTEGER NOT NULL DEFAULT 0,
	verify_passed        INTEGER NOT NULL DEFAULT 0,
	mutated_after_verify INTEGER NOT NULL DEFAULT 0,
	unresolved_failures  INTEGER NOT NULL DEFAULT 0,
	resolved_failures    INTEGER NOT NULL DEFAULT 0,
	indexed_at           TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_sessions_project ON sessions(project);
CREATE INDEX IF NOT EXISTS idx_sessions_mtime ON sessions(mtime_ns);
CREATE INDEX IF NOT EXISTS idx_sessions_mtime_path ON sessions(mtime_ns, path);
CREATE TABLE IF NOT EXISTS session_facts (
 session_path TEXT PRIMARY KEY,
 facts_json TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS file_touches (
	session_path        TEXT NOT NULL,
	file_path           TEXT NOT NULL,
	resource_key        TEXT NOT NULL,
	resolved_path       TEXT NOT NULL DEFAULT '',
	last_event_id       TEXT NOT NULL DEFAULT '',
	reads               INTEGER NOT NULL DEFAULT 0,
	writes              INTEGER NOT NULL DEFAULT 0,
	deletes             INTEGER NOT NULL DEFAULT 0,
	sensitive           INTEGER NOT NULL DEFAULT 0,
	is_outside_cwd      INTEGER NOT NULL DEFAULT 0,
	associated_failures INTEGER NOT NULL DEFAULT 0,
	last_line           INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (session_path, resource_key)
);
CREATE INDEX IF NOT EXISTS idx_file_touches_file ON file_touches(file_path);
CREATE INDEX IF NOT EXISTS idx_file_touches_resource ON file_touches(resource_key);
CREATE TABLE IF NOT EXISTS rule_findings (
	session_path  TEXT NOT NULL,
	rule_id       TEXT NOT NULL,
	severity      TEXT NOT NULL,
	severity_rank INTEGER NOT NULL,
	title         TEXT NOT NULL DEFAULT '',
	message       TEXT NOT NULL DEFAULT '',
	action_cmd    TEXT NOT NULL DEFAULT '',
	evidence_json TEXT NOT NULL DEFAULT '[]',
	line          INTEGER NOT NULL DEFAULT 0,
	count         INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (session_path, rule_id)
);
CREATE INDEX IF NOT EXISTS idx_rule_findings_rank ON rule_findings(severity_rank, session_path);
`

func (s *Store) init() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx := context.Background()
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`); err != nil {
		return err
	}
	var version string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = 'schema_version'`).Scan(&version)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil && version != schemaVersion {
		// The index is derived data: drop it and let the next sync rebuild it.
		for _, table := range []string{"sessions", "file_touches", "rule_findings", "session_facts"} {
			if _, err := s.db.ExecContext(ctx, `DROP TABLE IF EXISTS `+table); err != nil {
				return err
			}
		}
		if err := setMeta(s.db, "last_synced_at", ""); err != nil {
			return err
		}
	}
	if _, err := s.db.ExecContext(ctx, schemaSQL); err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO meta(key, value) VALUES('schema_version', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, schemaVersion)
	if err != nil {
		return err
	}
	return s.refreshFingerprint(s.db)
}

// execer is the common surface of *sql.DB and *sql.Tx.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func setMeta(q execer, key, value string) error {
	_, err := q.ExecContext(context.Background(), `INSERT INTO meta(key, value) VALUES(?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

func getMeta(q execer, key string) string {
	var v string
	if err := q.QueryRowContext(context.Background(), `SELECT value FROM meta WHERE key = ?`, key).Scan(&v); err != nil {
		return ""
	}
	return v
}

// refreshFingerprint recomputes meta.rules_fingerprint from the stored rules.
func (s *Store) refreshFingerprint(q execer) error {
	rules, err := loadRules(q)
	if err != nil {
		return err
	}
	return setMeta(q, "rules_fingerprint", guardrails.RulesFingerprint(rules))
}

// ---- rules ----

// ListRules returns the built-in rules in canonical order with persisted
// overrides applied, followed by user-created custom rules.
func (s *Store) ListRules() ([]guardrails.Rule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return loadRules(s.db)
}

func loadRules(q execer) ([]guardrails.Rule, error) {
	rows, err := q.QueryContext(context.Background(), `SELECT id, name, description, category, severity, enabled, built_in,
		target, pattern, threshold, threshold_unit, action_template FROM guardrail_rules ORDER BY sort_order, rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	saved := map[string]guardrails.Rule{}
	var custom []guardrails.Rule
	for rows.Next() {
		var r guardrails.Rule
		var enabled, builtIn int
		if err := rows.Scan(&r.ID, &r.Name, &r.Description, &r.Category, &r.Severity, &enabled, &builtIn,
			&r.Target, &r.Pattern, &r.Threshold, &r.ThresholdUnit, &r.ActionTemplate); err != nil {
			return nil, err
		}
		r.Enabled, r.BuiltIn = enabled != 0, builtIn != 0
		if r.BuiltIn {
			saved[r.ID] = r
		} else {
			custom = append(custom, r)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	defaults := guardrails.DefaultRules()
	out := make([]guardrails.Rule, 0, len(defaults)+len(custom))
	for _, def := range defaults {
		if o, ok := saved[def.ID]; ok {
			def = applyOverride(def, o)
		}
		out = append(out, def)
	}
	return append(out, custom...), nil
}

// applyOverride copies only the user-editable fields onto a built-in rule.
func applyOverride(def, o guardrails.Rule) guardrails.Rule {
	def.Enabled = o.Enabled
	def.Severity = o.Severity
	if def.Pattern != "" && o.Pattern != "" {
		def.Pattern = o.Pattern
	}
	if def.ThresholdUnit != "" {
		def.Threshold = o.Threshold
	}
	def.ActionTemplate = o.ActionTemplate
	return def
}

func validSeverity(sev string) bool {
	return sev == guardrails.SeverityP0 || sev == guardrails.SeverityP1 || sev == guardrails.SeverityP2
}

func compilePattern(name, pattern string) error {
	if _, err := regexp.Compile(pattern); err != nil {
		return fmt.Errorf("规则「%s」的正则表达式无效：%v", name, err)
	}
	return nil
}

// SaveRule validates and persists a built-in override or a custom rule, then
// refreshes the rules fingerprint so the next sync re-evaluates sessions.
func (s *Store) SaveRule(rule guardrails.Rule) ([]guardrails.Rule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rule.ID = strings.TrimSpace(rule.ID)
	rule.Name = strings.TrimSpace(rule.Name)

	var base *guardrails.Rule
	for _, def := range guardrails.DefaultRules() {
		if def.ID == rule.ID {
			d := def
			base = &d
			break
		}
	}
	if !validSeverity(rule.Severity) {
		return nil, fmt.Errorf("规则级别无效：%q（应为 p0、p1 或 p2）", rule.Severity)
	}
	var toSave guardrails.Rule
	switch {
	case base != nil && !rule.BuiltIn:
		return nil, fmt.Errorf("规则 ID「%s」与内置规则冲突，请换一个 ID", rule.ID)
	case base != nil:
		if rule.Pattern != "" && rule.Pattern != base.Pattern {
			if err := compilePattern(base.Name, rule.Pattern); err != nil {
				return nil, err
			}
		}
		if rule.Threshold < 0 {
			return nil, errors.New("阈值不能为负数")
		}
		toSave = applyOverride(*base, rule)
		toSave.Description = base.Description
	case rule.BuiltIn:
		return nil, fmt.Errorf("未知的内置规则：%s", rule.ID)
	default:
		if rule.Name == "" {
			return nil, errors.New("自定义规则需要名称")
		}
		if rule.Target != "path_regex" && rule.Target != "command_regex" {
			return nil, fmt.Errorf("自定义规则的匹配目标无效：%q（应为 path_regex 或 command_regex）", rule.Target)
		}
		if strings.TrimSpace(rule.Pattern) == "" {
			return nil, errors.New("自定义规则需要填写正则表达式")
		}
		if err := compilePattern(rule.Name, rule.Pattern); err != nil {
			return nil, err
		}
		if rule.ID == "" {
			var buf [5]byte
			if _, err := rand.Read(buf[:]); err != nil {
				return nil, err
			}
			rule.ID = "custom_" + hex.EncodeToString(buf[:])
		}
		toSave = rule
		toSave.BuiltIn = false
		toSave.Category = "custom"
		toSave.Threshold, toSave.ThresholdUnit = 0, ""
	}

	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var order int
	if err := tx.QueryRow(`SELECT COALESCE(MAX(sort_order), 0) + 1 FROM guardrail_rules`).Scan(&order); err != nil {
		return nil, err
	}
	_, err = tx.Exec(`INSERT INTO guardrail_rules(id, name, description, category, severity, enabled, built_in,
			target, pattern, threshold, threshold_unit, action_template, sort_order)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name, description = excluded.description,
			category = excluded.category, severity = excluded.severity, enabled = excluded.enabled,
			target = excluded.target, pattern = excluded.pattern, threshold = excluded.threshold,
			threshold_unit = excluded.threshold_unit, action_template = excluded.action_template`,
		toSave.ID, toSave.Name, toSave.Description, toSave.Category, toSave.Severity, boolInt(toSave.Enabled),
		boolInt(toSave.BuiltIn), toSave.Target, toSave.Pattern, toSave.Threshold, toSave.ThresholdUnit,
		toSave.ActionTemplate, order)
	if err != nil {
		return nil, err
	}
	if err := s.refreshFingerprint(tx); err != nil {
		return nil, err
	}
	rules, err := loadRules(tx)
	if err != nil {
		return nil, err
	}
	return rules, tx.Commit()
}

// DeleteCustomRule removes a user-created rule. Built-in rules cannot be
// deleted, only disabled or reset.
func (s *Store) DeleteCustomRule(id string) ([]guardrails.Rule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`DELETE FROM guardrail_rules WHERE id = ? AND built_in = 0`, id)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, fmt.Errorf("未找到自定义规则「%s」（内置规则不能删除，只能停用或恢复默认）", id)
	}
	if err := s.refreshFingerprint(tx); err != nil {
		return nil, err
	}
	rules, err := loadRules(tx)
	if err != nil {
		return nil, err
	}
	return rules, tx.Commit()
}

// ResetRules drops every override and custom rule, restoring the defaults.
func (s *Store) ResetRules() ([]guardrails.Rule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM guardrail_rules`); err != nil {
		return nil, err
	}
	if err := s.refreshFingerprint(tx); err != nil {
		return nil, err
	}
	rules, err := loadRules(tx)
	if err != nil {
		return nil, err
	}
	return rules, tx.Commit()
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// ---- indexing ----

type indexed struct {
	facts                                                       SessionFacts
	path, id, agent, cwd, project, version, objective, activity string
	size, mtimeNS                                               int64
	fingerprint                                                 string
	digest                                                      analyze.Digest
	eval                                                        guardrails.Evaluation
	usage                                                       model.Usage
	touches                                                     []touchRow
	status, indexError, processingFingerprint                   string
	retryAfterNS                                                int64
}

type touchRow struct {
	path                                   string
	resourceKey, resolvedPath, lastEventID string
	reads, writes, deletes                 int
	sensitive, outside                     bool
	failures                               int
	lastLine                               uint64
}

func mtimeNS(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixNano()
}

// ProjectName is the display name of a working directory.
func ProjectName(cwd string) string {
	cwd = strings.TrimSpace(cwd)
	if cwd == "" || cwd == "-" {
		return "未知项目"
	}
	base := filepath.Base(filepath.Clean(cwd))
	if base == "." || base == string(filepath.Separator) || base == "" {
		return cwd
	}
	return base
}

// build evaluates one parsed session. It is a pure function of its inputs.
func build(sess model.Session, sum session.Summary, rules []guardrails.Rule, fp string) (indexed, analyze.Digest, guardrails.Evaluation) {
	if sess.CWD == "" {
		sess.CWD = sum.CWD
	}
	digest := analyze.ComputeDigest(sess)
	eval := guardrails.Evaluate(sess, digest, sum.Activity, rules)
	return assemble(sess, sum, digest, eval, fp), digest, eval
}

// assemble stores an evaluation that the caller already computed.
func assemble(sess model.Session, sum session.Summary, digest analyze.Digest, eval guardrails.Evaluation, fp string) indexed {
	cwd := sess.CWD
	if strings.TrimSpace(cwd) == "" {
		cwd = sum.CWD
	}
	rec := indexed{
		path: sum.Path, id: sess.ID, agent: sess.Agent, cwd: cwd, project: ProjectName(cwd),
		version: sess.Version, objective: sum.Objective, activity: sum.Activity,
		size: sum.Size, mtimeNS: mtimeNS(sum.UpdatedAt), fingerprint: fp,
		digest: digest, eval: eval, usage: sess.Usage,
		status: IndexReady, processingFingerprint: processingFingerprint(fp),
	}
	rec.status = SessionIndexStatus(sess)
	rec.facts = sourceFacts(sess)
	rec.facts.SourceSize = sum.Size
	rec.facts.SourceMtimeNS = mtimeNS(sum.UpdatedAt)
	rec.facts.ParserVersion = adapter.ParserVersion
	rec.facts.AnalysisVersion = analyze.AnalysisVersion
	rec.facts.PricingVersion = guardrails.PricingVersion
	if rec.path == "" {
		rec.path = sess.Path
	}
	if rec.id == "" {
		rec.id = sum.ID
	}
	if rec.agent == "" {
		rec.agent = sum.Agent
	}
	if rec.version == "" {
		rec.version = sum.Version
	}
	if rec.objective == "" {
		rec.objective = digest.Objective
	}

	failures := map[string]int{}
	if sess.CWD == "" {
		sess.CWD = cwd
	}
	resolver := model.NewPathResolver(sess)
	for _, e := range sess.Events {
		if e.Type != model.ToolEvent || e.Tool == nil || e.Tool.State != model.Failed {
			continue
		}
		seen := map[string]bool{}
		for _, t := range analyze.TouchesOf(e.Tool) {
			key := resolver.Resolve(e, t).Key
			if !seen[key] {
				seen[key] = true
				failures[key]++
			}
		}
	}
	for _, f := range digest.Files {
		if f.ResourceKey == "" {
			ref := resolver.Resolve(model.Event{}, model.PathTouch{Path: f.Path})
			f.ResourceKey, f.ResolvedPath = ref.Key, ref.ResolvedPath
		}
		resolved := f.ResolvedPath
		if resolved == "" {
			resolved = f.Path
		}
		rec.touches = append(rec.touches, touchRow{
			path: f.Path, reads: f.Reads, writes: f.Writes, deletes: f.Deletes,
			resourceKey: f.ResourceKey, resolvedPath: f.ResolvedPath, lastEventID: f.LastEventID,
			sensitive: f.Sensitive, outside: guardrails.IsOutsideWorkspace(cwd, resolved),
			failures: failures[f.ResourceKey], lastLine: f.LastLine,
		})
	}
	return rec
}

func processingFingerprint(rulesFP string) string {
	return strings.Join([]string{adapter.ParserVersion, analyze.AnalysisVersion, guardrails.EvaluationVersion, guardrails.PricingVersion, rulesFP}, ":")
}

// SessionIndexStatus describes evidence coverage, independently of risk level.
func SessionIndexStatus(sess model.Session) string {
	if sess.Coverage.Unknown > 0 {
		return IndexPartial
	}
	for _, event := range sess.Events {
		if event.Type == model.ParseWarning {
			return IndexPartial
		}
	}
	return IndexReady
}

func minimalRecord(sum session.Summary, fp string, cause error) indexed {
	return indexed{
		facts: SessionFacts{SourceSize: sum.Size, SourceMtimeNS: mtimeNS(sum.UpdatedAt), ParserVersion: adapter.ParserVersion, AnalysisVersion: analyze.AnalysisVersion, PricingVersion: guardrails.PricingVersion},
		path:  sum.Path, id: sum.ID, agent: sum.Agent, cwd: sum.CWD, project: ProjectName(sum.CWD),
		version: sum.Version, objective: sum.Objective, activity: sum.Activity,
		size: sum.Size, mtimeNS: mtimeNS(sum.UpdatedAt), fingerprint: fp,
		eval: guardrails.Evaluation{RiskLevel: "unknown"}, status: IndexFailed,
		indexError: cause.Error(), retryAfterNS: time.Now().Add(failedRetryDelay).UnixNano(),
		processingFingerprint: processingFingerprint(fp),
	}
}

func (r indexed) summary() IndexedSummary {
	level := r.eval.RiskLevel
	if level == "" {
		level = guardrails.SeverityNone
	}
	return IndexedSummary{
		IndexStatus: r.status, IndexError: r.indexError,
		RiskLevel: level, FindingCount: r.eval.FindingCount,
		EstimatedCostUSD: r.eval.Cost.TotalUSD, Objective: r.objective,
	}
}

func severityRank(sev string) int {
	switch sev {
	case guardrails.SeverityP0:
		return 0
	case guardrails.SeverityP1:
		return 1
	default:
		return 2
	}
}

// writeSession replaces every row of one session inside tx.
func writeSession(tx *sql.Tx, r indexed) error {
	level := r.eval.RiskLevel
	if level == "" {
		level = guardrails.SeverityNone
	}
	p0, p1 := 0, 0
	for _, f := range r.eval.Findings {
		switch f.Severity {
		case guardrails.SeverityP0:
			p0++
		case guardrails.SeverityP1:
			p1++
		}
	}
	d := r.digest
	if _, err := tx.Exec(`INSERT OR REPLACE INTO sessions(path, id, agent, cwd, project, version, objective, activity,
			file_size, mtime_ns, rules_fingerprint, risk_level, risk_score, finding_count, p0_count, p1_count,
			estimated_cost_usd, cache_saved_usd, input_tokens, cached_tokens, output_tokens, total_tools,
			files_modified, files_read, verify_runs, verify_passed, mutated_after_verify,
			unresolved_failures, resolved_failures, indexed_at, processing_fingerprint, index_status, index_error, retry_after_ns, revision)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, (SELECT COALESCE(MAX(revision), 0) + 1 FROM sessions WHERE path = ?))`,
		r.path, r.id, r.agent, r.cwd, r.project, r.version, r.objective, r.activity,
		r.size, r.mtimeNS, r.fingerprint, level, r.eval.RiskScore, r.eval.FindingCount, p0, p1,
		r.eval.Cost.TotalUSD, r.eval.Cost.CacheSavedUSD, r.usage.Input, r.usage.CachedInput, r.usage.Output, d.TotalTools,
		d.FilesModified, d.FilesRead, d.VerifyRuns, d.VerifyPassed, boolInt(d.MutatedAfterVerify),
		d.UnresolvedFailures, d.ResolvedFailures, time.Now().UTC().Format(time.RFC3339Nano),
		r.processingFingerprint, r.status, r.indexError, r.retryAfterNS, r.path); err != nil {
		return err
	}
	facts, err := json.Marshal(r.facts)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(`INSERT OR REPLACE INTO session_facts(session_path,facts_json) VALUES(?,?)`, r.path, string(facts)); err != nil {
		return err
	}

	if _, err := tx.Exec(`DELETE FROM file_touches WHERE session_path = ?`, r.path); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM rule_findings WHERE session_path = ?`, r.path); err != nil {
		return err
	}
	for _, t := range r.touches {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO file_touches(session_path, file_path, reads, writes, deletes,
				sensitive, is_outside_cwd, associated_failures, last_line, resource_key, resolved_path, last_event_id) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			r.path, t.path, t.reads, t.writes, t.deletes, boolInt(t.sensitive), boolInt(t.outside), t.failures, t.lastLine, t.resourceKey, t.resolvedPath, t.lastEventID); err != nil {
			return err
		}
	}
	for _, f := range r.eval.Findings {
		evidence, _ := json.Marshal(f.EvidenceIDs)
		if f.EvidenceIDs == nil {
			evidence = []byte("[]")
		}
		if _, err := tx.Exec(`INSERT OR REPLACE INTO rule_findings(session_path, rule_id, severity, severity_rank, title,
				message, action_cmd, evidence_json, line, count) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			r.path, f.RuleID, f.Severity, severityRank(f.Severity), f.Title, f.WhyItMatters, f.ActionCmd,
			string(evidence), f.FirstLine, f.Count); err != nil {
			return err
		}
	}
	return nil
}

type existingRow struct {
	size, mtimeNS                 int64
	fingerprint                   string
	processingFingerprint, status string
	retryAfterNS, revision        int64
	cached                        IndexedSummary
}

func loadExisting(q execer) (map[string]existingRow, error) {
	rows, err := q.QueryContext(context.Background(), `SELECT path, file_size, mtime_ns, rules_fingerprint, risk_level,
		finding_count, estimated_cost_usd, objective, processing_fingerprint, index_status, index_error, retry_after_ns, revision FROM sessions`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]existingRow{}
	for rows.Next() {
		var path string
		var r existingRow
		if err := rows.Scan(&path, &r.size, &r.mtimeNS, &r.fingerprint, &r.cached.RiskLevel,
			&r.cached.FindingCount, &r.cached.EstimatedCostUSD, &r.cached.Objective, &r.processingFingerprint, &r.status, &r.cached.IndexError, &r.retryAfterNS, &r.revision); err != nil {
			return nil, err
		}
		r.cached.IndexStatus = r.status
		out[path] = r
	}
	return out, rows.Err()
}

// SetProgressHandler registers a listener for SyncSessions / Rebuild progress.
// The handler must not call back into the Store.
func (s *Store) SetProgressHandler(fn ProgressFunc) {
	s.mu.Lock()
	s.onProgress = fn
	s.mu.Unlock()
}

func (s *Store) reportProgress(done, total int, running, failed bool) {
	s.mu.Lock()
	s.indexing = running
	s.indexDone = done
	s.indexTotal = total
	fn := s.onProgress
	s.mu.Unlock()
	if fn != nil {
		fn(done, total, running, failed)
	}
}

// CachedSummaries returns whatever is already in SQLite without opening any
// session logs. Used by the desktop list path so the UI can paint immediately
// while a background SyncSessions catches up.
func (s *Store) CachedSummaries() (map[string]IndexedSummary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, err := loadExisting(s.db)
	if err != nil {
		return nil, err
	}
	out := make(map[string]IndexedSummary, len(existing))
	for path, row := range existing {
		out[path] = row.cached
	}
	return out, nil
}

// SyncSessions brings the index in line with summaries. A session whose
// (size, mtime, rules fingerprint) is unchanged is answered from SQLite
// without calling openFn; changed or new sessions are parsed, evaluated and
// written a session at a time so an interactive index can commit between files;
// sessions missing from summaries are pruned.
// skipParse paths that are present in summaries are not parsed and their
// existing rows are left untouched. Absence from summaries still prunes,
// whether or not the path is listed in skipParse.
// A file openFn cannot parse never aborts the batch: it is recorded as a
// failed row with retry backoff; it is not treated as evaluated evidence.
func (s *Store) SyncSessions(summaries []session.Summary, openFn func(path string) (model.Session, error), skipParse ...string) (map[string]IndexedSummary, error) {
	s.syncGate.Lock()
	defer s.syncGate.Unlock()
	cur, err := s.openSync(summaries, false, skipParse)
	if err != nil {
		return nil, err
	}
	if _, err := cur.Advance(openFn, 0); err != nil {
		return nil, err
	}
	return cur.result, nil
}

// SyncCursor is one directory scan. The baseline and remaining work are fixed
// when the cursor opens, so a session indexed between batches is not treated
// as part of the scan and is not pruned when the scan finishes.
type SyncCursor struct {
	store     *Store
	summaries []session.Summary
	baseline  map[string]existingRow
	fp        string
	rules     []guardrails.Rule
	work      []syncWork
	next      int
	result    map[string]IndexedSummary
	started   bool
}

// OpenSync captures the index baseline and the sessions this scan will write.
// Later Advance calls continue that same task.
func (s *Store) OpenSync(summaries []session.Summary, skipParse ...string) (*SyncCursor, error) {
	return s.openSync(summaries, false, skipParse)
}

func (s *Store) openSync(summaries []session.Summary, force bool, skipParse []string) (*SyncCursor, error) {
	s.mu.Lock()
	rules, err := loadRules(s.db)
	var existing map[string]existingRow
	if err == nil && !force {
		existing, err = loadExisting(s.db)
	}
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	fp := guardrails.RulesFingerprint(rules)
	skip := make(map[string]struct{}, len(skipParse))
	for _, path := range skipParse {
		if path != "" {
			skip[path] = struct{}{}
		}
	}
	cur := &SyncCursor{
		store: s, summaries: summaries, baseline: existing, fp: fp, rules: rules,
		result: make(map[string]IndexedSummary, len(summaries)),
	}
	for _, sum := range summaries {
		if sum.Path == "" {
			continue
		}
		row, had := existing[sum.Path]
		if _, ok := skip[sum.Path]; ok {
			if had {
				cur.result[sum.Path] = row.cached
			}
			continue
		}
		if !force && had && row.size == sum.Size && row.mtimeNS == mtimeNS(sum.UpdatedAt) && row.fingerprint == fp && row.processingFingerprint == processingFingerprint(fp) && (row.status != IndexFailed || time.Now().UnixNano() < row.retryAfterNS) {
			cur.result[sum.Path] = row.cached
			continue
		}
		item := syncWork{sum: sum, hadBase: had}
		if had {
			item.baseSize, item.baseMtime, item.baseFP, item.baseRevision = row.size, row.mtimeNS, row.fingerprint, row.revision
		}
		cur.work = append(cur.work, item)
	}
	return cur, nil
}

// Advance writes up to limit sessions from this scan. limit < 1 writes the
// rest. more is false after the scan has committed its last session and pruned.
func (c *SyncCursor) Advance(openFn func(path string) (model.Session, error), limit int) (more bool, err error) {
	if c == nil {
		return false, nil
	}
	if c.next >= len(c.work) {
		if c.started || len(c.work) > 0 {
			return false, nil
		}
		// Every baseline row is retained and none needs parsing. Nothing can
		// be deleted by this scan, including rows created after its baseline.
		unchanged := true
		for path := range c.baseline {
			if _, kept := c.result[path]; !kept {
				unchanged = false
				break
			}
		}
		if unchanged {
			c.started = true
			return false, nil
		}
	}
	total := len(c.work)
	if total > 0 && !c.started {
		c.store.reportProgress(0, total, true, false)
		c.started = true
	}
	processed := 0
	var fresh []staged
	flush := func(final bool) error {
		kept, err := c.store.commitBatch(fresh, c.summaries, c.fp, c.baseline, final)
		fresh = nil
		for path, sum := range kept {
			c.result[path] = sum
		}
		return err
	}
	for c.next < len(c.work) {
		item := c.work[c.next]
		sum := item.sum
		var rec indexed
		sess, openErr := openFn(sum.Path)
		if openErr != nil {
			rec = minimalRecord(sum, c.fp, openErr)
		} else {
			rec, _, _ = build(sess, sum, c.rules, c.fp)
			rec.path = sum.Path
		}
		c.result[sum.Path] = rec.summary()
		fresh = append(fresh, staged{rec: rec, hadBase: item.hadBase, baseSize: item.baseSize, baseMtime: item.baseMtime, baseFP: item.baseFP, baseRevision: item.baseRevision})
		c.next++
		processed++
		final := c.next == len(c.work)
		c.store.reportProgress(c.next, total, true, false)
		if err := flush(final); err != nil {
			c.store.reportProgress(c.next, total, false, true)
			return false, err
		}
		if !final && limit > 0 && processed >= limit {
			return true, nil
		}
	}
	if len(c.work) == 0 {
		if err := flush(true); err != nil {
			return false, err
		}
	}
	if total > 0 {
		c.store.reportProgress(total, total, false, false)
	}
	c.started = true
	return false, nil
}

// SyncSome indexes at most limit sessions that still need work, then returns.
// Each call starts its own scan. A multi-batch sync must use one SyncCursor
// so the prune baseline stays the one captured at the start.
func (s *Store) SyncSome(summaries []session.Summary, openFn func(path string) (model.Session, error), limit int, skipParse ...string) (more bool, err error) {
	if limit < 1 {
		limit = 1
	}
	cur, err := s.OpenSync(summaries, skipParse...)
	if err != nil {
		return false, err
	}
	return cur.Advance(openFn, limit)
}

type syncWork struct {
	sum                 session.Summary
	hadBase             bool
	baseSize, baseMtime int64
	baseFP              string
	baseRevision        int64
}

// staged is one parsed session plus the row version it was based on.
// A commit skips the write when that version is no longer current.
type staged struct {
	rec                 indexed
	hadBase             bool
	baseSize, baseMtime int64
	baseFP              string
	baseRevision        int64
}

// commitBatch writes recs that still match the version observed when they were
// parsed. A row whose size, mtime, or rules fingerprint changed in the meantime
// is left alone. The returned map is the stored summary for each skipped path.
// The final batch deletes only rows that already existed in baseline and still
// have that same version. Rows created or updated after the scan started stay.
// The commit lock is not held while logs are parsed.
func (s *Store) commitBatch(recs []staged, summaries []session.Summary, fp string, baseline map[string]existingRow, final bool) (map[string]IndexedSummary, error) {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	skipped := map[string]IndexedSummary{}
	changed := false
	for _, item := range recs {
		current, ok, err := sessionVersion(tx, item.rec.path)
		if err != nil {
			return nil, err
		}
		if !sameBase(item, current, ok) {
			if ok {
				skipped[item.rec.path] = current.cached
			}
			continue
		}
		if err := writeSession(tx, item.rec); err != nil {
			return nil, err
		}
		changed = true
	}
	if final {
		keep := make(map[string]bool, len(summaries))
		for _, sum := range summaries {
			if sum.Path != "" {
				keep[sum.Path] = true
			}
		}
		all, err := loadExisting(tx)
		if err != nil {
			return nil, err
		}
		for path, row := range all {
			if keep[path] {
				continue
			}
			base, had := baseline[path]
			if !had || row.size != base.size || row.mtimeNS != base.mtimeNS || row.fingerprint != base.fingerprint || row.revision != base.revision {
				continue
			}
			if _, err := tx.Exec(`DELETE FROM sessions WHERE path = ?`, path); err != nil {
				return nil, err
			}
			changed = true
		}
		if _, err := tx.Exec(`DELETE FROM file_touches WHERE session_path NOT IN (SELECT path FROM sessions)`); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`DELETE FROM rule_findings WHERE session_path NOT IN (SELECT path FROM sessions)`); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`DELETE FROM session_facts WHERE session_path NOT IN (SELECT path FROM sessions)`); err != nil {
			return nil, err
		}
		if err := setMeta(tx, "last_synced_at", time.Now().UTC().Format(time.RFC3339)); err != nil {
			return nil, err
		}
		if err := setMeta(tx, "rules_fingerprint", fp); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	if changed {
		s.invalidateAnalyticsCacheLocked()
	}
	return skipped, nil
}

func sessionVersion(tx *sql.Tx, path string) (existingRow, bool, error) {
	var row existingRow
	err := tx.QueryRow(`SELECT file_size, mtime_ns, rules_fingerprint, risk_level, finding_count, estimated_cost_usd, objective, processing_fingerprint, index_status, index_error, retry_after_ns, revision FROM sessions WHERE path = ?`, path).
		Scan(&row.size, &row.mtimeNS, &row.fingerprint, &row.cached.RiskLevel, &row.cached.FindingCount, &row.cached.EstimatedCostUSD, &row.cached.Objective, &row.processingFingerprint, &row.status, &row.cached.IndexError, &row.retryAfterNS, &row.revision)
	if err == sql.ErrNoRows {
		return existingRow{}, false, nil
	}
	if err != nil {
		return existingRow{}, false, err
	}
	row.cached.IndexStatus = row.status
	return row, true, nil
}

// sameBase reports whether the stored row is still the version this parse
// started from. A missing row matches only a parse that also saw no row.
func sameBase(item staged, current existingRow, ok bool) bool {
	if !ok {
		return !item.hadBase
	}
	if !item.hadBase {
		return false
	}
	return current.size == item.baseSize && current.mtimeNS == item.baseMtime && current.fingerprint == item.baseFP && current.revision == item.baseRevision
}

// IndexOne evaluates and indexes a session that was just parsed (live watch or
// an explicit open) and returns the digest and evaluation for the caller.
func (s *Store) IndexOne(sess model.Session, sum session.Summary) (analyze.Digest, guardrails.Evaluation, error) {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	s.mu.Lock()
	rules, err := loadRules(s.db)
	s.mu.Unlock()
	if err != nil {
		return analyze.Digest{}, guardrails.Evaluation{}, err
	}
	fp := guardrails.RulesFingerprint(rules)
	if sum.Path == "" {
		sum.Path = sess.Path
	}
	rec, digest, eval := build(sess, sum, rules, fp)
	return digest, eval, s.writeIndexed(rec)
}

// IndexPrepared writes a digest and evaluation the caller already computed.
// It does not evaluate the session again.
func (s *Store) IndexPrepared(sess model.Session, sum session.Summary, digest analyze.Digest, eval guardrails.Evaluation, fp string) error {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	if sum.Path == "" {
		sum.Path = sess.Path
	}
	return s.writeIndexed(assemble(sess, sum, digest, eval, fp))
}

func (s *Store) writeIndexed(rec indexed) error {
	if rec.path == "" {
		return errors.New("会话缺少文件路径，无法写入索引")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := writeSession(tx, rec); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.invalidateAnalyticsCacheLocked()
	return nil
}

// Clear drops derived rows and keeps guardrail rules. Source logs are not touched.
func (s *Store) Clear() error {
	s.syncGate.Lock()
	defer s.syncGate.Unlock()
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	return s.clearLocked()
}

func (s *Store) clearLocked() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, table := range []string{"rule_findings", "file_touches", "session_facts", "sessions"} {
		if _, err = tx.Exec(`DELETE FROM ` + table); err != nil {
			return err
		}
	}
	if err = setMeta(tx, "last_synced_at", ""); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	s.invalidateAnalyticsCacheLocked()
	return nil
}

// Rebuild clears every indexed table (keeping guardrail_rules) and re-indexes
// all summaries from the source logs.
func (s *Store) Rebuild(summaries []session.Summary, openFn func(path string) (model.Session, error)) (Status, error) {
	s.syncGate.Lock()
	defer s.syncGate.Unlock()
	s.syncMu.Lock()
	err := s.clearLocked()
	s.syncMu.Unlock()
	if err != nil {
		return Status{}, err
	}
	cur, err := s.openSync(summaries, true, nil)
	if err != nil {
		return Status{}, err
	}
	if _, err = cur.Advance(openFn, 0); err != nil {
		return Status{}, err
	}
	return s.Status()
}

// Status reports the warehouse location, size and index counters.
func (s *Store) Status() (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := Status{
		DBPath:     s.path,
		Indexing:   s.indexing,
		IndexDone:  s.indexDone,
		IndexTotal: s.indexTotal,
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM sessions`).Scan(&st.IndexedSessions); err != nil {
		return st, err
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM rule_findings`).Scan(&st.TotalFindings); err != nil {
		return st, err
	}
	st.LastSyncedAt = getMeta(s.db, "last_synced_at")
	if s.path != memoryPath {
		for _, suffix := range []string{"", "-wal"} {
			if info, err := os.Stat(s.path + suffix); err == nil {
				st.FileSize += info.Size()
			}
		}
	}
	return st, nil
}
