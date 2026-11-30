package settings

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/audit"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/config"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/driver/native"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/game"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/platform"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/env"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/steamcmd"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/store"
)

const sampleConfig = `<?xml version="1.0" encoding="UTF-8"?>
<ServerSettings>
	<property name="ServerPort" value="26900"/>
	<property name="TelnetEnabled" value="false"/>
	<property name="TelnetPort" value="8081"/>
	<property name="TelnetPassword" value=""/>
</ServerSettings>
`

func newSettingsFixture(t *testing.T) (*Service, *env.Env, string) {
	t.Helper()
	root := t.TempDir()
	installDir := filepath.Join(root, "game")
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		t.Fatalf("创建安装目录失败: %v", err)
	}
	configPath := filepath.Join(installDir, "serverconfig.xml")
	if err := os.WriteFile(configPath, []byte(sampleConfig), 0o644); err != nil {
		t.Fatalf("写入配置失败: %v", err)
	}
	cfg := config.Defaults()
	cfg.DataDir = root
	cfg.Driver.Native.InstallDir = installDir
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
	driver := native.New(native.Options{
		DataDir:    root,
		InstallDir: installDir,
		LogDir:     filepath.Join(root, "logs"),
		RunDir:     filepath.Join(root, "run"),
	})
	environment := &env.Env{
		Config:    &cfg,
		DB:        db,
		Audit:     audit.NewRecorder(db, nil),
		Driver:    driver,
		Telnet:    game.NewClient("127.0.0.1:8081", "", time.Second, time.Second),
		Platform:  platform.Current(),
		DataDir:   root,
		LogDir:    filepath.Join(root, "logs"),
		BackupDir: filepath.Join(root, "backups"),
	}
	return New(environment), environment, configPath
}

func TestEnableTelnet_WhenDisabled_ExpectConfigAndRuntimeUpdated(t *testing.T) {
	service, environment, configPath := newSettingsFixture(t)
	result, err := service.EnableTelnet(context.Background(), "tester", 0)
	if err != nil {
		t.Fatalf("开启 Telnet 失败: %v", err)
	}
	if !result.Enabled || result.Port != 8081 {
		t.Fatalf("应启用 8081 端口，实际 %+v", result)
	}
	if !result.Generated || !result.PasswordSet {
		t.Fatalf("空密码时应生成新密码，实际 %+v", result)
	}
	if !result.NeedsRestart {
		t.Fatal("配置发生变更时应提示重启")
	}
	raw, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("读取配置失败: %v", err)
	}
	content := string(raw)
	for _, expected := range []string{`<property name="TelnetEnabled" value="true"`, `value="8081"`} {
		if !strings.Contains(content, expected) {
			t.Fatalf("配置文件应包含 %s，实际:\n%s", expected, content)
		}
	}
	addr := environment.Config.Telnet.Addr
	if addr != "127.0.0.1:8081" {
		t.Fatalf("运行期地址应为 127.0.0.1:8081，实际 %s", addr)
	}
	if environment.Telnet.Addr() != addr {
		t.Fatalf("Telnet 客户端未重配，实际 %s", environment.Telnet.Addr())
	}
	if len(environment.Config.Telnet.Password) < 8 {
		t.Fatalf("应生成至少 8 位密码，实际 %q", environment.Config.Telnet.Password)
	}
}

func TestEnableTelnet_WhenPasswordExists_ExpectReused(t *testing.T) {
	service, environment, configPath := newSettingsFixture(t)
	replaced := strings.Replace(sampleConfig, `name="TelnetPassword" value=""`, `name="TelnetPassword" value="ExistingPass2026"`, 1)
	if err := os.WriteFile(configPath, []byte(replaced), 0o644); err != nil {
		t.Fatalf("写入配置失败: %v", err)
	}
	result, err := service.EnableTelnet(context.Background(), "tester", 0)
	if err != nil {
		t.Fatalf("开启 Telnet 失败: %v", err)
	}
	if result.Generated {
		t.Fatal("已有密码时不应重新生成")
	}
	if environment.Config.Telnet.Password != "ExistingPass2026" {
		t.Fatalf("应复用已有密码，实际 %q", environment.Config.Telnet.Password)
	}
}

func TestEnableTelnet_WhenCustomPort_ExpectApplied(t *testing.T) {
	service, environment, _ := newSettingsFixture(t)
	result, err := service.EnableTelnet(context.Background(), "tester", 8099)
	if err != nil {
		t.Fatalf("开启 Telnet 失败: %v", err)
	}
	if result.Port != 8099 || environment.Config.Telnet.Addr != "127.0.0.1:8099" {
		t.Fatalf("应使用自定义端口，实际 %+v", result)
	}
}

func TestEnableTelnet_WhenPortInvalid_ExpectError(t *testing.T) {
	service, _, _ := newSettingsFixture(t)
	if _, err := service.EnableTelnet(context.Background(), "tester", 70000); err == nil {
		t.Fatal("非法端口应被拒绝")
	}
}

func TestEnableTelnet_WhenConfigMissing_ExpectNotFound(t *testing.T) {
	service, _, configPath := newSettingsFixture(t)
	if err := os.Remove(configPath); err != nil {
		t.Fatalf("删除配置失败: %v", err)
	}
	_, err := service.EnableTelnet(context.Background(), "tester", 0)
	if err == nil {
		t.Fatal("缺少配置文件时应报错")
	}
	if !strings.Contains(err.Error(), "serverconfig.xml") {
		t.Fatalf("错误应提示缺少 serverconfig.xml，实际 %v", err)
	}
}

func TestInstallSteamCMD_WhenAlreadyInstalled_ExpectSkipped(t *testing.T) {
	service, environment, _ := newSettingsFixture(t)
	managed := filepath.Join(environment.DataDir, "steamcmd")
	if err := os.MkdirAll(managed, 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	target := filepath.Join(managed, steamcmd.ExecutableName())
	if err := os.WriteFile(target, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}
	result, err := service.InstallSteamCMD(context.Background(), "tester", false)
	if err != nil {
		t.Fatalf("已安装时不应报错: %v", err)
	}
	if !result.Installed || !result.Skipped {
		t.Fatalf("应跳过安装，实际 %+v", result)
	}
	if result.JobID != "" || result.Accepted {
		t.Fatalf("跳过时不应创建任务，实际 %+v", result)
	}
	if result.Path != target {
		t.Fatalf("应返回已存在路径 %s，实际 %s", target, result.Path)
	}
}
