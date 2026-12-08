package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	maxHotspots = 30
	maxFindings = 100
)

// AnalyticsRevision changes after each committed index mutation, including
// watched-session writes and deletion-only scans without progress events.
// It is process-local and reading it never queries SQLite or session logs.
func (s *Store) AnalyticsRevision() uint64 {
	return s.analyticsRevision.Load()
}

func (s *Store) invalidateAnalyticsCacheLocked() {
	s.analyticsCache = nil
	s.analyticsRevision.Add(1)
}

type DailyBucket struct {
	Date     string  `json:"date"` // YYYY-MM-DD, local time
	Sessions int     `json:"sessions"`
	CostUSD  float64 `json:"costUsd"`
	Findings int     `json:"findings"`
	P0Count  int     `json:"p0Count"`
}

type ProjectOption struct {
	Project  string `json:"project"`
	CWD      string `json:"cwd"`
	Sessions int    `json:"sessions"`
}

type HotspotFile struct {
	ResourceKey        string `json:"resourceKey"`
	ResolvedPath       string `json:"resolvedPath,omitempty"`
	LatestEventID      string `json:"latestEventId,omitempty"`
	Path               string `json:"path"`
	Project            string `json:"project"`
	SessionsTouched    int    `json:"sessionsTouched"`
	TotalWrites        int    `json:"totalWrites"`
	TotalReads         int    `json:"totalReads"`
	TotalDeletes       int    `json:"totalDeletes"`
	AssociatedFailures int    `json:"associatedFailures"`
	Sensitive          bool   `json:"sensitive"`
	OutsideWorkspace   bool   `json:"outsideWorkspace"`
	LatestSessionPath  string `json:"latestSessionPath"`
	LatestLine         uint64 `json:"latestLine"`
}

type AuditFindingRow struct {
	SessionPath string   `json:"sessionPath"`
	SessionID   string   `json:"sessionId"`
	Project     string   `json:"project"`
	Objective   string   `json:"objective,omitempty"`
	UpdatedAt   string   `json:"updatedAt"`
	RuleID      string   `json:"ruleId"`
	Severity    string   `json:"severity"`
	Title       string   `json:"title"`
	Message     string   `json:"message"`
	ActionCmd   string   `json:"actionCmd,omitempty"`
	EvidenceIDs []string `json:"evidenceIds,omitempty"`
	FirstLine   uint64   `json:"firstLine,omitempty"`
	Count       int      `json:"count"`
}

type AnalyticsDashboard struct {
	ReadySessions         int               `json:"readySessions"`
	PartialSessions       int               `json:"partialSessions"`
	FailedSessions        int               `json:"failedSessions"`
	ProjectFilter         string            `json:"projectFilter"`
	DaysFilter            int               `json:"daysFilter"`
	Projects              []ProjectOption   `json:"projects"`
	TotalSessions         int               `json:"totalSessions"`
	MutatingSessions      int               `json:"mutatingSessions"`
	VerifiedSessions      int               `json:"verifiedSessions"`
	VerificationRate      float64           `json:"verificationRate"` // 0..1 among mutating sessions
	TotalInputTokens      int64             `json:"totalInputTokens"`
	TotalCachedTokens     int64             `json:"totalCachedTokens"`
	TotalOutputTokens     int64             `json:"totalOutputTokens"`
	CacheHitRatio         float64           `json:"cacheHitRatio"`
	EstimatedCostUSD      float64           `json:"estimatedCostUsd"`
	CacheSavedUSD         float64           `json:"cacheSavedUsd"`
	P0Sessions            int               `json:"p0Sessions"`
	P1Sessions            int               `json:"p1Sessions"`
	UnresolvedFailures    int               `json:"unresolvedFailures"`
	VerifiedSessionPath   string            `json:"verifiedSessionPath,omitempty"`
	UnresolvedSessionPath string            `json:"unresolvedSessionPath,omitempty"`
	Daily                 []DailyBucket     `json:"daily"`
	Hotspots              []HotspotFile     `json:"hotspots"`
	Findings              []AuditFindingRow `json:"findings"`
}

