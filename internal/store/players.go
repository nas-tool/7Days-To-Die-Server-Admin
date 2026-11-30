package store

import (
	"context"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
)

type Player struct {
	SteamID          string
	Name             string
	FirstSeenAt      time.Time
	LastSeenAt       time.Time
	TotalPlaySeconds int64
	IsAdmin          bool
	IsWhitelisted    bool
	Note             string
	Tags             string
}

type Ban struct {
	ID         string
	SteamID    string
	PlayerName string
	Reason     string
	BannedBy   string
	BannedAt   time.Time
	ExpiresAt  *time.Time
	LiftedAt   *time.Time
	LiftedBy   string
	Source     string
}

func (db *DB) TouchPlayer(ctx context.Context, steamID, name string, at time.Time) error {
	_, err := db.sql.ExecContext(ctx, `INSERT INTO players (steam_id, name, first_seen_at, last_seen_at, total_play_seconds)
		VALUES (?, ?, ?, ?, 0)
		ON CONFLICT(steam_id) DO UPDATE SET
			name = CASE WHEN excluded.name <> '' THEN excluded.name ELSE players.name END,
			last_seen_at = excluded.last_seen_at`,
		steamID, name, at.Unix(), at.Unix())
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "更新玩家记录失败", err)
	}
	return nil
}

