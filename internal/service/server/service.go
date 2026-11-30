package server

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/audit"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/driver"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/events"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/game"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/jobs"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/env"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/store"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/telnetcfg"
)

const (
	ringCapacity   = 2000
	chatCapacity   = 500
	chatBackfill   = 256 << 10
	pendingRestart = "server.pending_restart"
)

type Snapshot struct {
	State          driver.State        `json:"state"`
	PID            int                 `json:"pid"`
	StartedAt      int64               `json:"started_at"`
	Version        string              `json:"version"`
	InstallDir     string              `json:"install_dir"`
	Installed      bool                `json:"installed"`
	Healthy        bool                `json:"healthy"`
	Reason         string              `json:"reason"`
	UptimeSeconds  int64               `json:"uptime_seconds"`
	Capabilities   driver.Capabilities `json:"-"`
	AutoRestart    bool                `json:"auto_restart"`
	PendingRestart bool                `json:"pending_restart"`
	Driver         string              `json:"driver"`
}

type LogEntry struct {
	Seq  int64  `json:"seq"`
	TS   int64  `json:"ts"`
	Line string `json:"line"`
}

type Service struct {
	env        *env.Env
	mu         sync.RWMutex
	state      driver.State
	status     driver.Status
	healthy    bool
	restarts   int
	lastReason string

	logMu    sync.RWMutex
	logRing  []LogEntry
	logSeq   int64
	logStart bool

	gameTimeMu sync.Mutex
	gameTime   GameTime
	gameTimeAt time.Time

	chatMu   sync.RWMutex
	chatRing []game.ChatMessage
	chatSeq  int64

	stopSubscribers chan struct{}
	beforeUpdate    func(ctx context.Context, actorID, note string) error
}

func New(environment *env.Env) *Service {
	return &Service{
		env:     environment,
		state:   driver.StateUnknown,
		logRing: make([]LogEntry, 0, ringCapacity),
	}
}

func (s *Service) SetBeforeUpdateHook(hook func(ctx context.Context, actorID, note string) error) {
	s.beforeUpdate = hook
}

func (s *Service) StartDaemon(ctx context.Context) {
	status, err := s.env.Driver.Attach(ctx)
	if err != nil {
		s.setState(driver.StateUnknown, err.Error())
	} else {
		s.applyStatus(status)
	}
	go s.healthLoop(ctx)
	go s.logLoop(ctx)
	go s.metricLoop(ctx)
}

func (s *Service) Snapshot(ctx context.Context) Snapshot {
	status, _ := s.env.Driver.Inspect(ctx)
	s.applyStatus(status)
	metrics, _ := s.env.Driver.Metrics(ctx)
	_ = metrics
	s.mu.RLock()
	snapshot := Snapshot{
		State:          s.state,
		PID:            s.status.PID,
		Version:        s.status.Version,
		InstallDir:     s.env.Driver.Paths().InstallDir,
		Installed:      s.status.Installed,
		Healthy:        s.healthy && s.state == driver.StateRunning,
		Reason:         s.lastReason,
		Capabilities:   s.env.Driver.Capabilities(),
		AutoRestart:    s.env.Config.Health.AutoRestart,
		Driver:         s.env.Driver.Kind(),
		PendingRestart: s.pendingRestart(ctx),
	}
	startedAt := s.status.StartedAt
	s.mu.RUnlock()
	if !startedAt.IsZero() {
		snapshot.StartedAt = startedAt.Unix()
		if s.state == driver.StateRunning || s.state == driver.StateStarting {
			snapshot.UptimeSeconds = int64(time.Since(startedAt).Seconds())
		}
	}
	return snapshot
}

func (s *Service) pendingRestart(ctx context.Context) bool {
	value, err := s.env.DB.Setting(ctx, pendingRestart)
	if err != nil {
		return false
	}
	return value == "1"
}

