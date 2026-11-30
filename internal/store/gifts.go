package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
)

// GiftPack 是一组可重复下发的指令模板。
type GiftPack struct {
	ID          string
	Name        string
	Description string
	Lines       []string
	AutoJoin    bool
	OnlyNew     bool
	Enabled     bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
	UpdatedBy   string
}

// GiftDelivery 记录一次礼包发放结果；Sent 为 false 表示该次尝试失败。
type GiftDelivery struct {
	ID         string
	PackID     string
	SteamID    string
	PlayerName string
	ActorID    string
	Sent       bool
	Detail     string
	CreatedAt  time.Time
}

func (db *DB) ListGiftPacks(ctx context.Context) ([]GiftPack, error) {
	rows, err := db.sql.QueryContext(ctx, `SELECT id, name, description, lines, auto_join, only_new, enabled,
		created_at, updated_at, updated_by FROM gift_packs ORDER BY created_at ASC`)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "查询礼包失败", err)
	}
	defer func() {
		_ = rows.Close()
	}()
	result := make([]GiftPack, 0, 8)
	for rows.Next() {
		pack, err := scanGiftPack(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, pack)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "遍历礼包失败", err)
	}
	return result, nil
}

func (db *DB) GiftPackByID(ctx context.Context, id string) (GiftPack, error) {
	row := db.sql.QueryRowContext(ctx, `SELECT id, name, description, lines, auto_join, only_new, enabled,
		created_at, updated_at, updated_by FROM gift_packs WHERE id = ?`, id)
	return scanGiftPack(row)
}

func (db *DB) CreateGiftPack(ctx context.Context, pack GiftPack) error {
	lines, err := json.Marshal(pack.Lines)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "序列化礼包指令失败", err)
	}
	_, err = db.sql.ExecContext(ctx, `INSERT INTO gift_packs
		(id, name, description, lines, auto_join, only_new, enabled, created_at, updated_at, updated_by)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		pack.ID, pack.Name, pack.Description, string(lines),
		boolToInt(pack.AutoJoin), boolToInt(pack.OnlyNew), boolToInt(pack.Enabled),
		pack.CreatedAt.Unix(), pack.UpdatedAt.Unix(), pack.UpdatedBy)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "创建礼包失败", err)
	}
	return nil
}

func (db *DB) UpdateGiftPack(ctx context.Context, pack GiftPack) error {
	lines, err := json.Marshal(pack.Lines)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "序列化礼包指令失败", err)
	}
	result, err := db.sql.ExecContext(ctx, `UPDATE gift_packs SET name = ?, description = ?, lines = ?,
		auto_join = ?, only_new = ?, enabled = ?, updated_at = ?, updated_by = ? WHERE id = ?`,
		pack.Name, pack.Description, string(lines),
		boolToInt(pack.AutoJoin), boolToInt(pack.OnlyNew), boolToInt(pack.Enabled),
		pack.UpdatedAt.Unix(), pack.UpdatedBy, pack.ID)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "更新礼包失败", err)
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return apperr.New(apperr.CodeNotFound, "礼包不存在")
	}
	return nil
}

func (db *DB) DeleteGiftPack(ctx context.Context, id string) error {
	if _, err := db.sql.ExecContext(ctx, `DELETE FROM gift_packs WHERE id = ?`, id); err != nil {
		return apperr.Wrap(apperr.CodeInternal, "删除礼包失败", err)
	}
	return nil
}

func (db *DB) RecordGiftDelivery(ctx context.Context, delivery GiftDelivery) error {
	_, err := db.sql.ExecContext(ctx, `INSERT INTO gift_deliveries
		(id, pack_id, steam_id, player_name, actor_id, sent, detail, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		delivery.ID, delivery.PackID, delivery.SteamID, delivery.PlayerName,
		delivery.ActorID, boolToInt(delivery.Sent), delivery.Detail, delivery.CreatedAt.Unix())
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "记录礼包发放失败", err)
	}
	return nil
}

// GiftDelivered 判断某个礼包是否已经发给过该玩家（用于自动礼包去重）。
func (db *DB) GiftDelivered(ctx context.Context, packID, steamID string) (bool, error) {
	var count int
	err := db.sql.QueryRowContext(ctx, `SELECT COUNT(1) FROM gift_deliveries
		WHERE pack_id = ? AND steam_id = ? AND sent = 1`, packID, steamID).Scan(&count)
	if err != nil {
		return false, apperr.Wrap(apperr.CodeInternal, "查询礼包发放记录失败", err)
	}
	return count > 0, nil
}

func (db *DB) RecentGiftDeliveries(ctx context.Context, limit int) ([]GiftDelivery, error) {
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	rows, err := db.sql.QueryContext(ctx, `SELECT id, pack_id, steam_id, player_name, actor_id, sent, detail, created_at
		FROM gift_deliveries ORDER BY created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "查询礼包发放记录失败", err)
	}
	defer func() {
		_ = rows.Close()
	}()
	result := make([]GiftDelivery, 0, limit)
	for rows.Next() {
		var (
			item      GiftDelivery
			sent      int
			createdAt int64
		)
		if err := rows.Scan(&item.ID, &item.PackID, &item.SteamID, &item.PlayerName, &item.ActorID,
			&sent, &item.Detail, &createdAt); err != nil {
			return nil, apperr.Wrap(apperr.CodeInternal, "读取礼包发放记录失败", err)
		}
		item.Sent = sent == 1
		item.CreatedAt = time.Unix(createdAt, 0)
		result = append(result, item)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "遍历礼包发放记录失败", err)
	}
	return result, nil
}

// PlayerSessionCount 返回玩家历史会话数，用于判断「是否新玩家」。
func (db *DB) PlayerSessionCount(ctx context.Context, steamID string) (int, error) {
	var count int
	err := db.sql.QueryRowContext(ctx, `SELECT COUNT(1) FROM player_sessions WHERE steam_id = ?`, steamID).Scan(&count)
	if err != nil {
		return 0, apperr.Wrap(apperr.CodeInternal, "查询玩家会话数失败", err)
	}
	return count, nil
}

func scanGiftPack(scanner interface {
	Scan(dest ...any) error
}) (GiftPack, error) {
	var (
		pack      GiftPack
		rawLines  string
		autoJoin  int
		onlyNew   int
		enabled   int
		createdAt int64
		updatedAt int64
	)
	err := scanner.Scan(&pack.ID, &pack.Name, &pack.Description, &rawLines, &autoJoin, &onlyNew, &enabled,
		&createdAt, &updatedAt, &pack.UpdatedBy)
	if err != nil {
		if isNoRows(err) {
			return GiftPack{}, apperr.New(apperr.CodeNotFound, "礼包不存在")
		}
		return GiftPack{}, apperr.Wrap(apperr.CodeInternal, "读取礼包失败", err)
	}
	pack.Lines = []string{}
	_ = json.Unmarshal([]byte(rawLines), &pack.Lines)
	pack.AutoJoin = autoJoin == 1
	pack.OnlyNew = onlyNew == 1
	pack.Enabled = enabled == 1
	pack.CreatedAt = time.Unix(createdAt, 0)
	pack.UpdatedAt = time.Unix(updatedAt, 0)
	return pack, nil
}