func (db *DB) ListPlayers(ctx context.Context, limit int) ([]Player, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := db.sql.QueryContext(ctx, `SELECT steam_id, name, first_seen_at, last_seen_at, total_play_seconds,
		is_admin, is_whitelisted, note, tags FROM players ORDER BY last_seen_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "查询玩家失败", err)
	}
	defer func() {
		_ = rows.Close()
	}()
	result := make([]Player, 0, limit)
	for rows.Next() {
		player, err := scanPlayer(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, player)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "遍历玩家失败", err)
	}
	return result, nil
}

func (db *DB) PlayerBySteamID(ctx context.Context, steamID string) (Player, error) {
	row := db.sql.QueryRowContext(ctx, `SELECT steam_id, name, first_seen_at, last_seen_at, total_play_seconds,
		is_admin, is_whitelisted, note, tags FROM players WHERE steam_id = ?`, steamID)
	return scanPlayer(row)
}

func (db *DB) SetPlayerFlags(ctx context.Context, steamID string, isAdmin, isWhitelisted *bool) error {
	if isAdmin != nil {
		if _, err := db.sql.ExecContext(ctx, `UPDATE players SET is_admin = ? WHERE steam_id = ?`, boolToInt(*isAdmin), steamID); err != nil {
			return apperr.Wrap(apperr.CodeInternal, "更新管理员标记失败", err)
		}
	}
	if isWhitelisted != nil {
		if _, err := db.sql.ExecContext(ctx, `UPDATE players SET is_whitelisted = ? WHERE steam_id = ?`, boolToInt(*isWhitelisted), steamID); err != nil {
			return apperr.Wrap(apperr.CodeInternal, "更新白名单标记失败", err)
		}
	}
	return nil
}

func (db *DB) OpenPlayerSession(ctx context.Context, steamID, name string, at time.Time) error {
	if _, err := db.sql.ExecContext(ctx, `UPDATE player_sessions SET left_at = ?,
		duration_seconds = ? WHERE steam_id = ? AND left_at IS NULL`, at.Unix(), at.Unix(), steamID); err != nil {
		return apperr.Wrap(apperr.CodeInternal, "结算旧会话失败", err)
	}
	_, err := db.sql.ExecContext(ctx, `INSERT INTO player_sessions (id, steam_id, name, joined_at, left_at, duration_seconds)
		VALUES (?, ?, ?, ?, NULL, 0)`, NewID(), steamID, name, at.Unix())
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "创建在线会话失败", err)
	}
	return nil
}

func (db *DB) ClosePlayerSession(ctx context.Context, steamID string, at time.Time) error {
	if _, err := db.sql.ExecContext(ctx, `UPDATE player_sessions SET left_at = ?,
		duration_seconds = ? - joined_at WHERE steam_id = ? AND left_at IS NULL`,
		at.Unix(), at.Unix(), steamID); err != nil {
		return apperr.Wrap(apperr.CodeInternal, "结算会话失败", err)
	}
	if _, err := db.sql.ExecContext(ctx, `UPDATE players SET total_play_seconds = (
		SELECT COALESCE(SUM(duration_seconds), 0) FROM player_sessions WHERE steam_id = ?
	) WHERE steam_id = ?`, steamID, steamID); err != nil {
		return apperr.Wrap(apperr.CodeInternal, "累计游戏时长失败", err)
	}
	return nil
}

// CloseAllOpenSessions 结算所有未关闭的会话，用于服务端异常退出后的对账。
func (db *DB) CloseAllOpenSessions(ctx context.Context, at time.Time) (int, error) {
	result, err := db.sql.ExecContext(ctx, `UPDATE player_sessions SET left_at = ?,
		duration_seconds = ? - joined_at WHERE left_at IS NULL`, at.Unix(), at.Unix())
	if err != nil {
		return 0, apperr.Wrap(apperr.CodeInternal, "结算所有会话失败", err)
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		return 0, nil
	}
	if _, err := db.sql.ExecContext(ctx, `UPDATE players SET total_play_seconds = (
		SELECT COALESCE(SUM(duration_seconds), 0) FROM player_sessions WHERE steam_id = players.steam_id
	)`); err != nil {
		return int(affected), apperr.Wrap(apperr.CodeInternal, "重算累计游戏时长失败", err)
	}
	return int(affected), nil
}

func (db *DB) OnlinePlayerIDs(ctx context.Context) ([]string, error) {
	rows, err := db.sql.QueryContext(ctx, `SELECT steam_id FROM player_sessions WHERE left_at IS NULL`)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "查询在线会话失败", err)
	}
	defer func() {
		_ = rows.Close()
	}()
	result := make([]string, 0)
	for rows.Next() {
		var steamID string
		if err := rows.Scan(&steamID); err != nil {
			return nil, apperr.Wrap(apperr.CodeInternal, "读取在线会话失败", err)
		}
		result = append(result, steamID)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "遍历在线会话失败", err)
	}
	return result, nil
}

type PlayerSession struct {
	ID              string
	SteamID         string
	Name            string
	JoinedAt        time.Time
	LeftAt          *time.Time
	DurationSeconds int64
}

func (db *DB) ListPlayerSessions(ctx context.Context, steamID string, limit int) ([]PlayerSession, error) {
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	rows, err := db.sql.QueryContext(ctx, `SELECT id, steam_id, name, joined_at, left_at, duration_seconds
		FROM player_sessions WHERE steam_id = ? ORDER BY joined_at DESC LIMIT ?`, steamID, limit)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "查询玩家会话失败", err)
	}
	defer func() {
		_ = rows.Close()
	}()
	result := make([]PlayerSession, 0, limit)
	for rows.Next() {
		var (
			item     PlayerSession
			joinedAt int64
			leftAt   *int64
		)
		if err := rows.Scan(&item.ID, &item.SteamID, &item.Name, &joinedAt, &leftAt, &item.DurationSeconds); err != nil {
			return nil, apperr.Wrap(apperr.CodeInternal, "读取玩家会话失败", err)
		}
		item.JoinedAt = time.Unix(joinedAt, 0)
		if leftAt != nil {
			value := time.Unix(*leftAt, 0)
			item.LeftAt = &value
		}
		result = append(result, item)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "遍历玩家会话失败", err)
	}
	return result, nil
}

type OnlineSession struct {
	SteamID  string
	Name     string
	JoinedAt time.Time
}

func (db *DB) ListOnlineSessions(ctx context.Context) ([]OnlineSession, error) {
	rows, err := db.sql.QueryContext(ctx, `SELECT steam_id, name, joined_at FROM player_sessions WHERE left_at IS NULL`)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "查询在线会话失败", err)
	}
	defer func() {
		_ = rows.Close()
	}()
	result := make([]OnlineSession, 0)
	for rows.Next() {
		var (
			item     OnlineSession
			joinedAt int64
		)
		if err := rows.Scan(&item.SteamID, &item.Name, &joinedAt); err != nil {
			return nil, apperr.Wrap(apperr.CodeInternal, "读取在线会话失败", err)
		}
		item.JoinedAt = time.Unix(joinedAt, 0)
		result = append(result, item)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "遍历在线会话失败", err)
	}
	return result, nil
}

func (db *DB) InsertBan(ctx context.Context, ban Ban) error {
	_, err := db.sql.ExecContext(ctx, `INSERT INTO bans (id, steam_id, player_name, reason, banned_by, banned_at, expires_at, lifted_at, lifted_by, source)
		VALUES (?, ?, ?, ?, ?, ?, ?, NULL, '', ?)`,
		ban.ID, ban.SteamID, ban.PlayerName, ban.Reason, ban.BannedBy, ban.BannedAt.Unix(), unixOrNil(ban.ExpiresAt), ban.Source)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "写入封禁记录失败", err)
	}
	return nil
}

func (db *DB) LiftBan(ctx context.Context, steamID, operator string, at time.Time) error {
	_, err := db.sql.ExecContext(ctx, `UPDATE bans SET lifted_at = ?, lifted_by = ? WHERE steam_id = ? AND lifted_at IS NULL`,
		at.Unix(), operator, steamID)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "解除封禁失败", err)
	}
	return nil
}

func (db *DB) ListBans(ctx context.Context, activeOnly bool, limit int) ([]Ban, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	query := `SELECT id, steam_id, player_name, reason, banned_by, banned_at, expires_at, lifted_at, lifted_by, source FROM bans`
	if activeOnly {
		query += ` WHERE lifted_at IS NULL`
	}
	query += ` ORDER BY banned_at DESC LIMIT ?`
	rows, err := db.sql.QueryContext(ctx, query, limit)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "查询封禁记录失败", err)
	}
	defer func() {
		_ = rows.Close()
	}()
	result := make([]Ban, 0, limit)
	for rows.Next() {
		ban, err := scanBan(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, ban)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "遍历封禁记录失败", err)
	}
	return result, nil
}

func scanPlayer(row rowScanner) (Player, error) {
	var (
		player      Player
		firstSeen   int64
		lastSeen    int64
		isAdmin     int
		isWhitelist int
	)
	err := row.Scan(&player.SteamID, &player.Name, &firstSeen, &lastSeen, &player.TotalPlaySeconds,
		&isAdmin, &isWhitelist, &player.Note, &player.Tags)
	if err != nil {
		if isNoRows(err) {
			return Player{}, apperr.New(apperr.CodeNotFound, "玩家不存在")
		}
		return Player{}, apperr.Wrap(apperr.CodeInternal, "读取玩家失败", err)
	}
	player.FirstSeenAt = time.Unix(firstSeen, 0)
	player.LastSeenAt = time.Unix(lastSeen, 0)
	player.IsAdmin = isAdmin != 0
	player.IsWhitelisted = isWhitelist != 0
	return player, nil
}

func scanBan(row rowScanner) (Ban, error) {
	var (
		ban       Ban
		bannedAt  int64
		expiresAt *int64
		liftedAt  *int64
	)
	err := row.Scan(&ban.ID, &ban.SteamID, &ban.PlayerName, &ban.Reason, &ban.BannedBy, &bannedAt,
		&expiresAt, &liftedAt, &ban.LiftedBy, &ban.Source)
	if err != nil {
		if isNoRows(err) {
			return Ban{}, apperr.New(apperr.CodeNotFound, "封禁记录不存在")
		}
		return Ban{}, apperr.Wrap(apperr.CodeInternal, "读取封禁记录失败", err)
	}
	ban.BannedAt = time.Unix(bannedAt, 0)
	if expiresAt != nil {
		value := time.Unix(*expiresAt, 0)
		ban.ExpiresAt = &value
	}
	if liftedAt != nil {
		value := time.Unix(*liftedAt, 0)
		ban.LiftedAt = &value
	}
	return ban, nil
}

// UpdatePlayerTags 覆盖保存玩家标签，多个标签用逗号分隔。
func (db *DB) UpdatePlayerTags(ctx context.Context, steamID, tags string) error {
	result, err := db.sql.ExecContext(ctx, `UPDATE players SET tags = ? WHERE steam_id = ?`, tags, steamID)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "更新玩家标签失败", err)
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return apperr.New(apperr.CodeNotFound, "玩家不存在")
	}
	return nil
}

// PlayerBans 返回玩家的全部封禁记录。
func (db *DB) PlayerBans(ctx context.Context, steamID string) ([]Ban, error) {
	rows, err := db.sql.QueryContext(ctx, `SELECT id, steam_id, player_name, reason, banned_by, banned_at,
		expires_at, lifted_at, lifted_by, source FROM bans WHERE steam_id = ? ORDER BY banned_at DESC`, steamID)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "查询玩家封禁失败", err)
	}
	defer func() {
		_ = rows.Close()
	}()
	result := make([]Ban, 0, 4)
	for rows.Next() {
		var (
			item      Ban
			bannedAt  int64
			expiresAt *int64
			liftedAt  *int64
		)
		if err := rows.Scan(&item.ID, &item.SteamID, &item.PlayerName, &item.Reason, &item.BannedBy,
			&bannedAt, &expiresAt, &liftedAt, &item.LiftedBy, &item.Source); err != nil {
			return nil, apperr.Wrap(apperr.CodeInternal, "读取玩家封禁失败", err)
		}
		item.BannedAt = time.Unix(bannedAt, 0)
		if expiresAt != nil {
			converted := time.Unix(*expiresAt, 0)
			item.ExpiresAt = &converted
		}
		if liftedAt != nil {
			converted := time.Unix(*liftedAt, 0)
			item.LiftedAt = &converted
		}
		result = append(result, item)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "遍历玩家封禁失败", err)
	}
	return result, nil
}

// AuditByTarget 返回某个目标对象上的审计记录（例如某个玩家的指令与封禁操作）。
func (db *DB) AuditByTarget(ctx context.Context, targetType, targetID string, limit int) ([]AuditEntry, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := db.sql.QueryContext(ctx, `SELECT id, ts, actor_id, actor_name, action, target_type, target_id,
		detail, ip, user_agent, result, request_id, prev_hash, hash FROM audit_logs
		WHERE target_type = ? AND target_id = ? ORDER BY ts DESC LIMIT ?`, targetType, targetID, limit)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "查询玩家审计失败", err)
	}
	defer func() {
		_ = rows.Close()
	}()
	result := make([]AuditEntry, 0, limit)
	for rows.Next() {
		var (
			entry AuditEntry
			ts    int64
		)
		if err := rows.Scan(&entry.ID, &ts, &entry.ActorID, &entry.ActorName, &entry.Action,
			&entry.TargetType, &entry.TargetID, &entry.Detail, &entry.IP,
			&entry.UserAgent, &entry.Result, &entry.RequestID, &entry.PrevHash,
			&entry.Hash); err != nil {
			return nil, apperr.Wrap(apperr.CodeInternal, "读取玩家审计失败", err)
		}
		entry.TS = time.Unix(ts, 0)
		result = append(result, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "遍历玩家审计失败", err)
	}
	return result, nil
}

// ReplaceWhitelistFlags 以文件为准，重置所有玩家的白名单标记。
func (db *DB) ReplaceWhitelistFlags(ctx context.Context, steamIDs []string) (int, error) {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return 0, apperr.Wrap(apperr.CodeInternal, "更新白名单标记失败", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()
	if _, err := tx.ExecContext(ctx, `UPDATE players SET is_whitelisted = 0`); err != nil {
		return 0, apperr.Wrap(apperr.CodeInternal, "重置白名单标记失败", err)
	}
	affected := 0
	for _, steamID := range steamIDs {
		result, execErr := tx.ExecContext(ctx, `UPDATE players SET is_whitelisted = 1 WHERE steam_id = ?`, steamID)
		if execErr != nil {
			return 0, apperr.Wrap(apperr.CodeInternal, "更新白名单标记失败", execErr)
		}
		if count, _ := result.RowsAffected(); count > 0 {
			affected++
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, apperr.Wrap(apperr.CodeInternal, "提交白名单标记失败", err)
	}
	return affected, nil
}