func (s *Service) MarkRestartPending(ctx context.Context) {
	_ = s.env.DB.SetSetting(ctx, pendingRestart, "1", "system", time.Now().UTC())
}

func (s *Service) ClearRestartPending(ctx context.Context) {
	_ = s.env.DB.SetSetting(ctx, pendingRestart, "0", "system", time.Now().UTC())
}

func (s *Service) Start(ctx context.Context, actorID string) (jobs.Job, error) {
	return s.env.Jobs.Submit(ctx, jobs.Request{
		Type:    jobs.TypeStart,
		Group:   jobs.GroupServerLifecycle,
		ActorID: actorID,
		Runner: func(runCtx context.Context, reporter jobs.Reporter) (any, error) {
			err := s.runStart(runCtx, reporter)
			if err != nil {
				s.recordAudit(runCtx, actorID, audit.ActionServerStart, "", err)
			}
			return nil, err
		},
	})
}

func (s *Service) Stop(ctx context.Context, actorID string, force bool) (jobs.Job, error) {
	return s.env.Jobs.Submit(ctx, jobs.Request{
		Type:    jobs.TypeStop,
		Group:   jobs.GroupServerLifecycle,
		ActorID: actorID,
		Payload: map[string]any{"force": force},
		Runner: func(runCtx context.Context, reporter jobs.Reporter) (any, error) {
			err := s.runStop(runCtx, reporter, force, actorID)
			if err != nil {
				s.recordAudit(runCtx, actorID, audit.ActionServerStop, "", err)
			}
			return nil, err
		},
	})
}

func (s *Service) Restart(ctx context.Context, actorID string) (jobs.Job, error) {
	return s.env.Jobs.Submit(ctx, jobs.Request{
		Type:    jobs.TypeRestart,
		Group:   jobs.GroupServerLifecycle,
		ActorID: actorID,
		Runner: func(runCtx context.Context, reporter jobs.Reporter) (any, error) {
			reporter.Report(5, "正在停止服务器")
			if err := s.runStop(runCtx, reporter, false, actorID); err != nil {
				return nil, err
			}
			reporter.Report(55, "正在启动服务器")
			err := s.runStart(runCtx, progressOffset(reporter, 60))
			if err != nil {
				s.recordAudit(runCtx, actorID, audit.ActionServerRestart, "", err)
			}
			return nil, err
		},
	})
}

func (s *Service) Install(ctx context.Context, actorID, branch string) (jobs.Job, error) {
	return s.env.Jobs.Submit(ctx, jobs.Request{
		Type:    jobs.TypeInstall,
		Group:   jobs.GroupServerLifecycle,
		ActorID: actorID,
		Payload: map[string]any{"branch": branch},
		Runner: func(runCtx context.Context, reporter jobs.Reporter) (any, error) {
			s.setState(driver.StateInstalling, "")
			reporter.Report(0, "开始安装服务端")
			err := s.env.Driver.Install(runCtx, driver.InstallParams{Branch: branch}, func(percent int, message string) {
				reporter.Report(percent, message)
			})
			if err != nil {
				s.setState(driver.StateCrashed, err.Error())
				s.recordAudit(runCtx, actorID, audit.ActionSettingsUpdate, "install", err)
				return nil, err
			}
			s.setState(driver.StateStopped, "")
			s.recordAudit(runCtx, actorID, audit.ActionSettingsUpdate, "install", nil)
			return map[string]any{"branch": branch}, nil
		},
	})
}

