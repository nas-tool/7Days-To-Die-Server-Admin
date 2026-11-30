package store

import (
	"context"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
)

type Session struct {
	ID         string
	UserID     string
	TokenHash  string
	IP         string
	UserAgent  string
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
	RevokedAt  *time.Time
}

func (s Session) Active(now time.Time) bool {
	return s.RevokedAt == nil && s.ExpiresAt.After(now)
}

func (db *DB) CreateSession(ctx context.Context, session Session) error {
	_, err := db.sql.ExecContext(ctx, `INSERT INTO sessions
		(id, user_id, token_hash, ip, user_agent, created_at, last_seen_at, expires_at, revoked_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, NULL)`,
		session.ID, session.UserID, session.TokenHash, session.IP, session.UserAgent,
		session.CreatedAt.Unix(), session.LastSeenAt.Unix(), session.ExpiresAt.Unix())
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "创建会话失败", err)
	}
	return nil
}

func (db *DB) SessionByTokenHash(ctx context.Context, tokenHash string) (Session, error) {
	row := db.sql.QueryRowContext(ctx, `SELECT id, user_id, token_hash, ip, user_agent,
		created_at, last_seen_at, expires_at, revoked_at FROM sessions WHERE token_hash = ?`, tokenHash)
	var (
		session   Session
		createdAt int64
		lastSeen  int64
		expiresAt int64
		revokedAt *int64
	)
	err := row.Scan(&session.ID, &session.UserID, &session.TokenHash, &session.IP, &session.UserAgent,
		&createdAt, &lastSeen, &expiresAt, &revokedAt)
	if err != nil {
		if isNoRows(err) {
			return Session{}, apperr.New(apperr.CodeUnauthenticated, "会话不存在")
		}
		return Session{}, apperr.Wrap(apperr.CodeInternal, "读取会话失败", err)
	}
	session.CreatedAt = time.Unix(createdAt, 0)
	session.LastSeenAt = time.Unix(lastSeen, 0)
	session.ExpiresAt = time.Unix(expiresAt, 0)
	if revokedAt != nil {
		converted := time.Unix(*revokedAt, 0)
		session.RevokedAt = &converted
	}
	return session, nil
}

func (db *DB) TouchSession(ctx context.Context, id string, at time.Time) error {
	_, err := db.sql.ExecContext(ctx, `UPDATE sessions SET last_seen_at = ? WHERE id = ?`, at.Unix(), id)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "更新会话失败", err)
	}
	return nil
}

func (db *DB) RevokeSession(ctx context.Context, id string, at time.Time) error {
	_, err := db.sql.ExecContext(ctx, `UPDATE sessions SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`, at.Unix(), id)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "注销会话失败", err)
	}
	return nil
}

func (db *DB) RevokeUserSessions(ctx context.Context, userID, exceptSessionID string, at time.Time) error {
	_, err := db.sql.ExecContext(ctx, `UPDATE sessions SET revoked_at = ?
		WHERE user_id = ? AND revoked_at IS NULL AND id <> ?`, at.Unix(), userID, exceptSessionID)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "注销会话失败", err)
	}
	return nil
}

func (db *DB) DeleteExpiredSessions(ctx context.Context, before time.Time) (int64, error) {
	result, err := db.sql.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at < ?`, before.Unix())
	if err != nil {
		return 0, apperr.Wrap(apperr.CodeInternal, "清理过期会话失败", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, apperr.Wrap(apperr.CodeInternal, "读取清理结果失败", err)
	}
	return affected, nil
}
