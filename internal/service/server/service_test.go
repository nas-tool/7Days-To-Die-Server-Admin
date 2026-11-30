package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/audit"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/config"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/driver"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/events"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/game"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/platform"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/env"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/store"
)

const startConfig = `<?xml version="1.0" encoding="UTF-8"?>
<ServerSettings>
	<property name="ServerPort" value="26900"/>
	<property name="TelnetEnabled" value="false"/>
	<property name="TelnetPort" value="8081"/>
	<property name="TelnetPassword" value=""/>
</ServerSettings>
`

type stubDriver struct {
	driver.Driver
	paths driver.Paths
}

func (s *stubDriver) Kind() string                      { return "native" }
func (s *stubDriver) Paths() driver.Paths               { return s.paths }
func (s *stubDriver) Capabilities() driver.Capabilities { return driver.Capabilities{} }
func (s *stubDriver) Start(context.Context) error       { return nil }
func (s *stubDriver) Inspect(context.Context) (driver.Status, error) {
	return driver.Status{State: driver.StateRunning}, nil
}
func (s *stubDriver) Metrics(context.Context) (driver.Metrics, error) { return driver.Metrics{}, nil }

type discardReporter struct{}

func (discardReporter) Report(int, string) {}

func (discardReporter) Log(string) {}

func TestRunStart_WhenTelnetDisabled_ExpectConfigEnabledBeforeLaunch(t *testing.T) {
	root := t.TempDir()
	gameDir := filepath.Join(root, "game")
	if err := os.MkdirAll(gameDir, 0o755); err != nil {
		t.Fatalf("创建安装目录失败: %v", err)
	}
	configPath := filepath.Join(gameDir, "serverconfig.xml")
	if err := os.WriteFile(configPath, []byte(startConfig), 0o644); err != nil {
		t.Fatalf("写入配置失败: %v", err)
	}
	cfg := config.Defaults()
	cfg.DataDir = root
	cfg.Health.StartTimeout = config.Duration(2 * time.Second)
	db, err := store.Open(context.Background(), filepath.Join(root, "panel.db"))
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Close()
	})
	if err := db.Migrate(context.Background()); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	environment := &env.Env{
		Config:    &cfg,
		DB:        db,
		Audit:     audit.NewRecorder(db, nil),
		Events:    events.NewBus(),
		Driver:    &stubDriver{paths: driver.Paths{InstallDir: gameDir, ConfigFile: configPath}},
		Telnet:    game.NewClient("127.0.0.1:1", "", 100*time.Millisecond, 100*time.Millisecond),
		Platform:  platform.Current(),
		DataDir:   root,
		LogDir:    filepath.Join(root, "logs"),
		BackupDir: filepath.Join(root, "backups"),
	}
	service := New(environment)
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	err = service.runStart(ctx, discardReporter{})
	if err == nil {
		t.Fatal("Telnet 不可达时应启动失败")
	}
	raw, readErr := os.ReadFile(configPath)
	if readErr != nil {
		t.Fatalf("读取配置失败: %v", readErr)
	}
	if !strings.Contains(string(raw), `<property name="TelnetEnabled" value="true"`) {
		t.Fatalf("启动前应自动开启 Telnet，实际:\n%s", raw)
	}
	if !strings.Contains(string(raw), `<property name="TelnetPassword" value="`) {
		t.Fatalf("应写入 Telnet 密码:\n%s", raw)
	}
	if environment.Config.Telnet.Addr != "127.0.0.1:8081" {
		t.Fatalf("运行期 Telnet 地址应更新，实际 %s", environment.Config.Telnet.Addr)
	}
}

func TestRunStart_WhenInstallDirEmpty_ExpectConfigInvalidBeforeProgress(t *testing.T) {
	root := t.TempDir()
	cfg := config.Defaults()
	cfg.DataDir = root
	db, err := store.Open(context.Background(), filepath.Join(root, "panel.db"))
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Close()
	})
	if err := db.Migrate(context.Background()); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	environment := &env.Env{
		Config:    &cfg,
		DB:        db,
		Audit:     audit.NewRecorder(db, nil),
		Events:    events.NewBus(),
		Driver:    &stubDriver{paths: driver.Paths{}},
		Telnet:    game.NewClient("127.0.0.1:1", "", 100*time.Millisecond, 100*time.Millisecond),
		Platform:  platform.Current(),
		DataDir:   root,
		LogDir:    filepath.Join(root, "logs"),
		BackupDir: filepath.Join(root, "backups"),
	}
	service := New(environment)
	recorder := &progressRecorder{}
	err = service.runStart(context.Background(), recorder)
	if err == nil {
		t.Fatal("安装目录为空时应启动失败")
	}
	if apperr.Code(err) != apperr.CodeConfigInvalid {
		t.Fatalf("应返回 CONFIG_INVALID，实际 %s", apperr.Code(err))
	}
	if recorder.maxPercent != 0 {
		t.Fatalf("失败前不应推进进度，实际 %d", recorder.maxPercent)
	}
}

type progressRecorder struct {
	maxPercent int
}

func (r *progressRecorder) Report(percent int, _ string) {
	if percent > r.maxPercent {
		r.maxPercent = percent
	}
}

func (r *progressRecorder) Log(string) {}

func newCrashFixture(t *testing.T) *Service {
	t.Helper()
	root := t.TempDir()
	gameDir := filepath.Join(root, "game")
	if err := os.MkdirAll(gameDir, 0o755); err != nil {
		t.Fatalf("创建安装目录失败: %v", err)
	}
	configPath := filepath.Join(gameDir, "serverconfig.xml")
	if err := os.WriteFile(configPath, []byte(startConfig), 0o644); err != nil {
		t.Fatalf("写入配置失败: %v", err)
	}
	cfg := config.Defaults()
	cfg.DataDir = root
	cfg.Health.StartTimeout = config.Duration(time.Second)
	db, err := store.Open(context.Background(), filepath.Join(root, "panel.db"))
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Close()
	})
	if err := db.Migrate(context.Background()); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	environment := &env.Env{
		Config:    &cfg,
		DB:        db,
		Audit:     audit.NewRecorder(db, nil),
		Events:    events.NewBus(),
		Driver:    &stubDriver{paths: driver.Paths{InstallDir: gameDir, ConfigFile: configPath}},
		Telnet:    game.NewClient("127.0.0.1:1", "", 100*time.Millisecond, 100*time.Millisecond),
		Platform:  platform.Current(),
		DataDir:   root,
		LogDir:    filepath.Join(root, "logs"),
		BackupDir: filepath.Join(root, "backups"),
	}
	return New(environment)
}

func TestRunStop_WhenCrashed_ExpectNoop(t *testing.T) {
	service := newCrashFixture(t)
	service.setState(driver.StateCrashed, "进程已退出")
	if err := service.runStop(context.Background(), discardReporter{}, false, "tester"); err != nil {
		t.Fatalf("崩溃状态应视为已停止，重启流程不能卡在停止阶段，实际报错: %v", err)
	}
}

func TestRunStart_WhenCrashed_ExpectTransitionAllowed(t *testing.T) {
	service := newCrashFixture(t)
	service.setState(driver.StateCrashed, "进程已退出")
	if !service.transition(driver.StateStarting) {
		t.Fatal("崩溃状态应允许直接启动")
	}
}
