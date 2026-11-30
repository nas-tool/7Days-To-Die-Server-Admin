package store

import (
	"context"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
)

type Backup struct {
	ID            string
	Filename      string
	RelPath       string
	SizeBytes     int64
	SHA256        string
	Kind          string
	World         string
	GameName      string
	ServerVersion string
	Note          string
	Consistent    bool
	State         string
	CreatedBy     string
	CreatedAt     time.Time
	RemoteState   string
	RemoteURL     string
}

func (db *DB) InsertBackup(ctx context.Context, backup Backup) error {
	_, err := db.sql.ExecContext(ctx, `INSERT INTO backups
		(id, filename, rel_path, size_bytes, sha256, kind, world, game_name, server_version, note, consistent, state, created_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		backup.ID, backup.Filename, backup.RelPath, backup.SizeBytes, backup.SHA256, backup.Kind,
		backup.World, backup.GameName, backup.ServerVersion, backup.Note, boolToInt(backup.Consistent),
		backup.State, backup.CreatedBy, backup.CreatedAt.Unix())
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "写入备份记录失败", err)
	}
	return nil
}

func (db *DB) UpdateBackupState(ctx context.Context, id, state string, size int64, sha string) error {
	_, err := db.sql.ExecContext(ctx, `UPDATE backups SET state = ?, size_bytes = ?, sha256 = ? WHERE id = ?`, state, size, sha, id)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "更新备份状态失败", err)
	}
	return nil
}

// SetBackupRemote 更新备份的异地存储状态。
func (db *DB) SetBackupRemote(ctx context.Context, id, state, url string) error {
	if _, err := db.sql.ExecContext(ctx, `UPDATE backups SET remote_state = ?, remote_url = ? WHERE id = ?`,
		state, url, id); err != nil {
		return apperr.Wrap(apperr.CodeInternal, "更新备份远端状态失败", err)
	}
	return nil
}

func (db *DB) BackupByID(ctx context.Context, id string) (Backup, error) {
	row := db.sql.QueryRowContext(ctx, `SELECT id, filename, rel_path, size_bytes, sha256, kind, world, game_name,
		server_version, note, consistent, state, created_by, created_at, remote_state, remote_url FROM backups WHERE id = ?`, id)
	return scanBackup(row)
}

func (db *DB) ListBackups(ctx context.Context, limit int) ([]Backup, error) {
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	rows, err := db.sql.QueryContext(ctx, `SELECT id, filename, rel_path, size_bytes, sha256, kind, world, game_name,
		server_version, note, consistent, state, created_by, created_at, remote_state, remote_url FROM backups
		ORDER BY created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "查询备份失败", err)
	}
	defer func() {
		_ = rows.Close()
	}()
	result := make([]Backup, 0, limit)
	for rows.Next() {
		backup, err := scanBackup(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, backup)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "遍历备份失败", err)
	}
	return result, nil
}

func (db *DB) DeleteBackup(ctx context.Context, id string) error {
	_, err := db.sql.ExecContext(ctx, `DELETE FROM backups WHERE id = ?`, id)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "删除备份记录失败", err)
	}
	return nil
}

func (db *DB) ExcessBackups(ctx context.Context, keep int) ([]Backup, error) {
	if keep < 1 {
		keep = 1
	}
	rows, err := db.sql.QueryContext(ctx, `SELECT id, filename, rel_path, size_bytes, sha256, kind, world, game_name,
		server_version, note, consistent, state, created_by, created_at FROM backups
		WHERE state = 'ready' AND kind <> 'pre_restore'
		ORDER BY created_at DESC LIMIT -1 OFFSET ?`, keep)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "查询过期备份失败", err)
	}
	defer func() {
		_ = rows.Close()
	}()
	result := make([]Backup, 0)
	for rows.Next() {
		backup, err := scanBackup(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, backup)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "遍历过期备份失败", err)
	}
	return result, nil
}

func scanBackup(row rowScanner) (Backup, error) {
	var (
		backup     Backup
		consistent int
		createdAt  int64
	)
	err := row.Scan(&backup.ID, &backup.Filename, &backup.RelPath, &backup.SizeBytes, &backup.SHA256, &backup.Kind,
		&backup.World, &backup.GameName, &backup.ServerVersion, &backup.Note, &consistent, &backup.State,
		&backup.CreatedBy, &createdAt, &backup.RemoteState, &backup.RemoteURL)
	if err != nil {
		if isNoRows(err) {
			return Backup{}, apperr.New(apperr.CodeNotFound, "备份不存在")
		}
		return Backup{}, apperr.Wrap(apperr.CodeInternal, "读取备份失败", err)
	}
	backup.Consistent = consistent != 0
	backup.CreatedAt = time.Unix(createdAt, 0)
	return backup, nil
}
