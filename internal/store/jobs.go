package store

import (
	"context"
	"strings"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
)

type Job struct {
	ID           string
	Type         string
	State        string
	Progress     int
	Message      string
	Payload      string
	Result       string
	ErrorCode    string
	ErrorMessage string
	ActorID      string
	CreatedAt    time.Time
	StartedAt    *time.Time
	EndedAt      *time.Time
}

func (db *DB) CreateJob(ctx context.Context, job Job) error {
	_, err := db.sql.ExecContext(ctx, `INSERT INTO jobs
		(id, type, state, progress, message, payload, result, error_code, error_message, actor_id, created_at, started_at, ended_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, NULL)`,
		job.ID, job.Type, job.State, job.Progress, job.Message, job.Payload, job.Result,
		job.ErrorCode, job.ErrorMessage, job.ActorID, job.CreatedAt.Unix())
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "创建任务失败", err)
	}
	return nil
}

func (db *DB) UpdateJob(ctx context.Context, job Job) error {
	_, err := db.sql.ExecContext(ctx, `UPDATE jobs SET state = ?, progress = ?, message = ?, result = ?,
		error_code = ?, error_message = ?, started_at = ?, ended_at = ? WHERE id = ?`,
		job.State, job.Progress, job.Message, job.Result, job.ErrorCode, job.ErrorMessage,
		unixOrNil(job.StartedAt), unixOrNil(job.EndedAt), job.ID)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "更新任务失败", err)
	}
	return nil
}

func (db *DB) JobByID(ctx context.Context, id string) (Job, error) {
	row := db.sql.QueryRowContext(ctx, `SELECT id, type, state, progress, message, payload, result,
		error_code, error_message, actor_id, created_at, started_at, ended_at FROM jobs WHERE id = ?`, id)
	return scanJob(row)
}

func (db *DB) ListJobs(ctx context.Context, state string, limit int) ([]Job, error) {
	if limit <= 0 || limit > 200 {
		limit = 30
	}
	query := `SELECT id, type, state, progress, message, payload, result, error_code, error_message,
		actor_id, created_at, started_at, ended_at FROM jobs`
	args := []any{}
	if state != "" {
		query += ` WHERE state = ?`
		args = append(args, state)
	}
	query += ` ORDER BY created_at DESC LIMIT ?`
	args = append(args, limit)
	rows, err := db.sql.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "查询任务失败", err)
	}
	defer func() {
		_ = rows.Close()
	}()
	result := make([]Job, 0, limit)
	for rows.Next() {
		job, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, job)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "遍历任务失败", err)
	}
	return result, nil
}

func (db *DB) DeleteJobsByState(ctx context.Context, states []string) (int64, error) {
	if len(states) == 0 {
		return 0, nil
	}
	placeholders := make([]string, len(states))
	args := make([]any, len(states))
	for index, state := range states {
		placeholders[index] = "?"
		args[index] = state
	}
	query := `DELETE FROM jobs WHERE state IN (` + strings.Join(placeholders, ", ") + `)`
	result, err := db.sql.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, apperr.Wrap(apperr.CodeInternal, "清理任务失败", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, apperr.Wrap(apperr.CodeInternal, "读取清理结果失败", err)
	}
	return affected, nil
}

func (db *DB) InterruptActiveJobs(ctx context.Context, at time.Time) (int64, error) {
	result, err := db.sql.ExecContext(ctx, `UPDATE jobs SET state = 'interrupted', ended_at = ?,
		error_code = 'INTERRUPTED', error_message = '面板重启导致任务中断'
		WHERE state IN ('pending', 'running')`, at.Unix())
	if err != nil {
		return 0, apperr.Wrap(apperr.CodeInternal, "中断遗留任务失败", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, apperr.Wrap(apperr.CodeInternal, "读取中断结果失败", err)
	}
	return affected, nil
}

func scanJob(row rowScanner) (Job, error) {
	var (
		job       Job
		createdAt int64
		startedAt *int64
		endedAt   *int64
	)
	err := row.Scan(&job.ID, &job.Type, &job.State, &job.Progress, &job.Message, &job.Payload, &job.Result,
		&job.ErrorCode, &job.ErrorMessage, &job.ActorID, &createdAt, &startedAt, &endedAt)
	if err != nil {
		if isNoRows(err) {
			return Job{}, apperr.New(apperr.CodeNotFound, "任务不存在")
		}
		return Job{}, apperr.Wrap(apperr.CodeInternal, "读取任务失败", err)
	}
	job.CreatedAt = time.Unix(createdAt, 0)
	if startedAt != nil {
		value := time.Unix(*startedAt, 0)
		job.StartedAt = &value
	}
	if endedAt != nil {
		value := time.Unix(*endedAt, 0)
		job.EndedAt = &value
	}
	return job, nil
}

func unixOrNil(value *time.Time) any {
	if value == nil {
		return nil
	}
	return value.Unix()
}
