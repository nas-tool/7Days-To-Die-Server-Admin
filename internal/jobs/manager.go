package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/events"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/store"
)

const (
	StatePending     = "pending"
	StateRunning     = "running"
	StateSucceeded   = "succeeded"
	StateFailed      = "failed"
	StateCanceled    = "canceled"
	StateInterrupted = "interrupted"

	TypeInstall     = "install"
	TypeUpdate      = "update"
	TypeStart       = "start"
	TypeStop        = "stop"
	TypeRestart     = "restart"
	TypeBackup      = "backup"
	TypeRestore     = "restore"
	TypeModUpload   = "mod_upload"
	TypeModPull     = "mod_pull"
	TypeSteamCmd    = "steamcmd_install"
	TypeVerify      = "verify"
	TypePanelUpdate = "panel_update"
)

const (
	maxJobLogLines     = 500
	listJobLogLines    = 50
	streamJobLogLines  = 120
	maxJobLogEntries   = 200
	logPublishInterval = 300 * time.Millisecond
)

const (
	GroupServerLifecycle = "server-lifecycle"
	GroupArchive         = "archive"
	GroupMods            = "mods"
	GroupPanel           = "panel"
)

type JobLog struct {
	TS   int64  `json:"ts"`
	Line string `json:"line"`
}