func (s *Service) Update(ctx context.Context, actorID, branch string, backupFirst bool) (jobs.Job, error) {
	return s.env.Jobs.Submit(ctx, jobs.Request{
		Type:    jobs.TypeUpdate,
		Group:   jobs.GroupServerLifecycle,
		ActorID: actorID,
		Payload: map[string]any{"branch": branch, "backup_first": backupFirst},
		Runner: func(runCtx context.Context, reporter jobs.Reporter) (any, error) {
			wasRunning := s.currentState() == driver.StateRunning
			if wasRunning {
				reporter.Report(2, "更新前停止服务器")
				if err := s.runStop(runCtx, progressOffset(reporter, 2), false, actorID); err != nil {
					return nil, err
				}
			}
			if backupFirst && s.beforeUpdate != nil {
				reporter.Report(20, "更新前创建备份")
				if err := s.beforeUpdate(runCtx, actorID, "更新前自动备份"); err != nil {
					return nil, err
				}
			}
			s.setState(driver.StateUpdating, "")
			reporter.Report(35, "开始更新服务端")
			err := s.env.Driver.Update(runCtx, driver.UpdateParams{Branch: branch, Validate: true}, func(percent int, message string) {
				if percent >= 0 {
					reporter.Report(35+percent*60/100, message)
					return
				}
				reporter.Report(-1, message)
			})
			if err != nil {
				s.setState(driver.StateCrashed, err.Error())
				return nil, err
			}
			s.setState(driver.StateStopped, "")
			if wasRunning {
				reporter.Report(96, "更新完成，重新启动服务器")
				if err := s.runStart(runCtx, progressOffset(reporter, 96)); err != nil {
					return nil, err
				}
			}
			return map[string]any{"branch": branch, "restarted": wasRunning}, nil
		},
	})
}

func (s *Service) Verify(ctx context.Context, actorID string) (jobs.Job, error) {
	return s.env.Jobs.Submit(ctx, jobs.Request{
		Type:    jobs.TypeVerify,
		Group:   jobs.GroupServerLifecycle,
		ActorID: actorID,
		Runner: func(runCtx context.Context, reporter jobs.Reporter) (any, error) {
			return nil, s.env.Driver.Update(runCtx, driver.UpdateParams{Branch: s.env.Config.SteamCMD.Branch, Validate: true}, func(percent int, message string) {
				reporter.Report(percent, message)
			})
		},
	})
}

func (s *Service) runStart(ctx context.Context, reporter jobs.Reporter) error {
	current := s.currentState()
	if current == driver.StateRunning || current == driver.StateStarting {
		return apperr.New(apperr.CodeServerAlreadyRunning, "服务器已在运行")
	}
	if !s.transition(driver.StateStarting) {
		return apperr.Newf(apperr.CodeConflict, "当前状态（%s）无法启动", current)
	}
	installDir := strings.TrimSpace(s.env.Driver.Paths().InstallDir)
	if installDir == "" {
		return apperr.New(apperr.CodeConfigInvalid,
			"服务端安装目录未配置：请在 config.yaml 的 driver.native.installDir 填写游戏安装路径（例如 D:\\7dtd），保存后重启面板")
	}
	if result, err := telnetcfg.Ensure(ctx, s.env, "system", 0); err != nil {
		if !apperr.Is(err, apperr.CodeNotFound) {
			return apperr.Wrap(apperr.CodeConfigInvalid, "自动开启 Telnet 失败，请检查 serverconfig.xml 是否可写", err)
		}
	} else if result.Changed {
		reporter.Report(5, "已在 serverconfig.xml 开启 Telnet（"+result.Addr+"）")
		reporter.Log("Telnet 已写入配置：" + result.Addr + "（" + result.ConfigPath + "）")
	} else {
		reporter.Log("Telnet 已就绪：" + result.Addr)
	}
	reporter.Report(10, "正在启动游戏进程")
	reporter.Log("启动命令目录：" + installDir)
	if err := s.env.Driver.Start(ctx); err != nil {
		s.setState(driver.StateCrashed, err.Error())
		return err
	}
	reporter.Report(30, "等待服务端初始化")
	reporter.Log("等待世界加载完成（以 Telnet 就绪为准）")
	startTimeout := s.env.Config.Health.StartTimeout.Value()
	if startTimeout <= 0 {
		startTimeout = 3 * time.Minute
	}
	deadline := time.Now().Add(startTimeout)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		status, err := s.env.Driver.Inspect(ctx)
		if err != nil {
			return err
		}
		if status.State == driver.StateCrashed {
			s.setState(driver.StateCrashed, status.Reason)
			return apperr.New(apperr.CodeServerNotRunning, "服务端启动后随即退出，请查看日志")
		}
		if s.telnetAlive(ctx) {
			s.applyRunning(status)
			s.ClearRestartPending(ctx)
			reporter.Report(100, "服务器已就绪")
			return nil
		}
		reporter.Report(-1, "等待世界加载完成")
		time.Sleep(time.Second)
	}
	s.setState(driver.StateCrashed, "启动超时")
	return apperr.New(apperr.CodeServerNotRunning, "服务端启动超时，请查看日志")
}