// AbbreviateHome rewrites a leading home directory as "~".
func AbbreviateHome(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" || home == "/" {
		return path
	}
	if path == home {
		return "~"
	}
	if strings.HasPrefix(path, home+string(os.PathSeparator)) {
		return "~" + path[len(home):]
	}
	return path
}

// filter builds the shared WHERE clause over the sessions table aliased as s.
func filter(project string, days int) (string, []any) {
	var clauses []string
	var args []any
	if project != "" {
		clauses = append(clauses, `(s.project = ? OR s.cwd = ?)`)
		args = append(args, project, project)
	}
	if days > 0 {
		clauses = append(clauses, `s.mtime_ns >= ?`)
		args = append(args, time.Now().AddDate(0, 0, -days).UnixNano())
	}
	if len(clauses) == 0 {
		return "1=1", nil
	}
	return strings.Join(clauses, " AND "), args
}

func analyticsCacheKey(project string, days int) string {
	// The rolling window moves continuously; a one-minute bucket is enough.
	// Index writes clear the map, so a new session shows up on the next read.
	return project + "\x00" + strconv.Itoa(days) + "\x00" + strconv.FormatInt(time.Now().Truncate(time.Minute).Unix(), 10)
}

// Callers may adapt paths for display or redact reports. Keep those writes
// isolated from the cached warehouse data and from other readers.
func cloneAnalytics(d AnalyticsDashboard) AnalyticsDashboard {
	d.Projects = slices.Clone(d.Projects)
	d.Daily = slices.Clone(d.Daily)
	d.Hotspots = slices.Clone(d.Hotspots)
	d.Findings = slices.Clone(d.Findings)
	for i := range d.Findings {
		d.Findings[i].EvidenceIDs = slices.Clone(d.Findings[i].EvidenceIDs)
	}
	return d
}

// QueryAnalytics aggregates the warehouse across sessions. The project list
// always covers every indexed session so the dropdown stays populated while a
// filter is active. Days is a rolling window ending now (0 = all time).
// Repeated reads reuse the last aggregate until the index changes.
func (s *Store) QueryAnalytics(project string, days int) (AnalyticsDashboard, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := analyticsCacheKey(project, days)
	if s.analyticsCache != nil {
		if dash, ok := s.analyticsCache[key]; ok {
			return cloneAnalytics(dash), nil
		}
	}
	dash, err := s.queryAnalyticsLocked(project, days)
	if err != nil {
		return dash, err
	}
	if s.analyticsCache == nil {
		s.analyticsCache = map[string]AnalyticsDashboard{}
	}
	if len(s.analyticsCache) >= 32 {
		clear(s.analyticsCache)
	}
	s.analyticsCache[key] = dash
	return cloneAnalytics(dash), nil
}

