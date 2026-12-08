package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"time"

	"github.com/amlun/agentlens/internal/model"
	"github.com/amlun/agentlens/internal/session"
)

// IndexProgress writes only source metadata and coverage after the caller has
// proven its semantic analysis unchanged. A concurrent full write, rule change
// or parser upgrade invalidates the base and forces the ordinary full path.
func (s *Store) IndexProgress(sess model.Session, sum, base session.Summary, fp string) (bool, error) {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	row, ok, err := sessionVersion(tx, sum.Path)
	if err != nil {
		return false, err
	}
	if !ok || base.Path != sum.Path || row.size != base.Size || row.mtimeNS != mtimeNS(base.UpdatedAt) || row.fingerprint != fp || row.processingFingerprint != processingFingerprint(fp) || row.status != SessionIndexStatus(sess) || row.status == IndexFailed {
		return false, nil
	}
	if sum.Size < base.Size {
		return false, nil
	}
	var data string
	if err := tx.QueryRow(`SELECT facts_json FROM session_facts WHERE session_path=?`, sum.Path).Scan(&data); err != nil {
		if err == sql.ErrNoRows {
			return false, nil
		}
		return false, err
	}
	var facts SessionFacts
	if err := json.Unmarshal([]byte(data), &facts); err != nil {
		return false, nil
	}
	if sess.Position == nil || facts.ParsedOffset > sess.Position.Offset || facts.EventCount != len(sess.Events) || facts.TurnCount != len(sess.Turns) || facts.Unknown != sess.Coverage.Unknown || !slices.Equal(facts.UnknownTypes, sess.Coverage.UnknownTypes) || facts.CacheWriteTokens != sess.Usage.CacheWrite || facts.ReasoningTokens != sess.Usage.Reasoning || facts.UsageBasis != sess.Usage.Basis {
		return false, nil
	}
	facts.SourceSize = sum.Size
	facts.SourceMtimeNS = mtimeNS(sum.UpdatedAt)
	if sess.Position != nil {
		facts.ParsedOffset = sess.Position.Offset
		facts.ParsedLine = sess.Position.Line
	}
	facts.Records = sess.Coverage.Records
	facts.Ignored = sess.Coverage.Ignored
	updated, err := json.Marshal(facts)
	if err != nil {
		return false, err
	}
	if _, err = tx.Exec(`UPDATE sessions SET file_size=?,mtime_ns=?,indexed_at=?,revision=revision+1 WHERE path=?`, sum.Size, mtimeNS(sum.UpdatedAt), time.Now().UTC().Format(time.RFC3339Nano), sum.Path); err != nil {
		return false, err
	}
	if _, err = tx.Exec(`UPDATE session_facts SET facts_json=? WHERE session_path=?`, string(updated), sum.Path); err != nil {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	s.invalidateAnalyticsCacheLocked()
	return true, nil
}