func (s *Service) runStop(ctx context.Context, reporter jobs.Reporter, force bool, actorID string) error {
	current := s.currentState()
	if current == driver.StateStopped || current == driver.StateCrashed {
		return nil
	}
	if !s.transition(driver.StateStopping) {
		return apperr.Newf(apperr.CodeConflict, "当前状态（%s）无法停止", current)
	}
	degraded := false
	if !force {
		if _, err := s.env.Telnet.Send(ctx, "saveworld"); err != nil {
			degraded = true
		} else {
			reporter.Report(25, "已通知游戏保存世界")
			wait := time.Duration(s.env.Config.Backup.SaveWaitSeconds) * time.Second
			if wait <= 0 {
				wait = 20 * time.Second
			}
			sleepWithContext(ctx, wait, reporter, 25, 55, "等待世界写盘")
			reporter.Report(60, "请求关闭服务器")
			if _, err := s.env.Telnet.Send(ctx, "shutdown"); err != nil {
				degraded = true
			}
		}
	}
	timeout := s.env.Config.Health.ShutdownTimeout.Value()
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		status, err := s.env.Driver.Inspect(ctx)
		if err != nil {
			return err
		}
		if status.State == driver.StateStopped {
			s.setState(driver.StateStopped, "")
			s.recordStop(ctx, actorID, degraded, false)
			return nil
		}
		reporter.Report(-1, "等待进程退出")
		time.Sleep(500 * time.Millisecond)
	}
	reporter.Report(80, "优雅停机超时，正在强制结束")
	result, err := s.env.Driver.Stop(ctx, driver.StopOptions{Force: true})
	if err != nil {
		return err
	}
	s.setState(driver.StateStopped, "")
	s.recordStop(ctx, actorID, degraded, result.Forced)
	return nil
}

func (s *Service) recordStop(ctx context.Context, actorID string, degraded, forced bool) {
	s.recordAudit(ctx, actorID, audit.ActionServerStop, "", nil)
	if degraded || forced {
		s.env.Events.Publish(events.Event{Type: "notice", Data: map[string]any{
			"level":   "warn",
			"message": "本次停机未走完整优雅流程，请检查存档是否正常",
		}})
	}
}

func (s *Service) recordAudit(ctx context.Context, actorID, action, target string, cause error) {
	entry := audit.Entry{
		ActorID:    actorID,
		ActorName:  actorID,
		Action:     action,
		TargetType: "server",
		TargetID:   target,
	}
	if cause != nil {
		entry.Result = "fail"
		entry.Detail = map[string]any{"error": cause.Error()}
	}
	_ = s.env.Audit.Record(ctx, entry)
}

func (s *Service) healthLoop(ctx context.Context) {
	interval := s.env.Config.Health.Interval.Value()
	if interval <= 0 {
		interval = 15 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.tickHealth(ctx)
		}
	}
}