type Job struct {
	ID           string     `json:"id"`
	Type         string     `json:"type"`
	State        string     `json:"state"`
	Progress     int        `json:"progress"`
	Message      string     `json:"message"`
	Payload      any        `json:"payload,omitempty"`
	Result       any        `json:"result,omitempty"`
	ErrorCode    string     `json:"error_code,omitempty"`
	ErrorMessage string     `json:"error_message,omitempty"`
	ActorID      string     `json:"actor_id,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	StartedAt    *time.Time `json:"started_at,omitempty"`
	EndedAt      *time.Time `json:"ended_at,omitempty"`
	Logs         []JobLog   `json:"logs,omitempty"`
}

type Reporter interface {
	Report(percent int, message string)
	Log(line string)
}

type Runner func(ctx context.Context, reporter Reporter) (any, error)

type Request struct {
	Type    string
	Group   string
	ActorID string
	Payload any
	Runner  Runner
}

type Manager struct {
	db     *store.DB
	bus    *events.Bus
	clock  func() time.Time
	mu     sync.Mutex
	active map[string]string
	cancel map[string]context.CancelFunc
	queue  chan task
	wg     sync.WaitGroup
	logMu  sync.Mutex
	logs   map[string][]JobLog
}

type task struct {
	job    Job
	group  string
	runner Runner
}

func NewManager(db *store.DB, bus *events.Bus, workers int) *Manager {
	if workers <= 0 {
		workers = 2
	}
	manager := &Manager{
		db:     db,
		bus:    bus,
		clock:  time.Now,
		active: make(map[string]string),
		cancel: make(map[string]context.CancelFunc),
		queue:  make(chan task, 64),
		logs:   make(map[string][]JobLog),
	}
	for i := 0; i < workers; i++ {
		manager.wg.Add(1)
		go manager.worker()
	}
	return manager
}

func (m *Manager) Recover(ctx context.Context) (int64, error) {
	affected, err := m.db.InterruptActiveJobs(ctx, m.clock().UTC())
	if err != nil {
		return 0, err
	}
	m.mu.Lock()
	m.active = make(map[string]string)
	m.cancel = make(map[string]context.CancelFunc)
	m.mu.Unlock()
	return affected, nil
}

func (m *Manager) Submit(ctx context.Context, request Request) (Job, error) {
	if request.Runner == nil {
		return Job{}, apperr.New(apperr.CodeInternal, "任务缺少执行体")
	}
	m.mu.Lock()
	if request.Group != "" {
		if existing, busy := m.active[request.Group]; busy {
			m.mu.Unlock()
			return Job{}, apperr.New(apperr.CodeJobConflict, "已有同类操作正在进行").
				WithDetails(map[string]any{"job_id": existing})
		}
		m.active[request.Group] = ""
	}
	now := m.clock().UTC()
	job := Job{
		ID:        store.NewID(),
		Type:      request.Type,
		State:     StatePending,
		Progress:  0,
		Message:   "排队中",
		Payload:   request.Payload,
		ActorID:   request.ActorID,
		CreatedAt: now,
	}
	m.mu.Unlock()

	payload := "{}"
	if request.Payload != nil {
		raw, err := json.Marshal(request.Payload)
		if err != nil {
			m.releaseGroup(request.Group)
			return Job{}, apperr.Wrap(apperr.CodeInternal, "序列化任务参数失败", err)
		}
		payload = string(raw)
	}
	if err := m.db.CreateJob(ctx, store.Job{
		ID:        job.ID,
		Type:      job.Type,
		State:     StatePending,
		Progress:  0,
		Message:   job.Message,
		Payload:   payload,
		Result:    "{}",
		ActorID:   job.ActorID,
		CreatedAt: now,
	}); err != nil {
		m.releaseGroup(request.Group)
		return Job{}, err
	}
	if request.Group != "" {
		m.mu.Lock()
		m.active[request.Group] = job.ID
		m.mu.Unlock()
	}
	m.publish(job)
	m.queue <- task{job: job, group: request.Group, runner: request.Runner}
	return job, nil
}

func (m *Manager) Cancel(id string) error {
	m.mu.Lock()
	cancel, ok := m.cancel[id]
	m.mu.Unlock()
	if !ok {
		job, err := m.Get(context.Background(), id)
		if err != nil {
			return err
		}
		if job.State == StateSucceeded || job.State == StateFailed || job.State == StateCanceled {
			return apperr.New(apperr.CodeConflict, "任务已结束，无法取消")
		}
		return apperr.New(apperr.CodeConflict, "任务尚未开始执行，无法取消")
	}
	cancel()
	m.pruneLogs()
	return nil
}

func (m *Manager) Get(ctx context.Context, id string) (Job, error) {
	record, err := m.db.JobByID(ctx, id)
	if err != nil {
		return Job{}, err
	}
	job := toJob(record)
	job.Logs = m.logTail(id, maxJobLogLines)
	return job, nil
}

func (m *Manager) List(ctx context.Context, state string, limit int) ([]Job, error) {
	records, err := m.db.ListJobs(ctx, state, limit)
	if err != nil {
		return nil, err
	}
	result := make([]Job, 0, len(records))
	for _, record := range records {
		job := toJob(record)
		job.Logs = m.logTail(record.ID, listJobLogLines)
		result = append(result, job)
	}
	return result, nil
}

func (m *Manager) ClearFailed(ctx context.Context) (int64, error) {
	affected, err := m.db.DeleteJobsByState(ctx, []string{StateFailed, StateInterrupted})
	if err != nil {
		return 0, err
	}
	m.pruneLogs()
	return affected, nil
}

func (m *Manager) worker() {
	defer m.wg.Done()
	for item := range m.queue {
		m.run(item)
	}
}

func (m *Manager) run(item task) {
	ctx, cancel := context.WithCancel(context.Background())
	m.mu.Lock()
	m.cancel[item.job.ID] = cancel
	m.mu.Unlock()

	startedAt := m.clock().UTC()
	m.updateState(item.job, StateRunning, 0, "开始执行", startedAt, nil, "", "")

	runningJob := item.job
	runningJob.State = StateRunning
	runningJob.Message = "开始执行"
	reporter := &dbReporter{manager: m, job: runningJob, startedAt: &startedAt, lastWrite: time.Now(), lastPercent: -2}
	result, err := m.safeRun(ctx, item.runner, reporter)
	endedAt := m.clock().UTC()
	cancel()
	m.mu.Lock()
	delete(m.cancel, item.job.ID)
	m.mu.Unlock()
	m.releaseGroup(item.group)

	if err != nil {
		code := apperr.Code(err)
		if errors.Is(err, context.Canceled) {
			m.updateState(item.job, StateCanceled, reporter.percent, "已取消", startedAt, &endedAt, code, "任务已取消")
			return
		}
		if code == apperr.CodeInternal && err.Error() == "" {
			code = "INTERNAL"
		}
		m.updateState(item.job, StateFailed, reporter.percent, "执行失败", startedAt, &endedAt, code, apperr.Detail(err))
		return
	}
	m.updateStateWithResult(item.job, result, startedAt, &endedAt)
}

func (m *Manager) safeRun(ctx context.Context, runner Runner, reporter Reporter) (result any, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = apperr.Newf(apperr.CodeInternal, "任务执行发生异常：%v", recovered)
		}
	}()
	return runner(ctx, reporter)
}

func (m *Manager) updateState(job Job, state string, progress int, message string, startedAt time.Time, endedAt *time.Time, errorCode, errorMessage string) {
	m.persist(job, state, progress, message, "{}", startedAt, endedAt, errorCode, errorMessage)
}

func (m *Manager) updateStateWithResult(job Job, result any, startedAt time.Time, endedAt *time.Time) {
	encoded := "{}"
	if result != nil {
		if raw, err := json.Marshal(result); err == nil {
			encoded = string(raw)
		}
	}
	m.persist(job, StateSucceeded, 100, "已完成", encoded, startedAt, endedAt, "", "")
}

func (m *Manager) persist(job Job, state string, progress int, message, result string, startedAt time.Time, endedAt *time.Time, errorCode, errorMessage string) {
	record := store.Job{
		ID:           job.ID,
		Type:         job.Type,
		State:        state,
		Progress:     progress,
		Message:      message,
		Payload:      "{}",
		Result:       result,
		ErrorCode:    errorCode,
		ErrorMessage: errorMessage,
		ActorID:      job.ActorID,
		CreatedAt:    job.CreatedAt,
		StartedAt:    &startedAt,
		EndedAt:      endedAt,
	}
	if err := m.db.UpdateJob(context.Background(), record); err != nil {
		return
	}
	current := job
	current.State = state
	current.Progress = progress
	current.Message = message
	current.StartedAt = &startedAt
	current.EndedAt = endedAt
	current.ErrorCode = errorCode
	current.ErrorMessage = errorMessage
	if result != "{}" {
		var decoded any
		if err := json.Unmarshal([]byte(result), &decoded); err == nil {
			current.Result = decoded
		}
	}
	m.publish(current)
}

func (m *Manager) releaseGroup(group string) {
	if group == "" {
		return
	}
	m.mu.Lock()
	delete(m.active, group)
	m.mu.Unlock()
}

func (m *Manager) publish(job Job) {
	if m.bus == nil {
		return
	}
	job.Logs = m.logTail(job.ID, streamJobLogLines)
	m.bus.Publish(events.Event{Type: "job", Data: job})
}

func (m *Manager) appendLog(jobID, line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	if len(line) > 400 {
		line = line[:400] + "…"
	}
	m.logMu.Lock()
	entries := append(m.logs[jobID], JobLog{TS: m.clock().UTC().Unix(), Line: line})
	if len(entries) > maxJobLogLines {
		entries = entries[len(entries)-maxJobLogLines:]
	}
	m.logs[jobID] = entries
	m.logMu.Unlock()
}

func (m *Manager) logTail(jobID string, limit int) []JobLog {
	m.logMu.Lock()
	entries := m.logs[jobID]
	m.logMu.Unlock()
	if len(entries) == 0 {
		return nil
	}
	if limit > 0 && len(entries) > limit {
		entries = entries[len(entries)-limit:]
	}
	result := make([]JobLog, len(entries))
	copy(result, entries)
	return result
}

func (m *Manager) pruneLogs() {
	m.logMu.Lock()
	defer m.logMu.Unlock()
	if len(m.logs) <= maxJobLogEntries {
		return
	}
	for key := range m.logs {
		if len(m.logs) <= maxJobLogEntries/2 {
			break
		}
		delete(m.logs, key)
	}
}

func toJob(record store.Job) Job {
	job := Job{
		ID:           record.ID,
		Type:         record.Type,
		State:        record.State,
		Progress:     record.Progress,
		Message:      record.Message,
		ErrorCode:    record.ErrorCode,
		ErrorMessage: record.ErrorMessage,
		ActorID:      record.ActorID,
		CreatedAt:    record.CreatedAt,
		StartedAt:    record.StartedAt,
		EndedAt:      record.EndedAt,
	}
	if record.Payload != "" && record.Payload != "{}" {
		var payload any
		if err := json.Unmarshal([]byte(record.Payload), &payload); err == nil {
			job.Payload = payload
		}
	}
	if record.Result != "" && record.Result != "{}" {
		var result any
		if err := json.Unmarshal([]byte(record.Result), &result); err == nil {
			job.Result = result
		}
	}
	return job
}

type dbReporter struct {
	manager     *Manager
	job         Job
	startedAt   *time.Time
	mu          sync.Mutex
	percent     int
	lastWrite   time.Time
	lastPercent int
	lastLogAt   time.Time
}

func (r *dbReporter) Report(percent int, message string) {
	r.mu.Lock()
	if percent >= 0 {
		r.percent = percent
	}
	current := r.job
	current.State = StateRunning
	current.Progress = r.percent
	current.Message = message
	shouldWrite := time.Since(r.lastWrite) > time.Second || percent < 0 || abs(percent-r.lastPercent) >= 5
	if shouldWrite {
		r.lastWrite = time.Now()
		r.lastPercent = percent
	}
	r.mu.Unlock()
	if r.manager.bus != nil {
		r.manager.bus.Publish(events.Event{Type: "job", Data: current})
	}
	if !shouldWrite {
		return
	}
	record := store.Job{
		ID:        current.ID,
		Type:      current.Type,
		State:     StateRunning,
		Progress:  current.Progress,
		Message:   message,
		Payload:   "{}",
		Result:    "{}",
		ActorID:   current.ActorID,
		CreatedAt: current.CreatedAt,
		StartedAt: r.startedAt,
	}
	_ = r.manager.db.UpdateJob(context.Background(), record)
}

func (r *dbReporter) Log(line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	r.manager.appendLog(r.job.ID, line)
	now := time.Now()
	r.mu.Lock()
	current := r.job
	current.State = StateRunning
	current.Progress = r.percent
	shouldPublish := now.Sub(r.lastLogAt) >= logPublishInterval
	if shouldPublish {
		r.lastLogAt = now
	}
	r.mu.Unlock()
	if shouldPublish {
		r.manager.publish(current)
	}
}

func abs(value int) int {
	if value < 0 {
		return -value
	}
	return value
}
