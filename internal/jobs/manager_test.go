package jobs

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/events"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/store"
)

func newTestManager(t *testing.T) *Manager {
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
	return NewManager(db, events.NewBus(), 1)
}

func waitForState(t *testing.T, manager *Manager, id, state string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		job, err := manager.Get(context.Background(), id)
		if err == nil && job.State == state {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("任务 %s 未进入 %s 状态", id, state)
}

func TestSubmit_WhenSameGroupBusy_ExpectJobConflict(t *testing.T) {
	manager := newTestManager(t)
	started := make(chan struct{})
	release := make(chan struct{})
	first, err := manager.Submit(context.Background(), Request{
		Type:  TypeStart,
		Group: GroupServerLifecycle,
		Runner: func(ctx context.Context, reporter Reporter) (any, error) {
			close(started)
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			return map[string]any{"ok": true}, nil
		},
	})
	if err != nil {
		t.Fatalf("首个任务提交失败: %v", err)
	}
	<-started
	_, err = manager.Submit(context.Background(), Request{
		Type:  TypeStop,
		Group: GroupServerLifecycle,
		Runner: func(ctx context.Context, reporter Reporter) (any, error) {
			return nil, nil
		},
	})
	if !apperr.Is(err, apperr.CodeJobConflict) {
		t.Fatalf("同组任务应返回 JOB_CONFLICT，实际 %v", err)
	}
	details := apperr.Details(err)
	if details["job_id"] != first.ID {
		t.Fatalf("冲突详情应指向进行中的任务，实际 %v", details)
	}
	close(release)
	waitForState(t, manager, first.ID, StateSucceeded)
	third, err := manager.Submit(context.Background(), Request{
		Type:  TypeRestart,
		Group: GroupServerLifecycle,
		Runner: func(ctx context.Context, reporter Reporter) (any, error) {
			return nil, nil
		},
	})
	if err != nil {
		t.Fatalf("互斥释放后仍无法提交: %v", err)
	}
	waitForState(t, manager, third.ID, StateSucceeded)
}

func TestSubmit_WhenRunnerFails_ExpectFailedState(t *testing.T) {
	manager := newTestManager(t)
	job, err := manager.Submit(context.Background(), Request{
		Type: TypeVerify,
		Runner: func(ctx context.Context, reporter Reporter) (any, error) {
			return nil, errors.New("校验失败")
		},
	})
	if err != nil {
		t.Fatalf("提交失败: %v", err)
	}
	waitForState(t, manager, job.ID, StateFailed)
	stored, err := manager.Get(context.Background(), job.ID)
	if err != nil {
		t.Fatalf("读取任务失败: %v", err)
	}
	if stored.ErrorMessage == "" {
		t.Fatal("失败任务应记录错误信息")
	}
}

func TestRecover_WhenActiveJobsExist_ExpectInterrupted(t *testing.T) {
	manager := newTestManager(t)
	job, err := manager.Submit(context.Background(), Request{
		Type: TypeBackup,
		Runner: func(ctx context.Context, reporter Reporter) (any, error) {
			return nil, nil
		},
	})
	if err != nil {
		t.Fatalf("提交失败: %v", err)
	}
	waitForState(t, manager, job.ID, StateSucceeded)
	if err := manager.db.CreateJob(context.Background(), store.Job{
		ID:        store.NewID(),
		Type:      TypeBackup,
		State:     StateRunning,
		Payload:   "{}",
		Result:    "{}",
		CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("写入遗留运行任务失败: %v", err)
	}
	affected, err := manager.Recover(context.Background())
	if err != nil {
		t.Fatalf("恢复失败: %v", err)
	}
	if affected != 1 {
		t.Fatalf("应标记 1 条中断任务，实际 %d", affected)
	}
	list, err := manager.List(context.Background(), StateInterrupted, 10)
	if err != nil {
		t.Fatalf("查询中断任务失败: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("中断任务应为 1 条，实际 %d", len(list))
	}
}

func TestManager_WhenRunnerLogs_ExpectTailKeptAndStateRunning(t *testing.T) {
	manager := newTestManager(t)
	job, err := manager.Submit(context.Background(), Request{
		Type: TypeSteamCmd,
		Runner: func(ctx context.Context, reporter Reporter) (any, error) {
			reporter.Report(10, "开始")
			reporter.Log("Loading Steam API...OK")
			reporter.Log("ILocalize::AddFile() failed to load file")
			reporter.Report(50, "下载中")
			return nil, nil
		},
	})
	if err != nil {
		t.Fatalf("提交任务失败: %v", err)
	}
	waitForState(t, manager, job.ID, StateSucceeded)
	stored, err := manager.Get(context.Background(), job.ID)
	if err != nil {
		t.Fatalf("读取任务失败: %v", err)
	}
	if len(stored.Logs) != 2 {
		t.Fatalf("应保留 2 行日志，实际 %d", len(stored.Logs))
	}
	if stored.Logs[0].Line != "Loading Steam API...OK" {
		t.Fatalf("日志顺序不对: %+v", stored.Logs)
	}
	if stored.Logs[1].TS == 0 {
		t.Fatal("日志应带时间戳")
	}
}

func TestManager_WhenManyLogs_ExpectTailCapped(t *testing.T) {
	manager := newTestManager(t)
	job, err := manager.Submit(context.Background(), Request{
		Type: TypeSteamCmd,
		Runner: func(ctx context.Context, reporter Reporter) (any, error) {
			for index := 0; index < maxJobLogLines+50; index++ {
				reporter.Log("line")
			}
			return nil, nil
		},
	})
	if err != nil {
		t.Fatalf("提交任务失败: %v", err)
	}
	waitForState(t, manager, job.ID, StateSucceeded)
	stored, err := manager.Get(context.Background(), job.ID)
	if err != nil {
		t.Fatalf("读取任务失败: %v", err)
	}
	if len(stored.Logs) > maxJobLogLines {
		t.Fatalf("日志最多保留 %d 行，实际 %d", maxJobLogLines, len(stored.Logs))
	}
}

func TestManager_WhenReportingProgress_ExpectEventsCarryRunningState(t *testing.T) {
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Close()
	})
	if err := db.Migrate(context.Background()); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	bus := events.NewBus()
	manager := NewManager(db, bus, 1)
	subscriber, stream := bus.Subscribe(64)
	defer bus.Unsubscribe(subscriber)

	job, err := manager.Submit(context.Background(), Request{
		Type: TypeSteamCmd,
		Runner: func(ctx context.Context, reporter Reporter) (any, error) {
			reporter.Report(30, "正在下载")
			time.Sleep(200 * time.Millisecond)
			return nil, nil
		},
	})
	if err != nil {
		t.Fatalf("提交任务失败: %v", err)
	}
	deadline := time.After(3 * time.Second)
	for {
		select {
		case event := <-stream:
			current, ok := event.Data.(Job)
			if !ok || current.ID != job.ID {
				continue
			}
			if current.State == StateRunning && current.Progress == 30 {
				return
			}
		case <-deadline:
			t.Fatal("进度事件应携带 running 状态，实际未收到")
		}
	}
}

func TestManager_WhenClearFailed_ExpectOnlyFailuresRemoved(t *testing.T) {
	manager := newTestManager(t)

	submit := func(runner Runner) string {
		job, err := manager.Submit(context.Background(), Request{Type: TypeSteamCmd, Runner: runner})
		if err != nil {
			t.Fatalf("提交任务失败: %v", err)
		}
		return job.ID
	}
	failedID := submit(func(ctx context.Context, reporter Reporter) (any, error) {
		return nil, apperr.New(apperr.CodeInternal, "boom")
	})
	succeededID := submit(func(ctx context.Context, reporter Reporter) (any, error) {
		return nil, nil
	})
	waitForState(t, manager, failedID, StateFailed)
	waitForState(t, manager, succeededID, StateSucceeded)

	affected, err := manager.ClearFailed(context.Background())
	if err != nil {
		t.Fatalf("清空失败任务失败: %v", err)
	}
	if affected != 1 {
		t.Fatalf("应清理 1 条失败任务，实际 %d", affected)
	}
	if _, err := manager.Get(context.Background(), failedID); !apperr.Is(err, apperr.CodeNotFound) {
		t.Fatalf("失败任务应已删除，实际 err=%v", err)
	}
	kept, err := manager.Get(context.Background(), succeededID)
	if err != nil {
		t.Fatalf("成功任务不应被删除: %v", err)
	}
	if kept.State != StateSucceeded {
		t.Fatalf("成功任务状态应保留，实际 %s", kept.State)
	}
}
