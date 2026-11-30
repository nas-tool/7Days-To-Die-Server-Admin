package scheduler

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/config"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/store"
	"github.com/robfig/cron/v3"
)

const (
	KindBackup  = "backup"
	KindRestart = "restart"
	KindUpdate  = "update"
	KindVerify  = "verify"
)

const defaultsSeededKey = "scheduler.defaults_seeded"

type Action func(ctx context.Context, options map[string]any) error

type Scheduler struct {
	db       *store.DB
	logger   *slog.Logger
	parser   cron.Parser
	clock    func() time.Time
	interval time.Duration
	mu       sync.RWMutex
	actions  map[string]Action
}

func New(db *store.DB, logger *slog.Logger) *Scheduler {
	return &Scheduler{
		db:       db,
		logger:   logger,
		parser:   cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor),
		clock:    time.Now,
		interval: 20 * time.Second,
		actions:  make(map[string]Action),
	}
}

func (s *Scheduler) Register(kind string, action Action) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.actions[kind] = action
}

func (s *Scheduler) Validate(expression string) error {
	if _, err := s.parser.Parse(expression); err != nil {
		return apperr.New(apperr.CodeValidationFailed, "定时表达式不合法").WithField("cron", err.Error())
	}
	return nil
}

func (s *Scheduler) Next(expression string, after time.Time) (time.Time, error) {
	spec, err := s.parser.Parse(expression)
	if err != nil {
		return time.Time{}, apperr.New(apperr.CodeValidationFailed, "定时表达式不合法").WithField("cron", err.Error())
	}
	return spec.Next(after), nil
}

func (s *Scheduler) EnsureDefaults(ctx context.Context, cfg *config.Config) error {
	raw, err := s.db.Setting(ctx, defaultsSeededKey)
	if err != nil && !apperr.Is(err, apperr.CodeNotFound) {
		return err
	}
	if raw == "1" {
		return nil
	}
	existing, err := s.db.ListSchedules(ctx)
	if err != nil {
		return err
	}
	seen := make(map[string]bool, len(existing))
	for _, item := range existing {
		seen[item.Kind] = true
	}
	now := s.clock().UTC()
	if !seen[KindBackup] && cfg.Backup.Schedule != "" {
		if err := s.addDefault(ctx, KindBackup, cfg.Backup.Schedule, now); err != nil {
			return err
		}
	}
	if !seen[KindUpdate] && cfg.SteamCMD.AutoUpdate && cfg.SteamCMD.UpdateCron != "" {
		if err := s.addDefault(ctx, KindUpdate, cfg.SteamCMD.UpdateCron, now); err != nil {
			return err
		}
	}
	return s.db.SetSetting(ctx, defaultsSeededKey, "1", "system", now)
}

func (s *Scheduler) addDefault(ctx context.Context, kind, expression string, now time.Time) error {
	if err := s.Validate(expression); err != nil {
		s.logger.Warn("invalid built-in schedule expression, skipped", "kind", kind, "cron", expression)
		return nil
	}
	next, _ := s.Next(expression, now)
	options, _ := json.Marshal(map[string]any{"builtin": true})
	return s.db.CreateSchedule(ctx, store.Schedule{
		ID:         store.NewID(),
		Kind:       kind,
		Cron:       expression,
		Enabled:    true,
		Options:    string(options),
		NextRunAt:  &next,
		LastResult: "",
	})
}

func (s *Scheduler) Run(ctx context.Context) {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.Tick(ctx); err != nil {
				s.logger.Warn("schedule tick failed", "err", apperr.LogText(err))
			}
		}
	}
}

func (s *Scheduler) Tick(ctx context.Context) error {
	now := s.clock().UTC()
	slot := now.Truncate(time.Minute)
	list, err := s.db.ListSchedules(ctx)
	if err != nil {
		return err
	}
	for _, item := range list {
		spec, parseErr := s.parser.Parse(item.Cron)
		if parseErr != nil {
			s.recordFailure(ctx, item, fmt.Sprintf("定时表达式不合法: %s", parseErr.Error()))
			continue
		}
		next := spec.Next(slot)
		if item.NextRunAt == nil || !item.NextRunAt.Equal(next) {
			updated := item
			updated.NextRunAt = &next
			if err := s.db.UpdateSchedule(ctx, updated); err != nil {
				s.logger.Warn("failed to update schedule next run", "id", item.ID, "err", apperr.LogText(err))
			}
		}
		if !item.Enabled {
			continue
		}
		if !spec.Next(slot.Add(-time.Nanosecond)).Equal(slot) {
			continue
		}
		if item.LastRunAt != nil && !item.LastRunAt.Before(slot) {
			continue
		}
		s.execute(ctx, item, slot, next)
	}
	return nil
}

func (s *Scheduler) execute(ctx context.Context, item store.Schedule, slot, next time.Time) {
	s.mu.RLock()
	action, registered := s.actions[item.Kind]
	s.mu.RUnlock()
	result := "ok"
	if !registered {
		result = "未注册的任务类型: " + item.Kind
	} else {
		options := map[string]any{}
		if item.Options != "" {
			if err := json.Unmarshal([]byte(item.Options), &options); err != nil {
				result = "任务参数不是合法 JSON: " + err.Error()
			}
		}
		if result == "ok" {
			if err := action(ctx, options); err != nil {
				result = err.Error()
			}
		}
	}
	updated := item
	updated.LastRunAt = &slot
	updated.NextRunAt = &next
	updated.LastResult = result
	if err := s.db.UpdateSchedule(ctx, updated); err != nil {
		s.logger.Warn("failed to persist schedule result", "id", item.ID, "err", apperr.LogText(err))
	}
	if s.logger != nil && result != "ok" {
		s.logger.Warn("schedule execution failed", "id", item.ID, "kind", item.Kind, "result", result)
	}
}

func (s *Scheduler) recordFailure(ctx context.Context, item store.Schedule, reason string) {
	if item.LastResult == reason {
		return
	}
	updated := item
	updated.LastResult = reason
	if err := s.db.UpdateSchedule(ctx, updated); err != nil {
		s.logger.Warn("failed to persist schedule error", "id", item.ID, "err", apperr.LogText(err))
	}
}