func (s *Store) queryAnalyticsLocked(project string, days int) (AnalyticsDashboard, error) {
	ctx := context.Background()
	d := AnalyticsDashboard{
		ProjectFilter: project, DaysFilter: days,
		Projects: []ProjectOption{}, Daily: []DailyBucket{}, Hotspots: []HotspotFile{}, Findings: []AuditFindingRow{},
	}

	prows, err := s.db.QueryContext(ctx, `SELECT project, cwd, COUNT(*) FROM sessions
		GROUP BY project, cwd ORDER BY COUNT(*) DESC, project, cwd`)
	if err != nil {
		return d, err
	}
	for prows.Next() {
		var p ProjectOption
		if err := prows.Scan(&p.Project, &p.CWD, &p.Sessions); err != nil {
			prows.Close()
			return d, err
		}
		d.Projects = append(d.Projects, p)
	}
	prows.Close()
	if err := prows.Err(); err != nil {
		return d, err
	}

	where, args := filter(project, days)
	err = s.db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(s.index_status = 'partial'), 0), COALESCE(SUM(s.index_status = 'failed'), 0)
 FROM sessions s WHERE `+where, args...).Scan(&d.TotalSessions, &d.PartialSessions, &d.FailedSessions)
	if err != nil {
		return d, err
	}
	// Partial parses still carry observed findings; failed reads carry no evidence.
	where += ` AND s.index_status != 'failed'`
	err = s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(s.index_status = 'ready'), 0),
			COALESCE(SUM(s.files_modified > 0 AND s.index_status = 'ready'), 0),
			COALESCE(SUM(s.index_status = 'ready' AND s.files_modified > 0 AND s.verify_passed > 0 AND s.mutated_after_verify = 0 AND s.unresolved_failures = 0), 0),
			COALESCE(SUM(s.input_tokens), 0), COALESCE(SUM(s.cached_tokens), 0), COALESCE(SUM(s.output_tokens), 0),
			COALESCE(SUM(s.estimated_cost_usd), 0), COALESCE(SUM(s.cache_saved_usd), 0),
			COALESCE(SUM(s.risk_level = 'p0'), 0), COALESCE(SUM(s.risk_level = 'p1'), 0),
			COALESCE(SUM(s.unresolved_failures), 0)
		FROM sessions s WHERE `+where, args...).Scan(
		&d.ReadySessions, &d.MutatingSessions, &d.VerifiedSessions,
		&d.TotalInputTokens, &d.TotalCachedTokens, &d.TotalOutputTokens,
		&d.EstimatedCostUSD, &d.CacheSavedUSD, &d.P0Sessions, &d.P1Sessions, &d.UnresolvedFailures)
	if err != nil {
		return d, err
	}
	switch {
	case d.MutatingSessions > 0:
		d.VerificationRate = float64(d.VerifiedSessions) / float64(d.MutatingSessions)
	case d.ReadySessions > 0:
		d.VerificationRate = 1.0
	}
	if d.TotalInputTokens > 0 {
		d.CacheHitRatio = min(1, float64(d.TotalCachedTokens)/float64(d.TotalInputTokens))
	}

	if d.Daily, err = s.queryDaily(where, args, days); err != nil {
		return d, err
	}
	if d.Hotspots, err = s.queryHotspots(where, args); err != nil {
		return d, err
	}
	if d.Findings, err = s.queryFindings(where, args); err != nil {
		return d, err
	}
	if d.VerifiedSessionPath, err = s.oneSessionPath(where, `s.index_status = 'ready' AND s.files_modified > 0 AND s.verify_passed > 0 AND s.mutated_after_verify = 0 AND s.unresolved_failures = 0`, args); err != nil {
		return d, err
	}
	if d.UnresolvedSessionPath, err = s.oneSessionPath(where, `s.unresolved_failures > 0`, args); err != nil {
		return d, err
	}
	return d, nil
}

func (s *Store) oneSessionPath(where, extra string, args []any) (string, error) {
	var path string
	err := s.db.QueryRow(`SELECT s.path FROM sessions s WHERE `+where+` AND `+extra+` ORDER BY s.mtime_ns DESC LIMIT 1`, args...).Scan(&path)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return path, err
}

