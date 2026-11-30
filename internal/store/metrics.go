package store

import (
	"context"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
)

type MetricSample struct {
	TS         time.Time
	CPUPercent float64
	MemUsed    uint64
	MemTotal   uint64
	SwapUsed   uint64
	SwapTotal  uint64
	DiskUsed   uint64
	DiskTotal  uint64
	HostCPU    float64
	HostMem    uint64
}

type Schedule struct {
	ID         string
	Kind       string
	Cron       string
	Enabled    bool
	Options    string
	LastRunAt  *time.Time
	NextRunAt  *time.Time
	LastResult string
}

func (db *DB) InsertMetric(ctx context.Context, sample MetricSample) error {
	_, err := db.sql.ExecContext(ctx, `INSERT OR REPLACE INTO metric_samples
		(ts, cpu_percent, mem_used, mem_total, swap_used, swap_total, disk_used, disk_total, host_cpu_percent, host_mem_used)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sample.TS.Unix(), sample.CPUPercent, sample.MemUsed, sample.MemTotal,
		sample.SwapUsed, sample.SwapTotal, sample.DiskUsed, sample.DiskTotal,
		sample.HostCPU, sample.HostMem)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "写入指标采样失败", err)
	}
	return nil
}

func (db *DB) RecentMetrics(ctx context.Context, since time.Time, limit int) ([]MetricSample, error) {
	if limit <= 0 || limit > 2000 {
		limit = 720
	}
	rows, err := db.sql.QueryContext(ctx, `SELECT ts, cpu_percent, mem_used, mem_total, swap_used, swap_total, disk_used, disk_total, host_cpu_percent, host_mem_used
		FROM metric_samples WHERE ts >= ? ORDER BY ts DESC LIMIT ?`, since.Unix(), limit)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "查询指标采样失败", err)
	}
	defer func() {
		_ = rows.Close()
	}()
	result := make([]MetricSample, 0)
	for rows.Next() {
		var (
			sample MetricSample
			ts     int64
		)
		if err := rows.Scan(&ts, &sample.CPUPercent, &sample.MemUsed, &sample.MemTotal,
			&sample.SwapUsed, &sample.SwapTotal, &sample.DiskUsed, &sample.DiskTotal,
			&sample.HostCPU, &sample.HostMem); err != nil {
			return nil, apperr.Wrap(apperr.CodeInternal, "读取指标采样失败", err)
		}
		sample.TS = time.Unix(ts, 0)
		result = append(result, sample)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "遍历指标采样失败", err)
	}
	return result, nil
}

func (db *DB) DeleteMetricsBefore(ctx context.Context, before time.Time) (int64, error) {
	result, err := db.sql.ExecContext(ctx, `DELETE FROM metric_samples WHERE ts < ?`, before.Unix())
	if err != nil {
		return 0, apperr.Wrap(apperr.CodeInternal, "清理指标采样失败", err)
	}
	return result.RowsAffected()
}

func (db *DB) ListSchedules(ctx context.Context) ([]Schedule, error) {
	rows, err := db.sql.QueryContext(ctx, `SELECT id, kind, cron, enabled, options, last_run_at, next_run_at, last_result
		FROM scheduled_tasks ORDER BY kind`)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "查询计划任务失败", err)
	}
	defer func() {
		_ = rows.Close()
	}()
	result := make([]Schedule, 0)
	for rows.Next() {
		schedule, err := scanSchedule(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, schedule)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "遍历计划任务失败", err)
	}
	return result, nil
}

func (db *DB) CreateSchedule(ctx context.Context, schedule Schedule) error {
	_, err := db.sql.ExecContext(ctx, `INSERT INTO scheduled_tasks (id, kind, cron, enabled, options, last_run_at, next_run_at, last_result)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		schedule.ID, schedule.Kind, schedule.Cron, boolToInt(schedule.Enabled), schedule.Options,
		unixOrNil(schedule.LastRunAt), unixOrNil(schedule.NextRunAt), schedule.LastResult)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "创建计划任务失败", err)
	}
	return nil
}

func (db *DB) UpdateSchedule(ctx context.Context, schedule Schedule) error {
	_, err := db.sql.ExecContext(ctx, `UPDATE scheduled_tasks SET kind = ?, cron = ?, enabled = ?, options = ?,
		next_run_at = ?, last_run_at = ?, last_result = ? WHERE id = ?`,
		schedule.Kind, schedule.Cron, boolToInt(schedule.Enabled), schedule.Options,
		unixOrNil(schedule.NextRunAt), unixOrNil(schedule.LastRunAt), schedule.LastResult, schedule.ID)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "更新计划任务失败", err)
	}
	return nil
}

func (db *DB) DeleteSchedule(ctx context.Context, id string) error {
	if _, err := db.sql.ExecContext(ctx, `DELETE FROM scheduled_tasks WHERE id = ?`, id); err != nil {
		return apperr.Wrap(apperr.CodeInternal, "删除计划任务失败", err)
	}
	return nil
}

func scanSchedule(row rowScanner) (Schedule, error) {
	var (
		schedule  Schedule
		enabled   int
		lastRunAt *int64
		nextRunAt *int64
	)
	err := row.Scan(&schedule.ID, &schedule.Kind, &schedule.Cron, &enabled, &schedule.Options,
		&lastRunAt, &nextRunAt, &schedule.LastResult)
	if err != nil {
		if isNoRows(err) {
			return Schedule{}, apperr.New(apperr.CodeNotFound, "计划任务不存在")
		}
		return Schedule{}, apperr.Wrap(apperr.CodeInternal, "读取计划任务失败", err)
	}
	schedule.Enabled = enabled != 0
	if lastRunAt != nil {
		value := time.Unix(*lastRunAt, 0)
		schedule.LastRunAt = &value
	}
	if nextRunAt != nil {
		value := time.Unix(*nextRunAt, 0)
		schedule.NextRunAt = &value
	}
	return schedule, nil
}
