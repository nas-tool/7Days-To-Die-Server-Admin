package scheduler

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/config"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/store"
)

func newTestScheduler(t *testing.T, fixed time.Time) (*Scheduler, *store.DB) {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	if err := db.Migrate(context.Background()); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Close()
	})
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	scheduler := New(db, logger)
	scheduler.clock = func() time.Time {
		return fixed
	}
	return scheduler, db
}

func TestValidate_WhenExpressionInvalid_ExpectValidationFailed(t *testing.T) {
	fixed := time.Date(2026, 11, 10, 4, 0, 30, 0, time.UTC)
	scheduler, _ := newTestScheduler(t, fixed)
	if err := scheduler.Validate("0 4 * * *"); err != nil {
		t.Fatalf("合法表达式被拒绝: %v", err)
	}
	if err := scheduler.Validate("@daily"); err != nil {
		t.Fatalf("描述式表达式被拒绝: %v", err)
	}
	if err := scheduler.Validate("not a cron"); !apperr.Is(err, apperr.CodeValidationFailed) {
		t.Fatalf("非法表达式应返回 VALIDATION_FAILED，实际 %v", err)
	}
}

func TestEnsureDefaults_WhenCalledTwice_ExpectNoDuplicate(t *testing.T) {
	fixed := time.Date(2026, 11, 10, 4, 0, 30, 0, time.UTC)
	scheduler, db := newTestScheduler(t, fixed)
	cfg := config.Defaults()
	cfg.SteamCMD.AutoUpdate = true
	if err := scheduler.EnsureDefaults(context.Background(), &cfg); err != nil {
		t.Fatalf("首次初始化失败: %v", err)
	}
	first, err := db.ListSchedules(context.Background())
	if err != nil {
		t.Fatalf("查询计划任务失败: %v", err)
	}
	if len(first) != 2 {
		t.Fatalf("应创建备份与更新两条内置任务，实际 %d 条", len(first))
	}
	for _, item := range first {
		if item.NextRunAt == nil || !item.Enabled {
			t.Fatalf("内置任务应启用且带下次执行时间: %+v", item)
		}
	}
	if err := scheduler.EnsureDefaults(context.Background(), &cfg); err != nil {
		t.Fatalf("重复初始化失败: %v", err)
	}
	second, err := db.ListSchedules(context.Background())
	if err != nil {
		t.Fatalf("再次查询失败: %v", err)
	}
	if len(second) != len(first) {
		t.Fatalf("重复初始化产生了重复任务，%d -> %d", len(first), len(second))
	}
	if err := db.DeleteSchedule(context.Background(), first[0].ID); err != nil {
		t.Fatalf("删除任务失败: %v", err)
	}
	if err := scheduler.EnsureDefaults(context.Background(), &cfg); err != nil {
		t.Fatalf("删除后再次初始化失败: %v", err)
	}
	third, err := db.ListSchedules(context.Background())
	if err != nil {
		t.Fatalf("第三次查询失败: %v", err)
	}
	if len(third) != 1 {
		t.Fatalf("用户删除的任务不应被自动重建，实际 %d 条", len(third))
	}
}

func TestTick_WhenMinuteMatches_ExpectActionOnce(t *testing.T) {
	fixed := time.Date(2026, 11, 10, 4, 0, 30, 0, time.UTC)
	scheduler, db := newTestScheduler(t, fixed)
	calls := 0
	scheduler.Register(KindBackup, func(ctx context.Context, options map[string]any) error {
		calls++
		return nil
	})
	if err := db.CreateSchedule(context.Background(), store.Schedule{
		ID:      store.NewID(),
		Kind:    KindBackup,
		Cron:    "0 4 * * *",
		Enabled: true,
		Options: "{}",
	}); err != nil {
		t.Fatalf("创建任务失败: %v", err)
	}
	if err := scheduler.Tick(context.Background()); err != nil {
		t.Fatalf("首次巡检失败: %v", err)
	}
	if calls != 1 {
		t.Fatalf("应触发一次，实际 %d 次", calls)
	}
	if err := scheduler.Tick(context.Background()); err != nil {
		t.Fatalf("重复巡检失败: %v", err)
	}
	if calls != 1 {
		t.Fatalf("同一分钟不应重复触发，实际 %d 次", calls)
	}
	items, err := db.ListSchedules(context.Background())
	if err != nil {
		t.Fatalf("查询任务失败: %v", err)
	}
	if items[0].LastRunAt == nil || !items[0].LastRunAt.Equal(fixed.Truncate(time.Minute)) {
		t.Fatalf("上次执行时间不正确: %+v", items[0].LastRunAt)
	}
	if items[0].LastResult != "ok" {
		t.Fatalf("执行结果应为 ok，实际 %q", items[0].LastResult)
	}
}

func TestTick_WhenDisabledOrUnregistered_ExpectNoAction(t *testing.T) {
	fixed := time.Date(2026, 11, 10, 4, 0, 30, 0, time.UTC)
	scheduler, db := newTestScheduler(t, fixed)
	calls := 0
	scheduler.Register(KindBackup, func(ctx context.Context, options map[string]any) error {
		calls++
		return nil
	})
	for _, item := range []store.Schedule{
		{ID: store.NewID(), Kind: KindBackup, Cron: "0 4 * * *", Enabled: false, Options: "{}"},
		{ID: store.NewID(), Kind: KindRestart, Cron: "0 4 * * *", Enabled: true, Options: "{}"},
	} {
		if err := db.CreateSchedule(context.Background(), item); err != nil {
			t.Fatalf("创建任务失败: %v", err)
		}
	}
	if err := scheduler.Tick(context.Background()); err != nil {
		t.Fatalf("巡检失败: %v", err)
	}
	if calls != 0 {
		t.Fatalf("禁用任务不应触发，实际 %d 次", calls)
	}
	items, err := db.ListSchedules(context.Background())
	if err != nil {
		t.Fatalf("查询任务失败: %v", err)
	}
	unregistered := 0
	for _, item := range items {
		if item.Kind == KindRestart {
			unregistered++
			if item.LastResult == "" || item.LastRunAt == nil {
				t.Fatalf("未注册类型应记录失败原因，实际 %+v", item)
			}
		}
	}
	if unregistered != 1 {
		t.Fatal("未注册类型的任务未被执行检查")
	}
}
