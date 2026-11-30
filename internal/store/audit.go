package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
)

type AuditEntry struct {
	ID         string
	TS         time.Time
	ActorID    string
	ActorName  string
	Action     string
	TargetType string
	TargetID   string
	Detail     string
	IP         string
	UserAgent  string
	Result     string
	RequestID  string
	PrevHash   string
	Hash       string
}

func (db *DB) AppendAudit(ctx context.Context, entry AuditEntry) (AuditEntry, error) {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return AuditEntry{}, apperr.Wrap(apperr.CodeInternal, "开启审计事务失败", err)
	}
	rollback := func(cause error) (AuditEntry, error) {
		_ = tx.Rollback()
		return AuditEntry{}, cause
	}
	var prevHash string
	err = tx.QueryRowContext(ctx, `SELECT hash FROM audit_logs ORDER BY ts DESC, rowid DESC LIMIT 1`).Scan(&prevHash)
	if err != nil && !isNoRows(err) {
		return rollback(apperr.Wrap(apperr.CodeInternal, "读取审计链尾失败", err))
	}
	if entry.ID == "" {
		entry.ID = NewID()
	}
	if entry.TS.IsZero() {
		entry.TS = time.Now()
	}
	if entry.Detail == "" {
		entry.Detail = "{}"
	}
	entry.PrevHash = prevHash
	entry.Hash = auditDigest(entry)
	_, err = tx.ExecContext(ctx, `INSERT INTO audit_logs
		(id, ts, actor_id, actor_name, action, target_type, target_id, detail, ip, user_agent, result, request_id, prev_hash, hash)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		entry.ID, entry.TS.Unix(), entry.ActorID, entry.ActorName, entry.Action, entry.TargetType, entry.TargetID,
		entry.Detail, entry.IP, entry.UserAgent, entry.Result, entry.RequestID, entry.PrevHash, entry.Hash)
	if err != nil {
		return rollback(apperr.Wrap(apperr.CodeInternal, "写入审计日志失败", err))
	}
	if err := tx.Commit(); err != nil {
		return AuditEntry{}, apperr.Wrap(apperr.CodeInternal, "提交审计事务失败", err)
	}
	return entry, nil
}

func (db *DB) ListAudit(ctx context.Context, limit int) ([]AuditEntry, error) {
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	rows, err := db.sql.QueryContext(ctx, `SELECT id, ts, actor_id, actor_name, action, target_type, target_id,
		detail, ip, user_agent, result, request_id, prev_hash, hash FROM audit_logs ORDER BY ts DESC, rowid DESC LIMIT ?`, limit)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "查询审计日志失败", err)
	}
	defer func() {
		_ = rows.Close()
	}()
	entries := make([]AuditEntry, 0, limit)
	for rows.Next() {
		var (
			entry AuditEntry
			ts    int64
		)
		if err := rows.Scan(&entry.ID, &ts, &entry.ActorID, &entry.ActorName, &entry.Action, &entry.TargetType,
			&entry.TargetID, &entry.Detail, &entry.IP, &entry.UserAgent, &entry.Result, &entry.RequestID,
			&entry.PrevHash, &entry.Hash); err != nil {
			return nil, apperr.Wrap(apperr.CodeInternal, "读取审计日志失败", err)
		}
		entry.TS = time.Unix(ts, 0)
		entries = append(entries, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "遍历审计日志失败", err)
	}
	return entries, nil
}

type AuditFilter struct {
	From   *time.Time
	To     *time.Time
	Actor  string
	Action string
	Result string
	Limit  int
}

func (db *DB) ListAuditFiltered(ctx context.Context, filter AuditFilter) ([]AuditEntry, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 1000 {
		limit = 50
	}
	query := `SELECT id, ts, actor_id, actor_name, action, target_type, target_id, detail, ip, user_agent,
		result, request_id, prev_hash, hash FROM audit_logs WHERE 1 = 1`
	args := make([]any, 0, 6)
	if filter.From != nil {
		query += ` AND ts >= ?`
		args = append(args, filter.From.Unix())
	}
	if filter.To != nil {
		query += ` AND ts <= ?`
		args = append(args, filter.To.Unix())
	}
	if filter.Actor != "" {
		query += ` AND (actor_name LIKE ? OR actor_id = ?)`
		args = append(args, "%"+filter.Actor+"%", filter.Actor)
	}
	if filter.Action != "" {
		query += ` AND action = ?`
		args = append(args, filter.Action)
	}
	if filter.Result != "" {
		query += ` AND result = ?`
		args = append(args, filter.Result)
	}
	query += ` ORDER BY ts DESC, rowid DESC LIMIT ?`
	args = append(args, limit)
	rows, err := db.sql.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "查询审计日志失败", err)
	}
	defer func() {
		_ = rows.Close()
	}()
	entries := make([]AuditEntry, 0, limit)
	for rows.Next() {
		var (
			entry AuditEntry
			ts    int64
		)
		if err := rows.Scan(&entry.ID, &ts, &entry.ActorID, &entry.ActorName, &entry.Action, &entry.TargetType,
			&entry.TargetID, &entry.Detail, &entry.IP, &entry.UserAgent, &entry.Result, &entry.RequestID,
			&entry.PrevHash, &entry.Hash); err != nil {
			return nil, apperr.Wrap(apperr.CodeInternal, "读取审计日志失败", err)
		}
		entry.TS = time.Unix(ts, 0)
		entries = append(entries, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "遍历审计日志失败", err)
	}
	return entries, nil
}

func auditDigest(entry AuditEntry) string {
	digest := sha256.New()
	fmt.Fprintf(digest, "%s|%s|%d|%s|%s|%s|%s|%s",
		entry.PrevHash, entry.ID, entry.TS.Unix(), entry.ActorID, entry.Action, entry.TargetID, entry.Detail, entry.Result)
	return hex.EncodeToString(digest.Sum(nil))
}