func (s *Service) tickHealth(ctx context.Context) {
	status, err := s.env.Driver.Inspect(ctx)
	if err != nil {
		return
	}
	current := s.currentState()
	alive := s.telnetAlive(ctx)
	status.Healthy = alive
	s.mu.Lock()
	s.healthy = alive
	s.mu.Unlock()
	s.applyStatus(status)

	if current == driver.StateRunning && status.State != driver.StateRunning {
		s.handleCrash(ctx, status.Reason)
		return
	}
	if current == driver.StateStarting && status.State == driver.StateCrashed {
		s.handleCrash(ctx, status.Reason)
		return
	}
	if current == driver.StateRunning && !alive {
		s.mu.Lock()
		s.lastReason = "Telnet 探活失败"
		s.mu.Unlock()
	}
	if current == driver.StateRunning && alive {
		s.mu.Lock()
		s.restarts = 0
		s.lastReason = ""
		s.mu.Unlock()
		// 配置的「待重启生效」标记只在重启 job 的成功路径里清除；如果面板中途退出
		// 或服务端在面板外被重启，标记会永久残留。这里按「服务端确实在健康运行」自愈。
		if value, err := s.env.DB.Setting(ctx, pendingRestart); err == nil && value == "1" {
			s.ClearRestartPending(ctx)
		}
	}
}

func (s *Service) handleCrash(ctx context.Context, reason string) {
	s.setState(driver.StateCrashed, reason)
	s.recordAudit(ctx, "system", audit.ActionServerCrash, "", errors.New(reason))
	s.env.Events.Publish(events.Event{Type: "notice", Data: map[string]any{
		"level":   "error",
		"message": "服务器已崩溃：" + reason,
	}})
	if !s.env.Config.Health.AutoRestart {
		return
	}
	s.mu.Lock()
	attempts := s.restarts
	s.mu.Unlock()
	if attempts >= s.env.Config.Health.MaxRestartAttempts {
		return
	}
	backoff := s.env.Config.Health.RestartBackoff.Value()
	if backoff <= 0 {
		backoff = 30 * time.Second
	}
	go s.restartAfter(ctx, backoff)
}

func (s *Service) restartAfter(ctx context.Context, backoff time.Duration) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(backoff):
	}
	current := s.currentState()
	if current != driver.StateCrashed {
		return
	}
	s.mu.Lock()
	s.restarts++
	s.mu.Unlock()
	_, err := s.env.Jobs.Submit(ctx, jobs.Request{
		Type:    jobs.TypeStart,
		Group:   jobs.GroupServerLifecycle,
		ActorID: "system",
		Runner: func(runCtx context.Context, reporter jobs.Reporter) (any, error) {
			return nil, s.runStart(runCtx, reporter)
		},
	})
	if err == nil {
		s.env.Events.Publish(events.Event{Type: "notice", Data: map[string]any{
			"level":   "warn",
			"message": "已在崩溃后自动拉起服务器",
		}})
	}
}

func (s *Service) telnetAlive(ctx context.Context) bool {
	pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return s.env.Telnet.Ping(pingCtx) == nil
}

func (s *Service) metricLoop(ctx context.Context) {
	sample := time.NewTicker(time.Minute)
	cleanup := time.NewTicker(time.Hour)
	defer sample.Stop()
	defer cleanup.Stop()
	s.collectMetric(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-sample.C:
			s.collectMetric(ctx)
		case <-cleanup.C:
			_, _ = s.env.DB.DeleteMetricsBefore(ctx, time.Now().UTC().AddDate(0, 0, -7))
		}
	}
}

func (s *Service) collectMetric(ctx context.Context) {
	metrics, err := s.env.Driver.Metrics(ctx)
	if err != nil {
		return
	}
	_ = s.env.DB.InsertMetric(ctx, storeMetrics(metrics))
}

func (s *Service) logLoop(ctx context.Context) {
	s.backfillChat()
	lines, err := s.env.Driver.StreamLogs(ctx)
	if err != nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case line, ok := <-lines:
			if !ok {
				return
			}
			s.appendLog(line.Line)
		}
	}
}