func (s *Store) queryDaily(where string, args []any, days int) ([]DailyBucket, error) {
	rows, err := s.db.Query(`SELECT s.mtime_ns, s.estimated_cost_usd, s.finding_count, s.p0_count
		FROM sessions s WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	buckets := map[string]*DailyBucket{}
	for rows.Next() {
		var ns int64
		var cost float64
		var findings, p0 int
		if err := rows.Scan(&ns, &cost, &findings, &p0); err != nil {
			return nil, err
		}
		date := time.Unix(0, ns).Format("2006-01-02")
		b := buckets[date]
		if b == nil {
			b = &DailyBucket{Date: date}
			buckets[date] = b
		}
		b.Sessions++
		b.CostUSD += cost
		b.Findings += findings
		b.P0Count += p0
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if days > 0 {
		// Fill every calendar day from the window start through today.
		now := time.Now()
		day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, -days)
		end := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		for ; !day.After(end); day = day.AddDate(0, 0, 1) {
			date := day.Format("2006-01-02")
			if buckets[date] == nil {
				buckets[date] = &DailyBucket{Date: date}
			}
		}
	}
	out := make([]DailyBucket, 0, len(buckets))
	for _, b := range buckets {
		out = append(out, *b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out, nil
}

func (s *Store) queryHotspots(where string, args []any) ([]HotspotFile, error) {
	// The bare columns (project, session path, line) come from the row holding
	// MAX(mtime_ns), i.e. the most recent session touching the file.
	rows, err := s.db.Query(`SELECT ft.resource_key, COUNT(DISTINCT ft.session_path),
			SUM(ft.writes), SUM(ft.reads), SUM(ft.deletes), SUM(ft.associated_failures),
			MAX(ft.sensitive), MAX(ft.is_outside_cwd)
		FROM sessions s
		JOIN file_touches ft ON ft.session_path = s.path
		WHERE `+where+`
		GROUP BY ft.resource_key
		ORDER BY (SUM(ft.writes) + SUM(ft.deletes)) DESC, SUM(ft.associated_failures) DESC,
			COUNT(DISTINCT ft.session_path) DESC, SUM(ft.reads) DESC, ft.resource_key
		LIMIT ?`, append(append([]any{}, args...), maxHotspots)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HotspotFile{}
	for rows.Next() {
		var h HotspotFile
		var sensitive, outside int
		if err := rows.Scan(&h.ResourceKey, &h.SessionsTouched, &h.TotalWrites, &h.TotalReads, &h.TotalDeletes,
			&h.AssociatedFailures, &sensitive, &outside); err != nil {
			return nil, err
		}
		h.Sensitive, h.OutsideWorkspace = sensitive != 0, outside != 0
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		err := s.db.QueryRow(`SELECT s.project, s.path, ft.last_line, ft.file_path, ft.resolved_path, ft.last_event_id
			FROM sessions s JOIN file_touches ft ON ft.session_path = s.path
			WHERE `+where+` AND ft.resource_key = ?
			ORDER BY s.mtime_ns DESC, s.path LIMIT 1`, append(append([]any{}, args...), out[i].ResourceKey)...).Scan(
			&out[i].Project, &out[i].LatestSessionPath, &out[i].LatestLine, &out[i].Path, &out[i].ResolvedPath, &out[i].LatestEventID)
		if err != nil && err != sql.ErrNoRows {
			return nil, err
		}
	}
	return out, nil
}

func (s *Store) queryFindings(where string, args []any) ([]AuditFindingRow, error) {
	rows, err := s.db.Query(`SELECT f.session_path, s.id, s.project, s.objective, s.mtime_ns, f.rule_id, f.severity,
			f.title, f.message, f.action_cmd, f.evidence_json, f.line, f.count
		FROM sessions s
		JOIN rule_findings f ON f.session_path = s.path
		WHERE `+where+`
		ORDER BY f.severity_rank, s.mtime_ns DESC, f.session_path, f.rule_id
		LIMIT ?`, append(args, maxFindings)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditFindingRow{}
	for rows.Next() {
		var f AuditFindingRow
		var ns int64
		var evidence string
		if err := rows.Scan(&f.SessionPath, &f.SessionID, &f.Project, &f.Objective, &ns, &f.RuleID, &f.Severity,
			&f.Title, &f.Message, &f.ActionCmd, &evidence, &f.FirstLine, &f.Count); err != nil {
			return nil, err
		}
		if ns != 0 {
			f.UpdatedAt = time.Unix(0, ns).Format(time.RFC3339)
		}
		_ = json.Unmarshal([]byte(evidence), &f.EvidenceIDs)
		out = append(out, f)
	}
	return out, rows.Err()
}