// backfillChat 在启动时回填日志尾部的聊天记录，避免面板重启后聊天页一片空白。
func (s *Service) backfillChat() {
	path := filepath.Join(s.env.Driver.Paths().LogDir, "server.log")
	file, err := os.Open(path)
	if err != nil {
		return
	}
	defer func() {
		_ = file.Close()
	}()
	info, err := file.Stat()
	if err != nil || info.Size() == 0 {
		return
	}
	offset := info.Size() - chatBackfill
	if offset < 0 {
		offset = 0
	}
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return
	}
	reader := bufio.NewReaderSize(file, 64<<10)
	if offset > 0 {
		// 丢弃被截断的半行
		if _, err := reader.ReadString('\n'); err != nil {
			return
		}
	}
	for {
		line, readErr := reader.ReadString('\n')
		if message, ok := game.ParseChat(strings.TrimRight(line, "\r\n")); ok {
			if ts, ok := game.LineTimestamp(line); ok {
				message.TS = ts.Unix()
			}
			s.appendChat(message)
		}
		if readErr != nil {
			return
		}
	}
}

func (s *Service) appendLog(line string) {
	if strings.TrimSpace(line) == "" {
		return
	}
	s.logMu.Lock()
	s.logSeq++
	entry := LogEntry{Seq: s.logSeq, TS: time.Now().UTC().Unix(), Line: line}
	if len(s.logRing) >= ringCapacity {
		copy(s.logRing, s.logRing[1:])
		s.logRing[len(s.logRing)-1] = entry
	} else {
		s.logRing = append(s.logRing, entry)
	}
	s.logMu.Unlock()
	s.env.Events.Publish(events.Event{Type: "log", Data: entry})
	if message, ok := game.ParseChat(line); ok {
		s.appendChat(message)
	}
}

func (s *Service) appendChat(message game.ChatMessage) {
	s.chatMu.Lock()
	s.chatSeq++
	message.Seq = s.chatSeq
	if message.TS == 0 {
		message.TS = time.Now().UTC().Unix()
	}
	if len(s.chatRing) >= chatCapacity {
		copy(s.chatRing, s.chatRing[1:])
		s.chatRing[len(s.chatRing)-1] = message
	} else {
		s.chatRing = append(s.chatRing, message)
	}
	s.chatMu.Unlock()
	s.env.Events.Publish(events.Event{Type: "chat", Data: message})
}

// ChatHistory 返回最近的聊天记录，按时间正序。
func (s *Service) ChatHistory(limit int) []game.ChatMessage {
	s.chatMu.RLock()
	defer s.chatMu.RUnlock()
	if limit <= 0 || limit > chatCapacity {
		limit = 200
	}
	start := len(s.chatRing) - limit
	if start < 0 {
		start = 0
	}
	result := make([]game.ChatMessage, len(s.chatRing)-start)
	copy(result, s.chatRing[start:])
	return result
}

func (s *Service) RecentLogs(limit int) []LogEntry {
	s.logMu.RLock()
	defer s.logMu.RUnlock()
	if limit <= 0 || limit > ringCapacity {
		limit = 200
	}
	start := len(s.logRing) - limit
	if start < 0 {
		start = 0
	}
	result := make([]LogEntry, len(s.logRing)-start)
	copy(result, s.logRing[start:])
	return result
}

func (s *Service) Console(ctx context.Context, actorID, role, command string) (string, error) {
	if !allowedForRole(role, command) {
		allowed := strings.Join(game.AllowedCommands(role), " / ")
		err := apperr.New(apperr.CodeCommandNotAllowed, "该指令不在允许范围内，面板只接受："+allowed).
			WithDetails(map[string]any{"command": command, "allowed": game.AllowedCommands(role)})
		s.recordAudit(ctx, actorID, audit.ActionConsoleCommand, "", err)
		return "", err
	}
	output, err := s.env.Telnet.Send(ctx, command)
	if err != nil {
		return "", err
	}
	_ = s.env.Audit.Record(ctx, audit.Entry{
		ActorID:    actorID,
		Action:     audit.ActionConsoleCommand,
		TargetType: "console",
		Detail:     map[string]any{"command": command},
	})
	return output, nil
}

// Entities 通过 `le` 拉取当前场景实体列表；只读操作，不写审计。
func (s *Service) Entities(ctx context.Context) ([]game.Entity, int, error) {
	output, err := s.env.Telnet.Send(ctx, "le")
	if err != nil {
		return nil, 0, err
	}
	entities, total := game.ParseListEntities(output)
	return entities, total, nil
}

func (s *Service) Metrics(ctx context.Context) driver.Metrics {
	metrics, err := s.env.Driver.Metrics(ctx)
	if err != nil {
		return driver.Metrics{}
	}
	return metrics
}

func (s *Service) MetricHistory(ctx context.Context, since time.Time) ([]store.MetricSample, error) {
	return s.env.DB.RecentMetrics(ctx, since, 1440)
}

func (s *Service) StopSync(ctx context.Context, actorID string, force bool) error {
	return s.runStop(ctx, silentReporter{}, force, actorID)
}

func (s *Service) StartSync(ctx context.Context) error {
	return s.runStart(ctx, silentReporter{})
}

func (s *Service) currentState() driver.State {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state
}

func (s *Service) transition(target driver.State) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == target {
		return true
	}
	if s.state != driver.StateUnknown && !s.state.CanTransitionTo(target) {
		return false
	}
	s.state = target
	return true
}

func (s *Service) setState(state driver.State, reason string) {
	s.mu.Lock()
	if s.state == driver.StateUnknown || s.state.CanTransitionTo(state) || s.state == state {
		s.state = state
	}
	s.lastReason = reason
	s.mu.Unlock()
	s.env.Events.Publish(events.Event{Type: "server.state", Data: map[string]any{
		"state":  state,
		"reason": reason,
		"at":     time.Now().UTC().Unix(),
	}})
}

func (s *Service) applyStatus(status driver.Status) {
	s.mu.Lock()
	if status.State == driver.StateStopped || status.State == driver.StateCrashed {
		if s.state == driver.StateStopped || s.state == driver.StateCrashed || s.state == driver.StateUnknown {
			s.state = status.State
		}
	} else if s.state == driver.StateUnknown {
		s.state = status.State
	}
	s.status = status
	if status.State == driver.StateRunning {
		s.lastReason = ""
	} else if status.Reason != "" {
		s.lastReason = status.Reason
	}
	s.mu.Unlock()
}

func (s *Service) applyRunning(status driver.Status) {
	s.mu.Lock()
	s.state = driver.StateRunning
	s.status = status
	s.healthy = true
	s.lastReason = ""
	s.mu.Unlock()
	s.env.Events.Publish(events.Event{Type: "server.state", Data: map[string]any{
		"state": driver.StateRunning,
		"at":    time.Now().UTC().Unix(),
	}})
}

func sleepWithContext(ctx context.Context, duration time.Duration, reporter jobs.Reporter, from, to int, message string) {
	total := int(duration / time.Second)
	if total <= 0 {
		total = 1
	}
	for i := 0; i < total; i++ {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
		if reporter != nil {
			reporter.Report(from+(to-from)*(i+1)/total, message)
		}
	}
}

func progressOffset(reporter jobs.Reporter, offset int) jobs.Reporter {
	return reporterFunc(func(percent int, message string) {
		if percent < 0 {
			reporter.Report(percent, message)
			return
		}
		scaled := offset + percent*(100-offset)/100
		if scaled > 100 {
			scaled = 100
		}
		reporter.Report(scaled, message)
	})
}

type silentReporter struct{}

func (silentReporter) Report(int, string) {}

func (silentReporter) Log(string) {}

type reporterFunc func(percent int, message string)

func (f reporterFunc) Report(percent int, message string) {
	f(percent, message)
}

func (f reporterFunc) Log(string) {}
