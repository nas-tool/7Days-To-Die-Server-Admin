package telnetcfg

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

func newFixture(t *testing.T) (*env.Env, string) {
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
	return &env.Env{
		Config:    &cfg,
		DB:        db,
		Audit:     audit.NewRecorder(db, nil),
		Driver:    driver,
		Telnet:    game.NewClient("127.0.0.1:8081", "", time.Second, time.Second),
		Platform:  platform.Current(),
		DataDir:   root,
		LogDir:    filepath.Join(root, "logs"),
		BackupDir: filepath.Join(root, "backups"),
	}, configPath
}

func TestEnsure_WhenDisabled_ExpectEnabledAndRuntimeUpdated(t *testing.T) {
	environment, configPath := newFixture(t)
	result, err := Ensure(context.Background(), environment, "system", 0)
	if err != nil {
		t.Fatalf("开启 Telnet 失败: %v", err)
	}
	if !result.Changed || !result.Enabled || result.Port != 8081 {
		t.Fatalf("应启用 8081 且标记变更，实际 %+v", result)
	}
	raw, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("读取配置失败: %v", err)
	}
	if !strings.Contains(string(raw), `<property name="TelnetEnabled" value="true"`) {
		t.Fatalf("配置应写入 TelnetEnabled=true:\n%s", raw)
	}
	if environment.Config.Telnet.Addr != "127.0.0.1:8081" {
		t.Fatalf("运行期地址应更新，实际 %s", environment.Config.Telnet.Addr)
	}
	if environment.Telnet.Addr() != "127.0.0.1:8081" {
		t.Fatalf("Telnet 客户端未重配，实际 %s", environment.Telnet.Addr())
	}
}

func TestEnsure_WhenAlreadyEnabled_ExpectNoChange(t *testing.T) {
	environment, configPath := newFixture(t)
	if _, err := Ensure(context.Background(), environment, "system", 0); err != nil {
		t.Fatalf("首次开启失败: %v", err)
	}
	first, err := os.Stat(configPath)
	if err != nil {
		t.Fatalf("读取配置状态失败: %v", err)
	}
	result, err := Ensure(context.Background(), environment, "system", 0)
	if err != nil {
		t.Fatalf("二次调用失败: %v", err)
	}
	if result.Changed {
		t.Fatalf("已开启时不应再次写入，实际 %+v", result)
	}
	second, err := os.Stat(configPath)
	if err != nil {
		t.Fatalf("读取配置状态失败: %v", err)
	}
	if !second.ModTime().Equal(first.ModTime()) {
		t.Fatal("配置文件不应被重复改写")
	}
}

func TestEnsure_WhenPasswordPresent_ExpectReused(t *testing.T) {
	environment, configPath := newFixture(t)
	replaced := strings.Replace(sampleConfig, `name="TelnetPassword" value=""`, `name="TelnetPassword" value="ExistingPass2026"`, 1)
	if err := os.WriteFile(configPath, []byte(replaced), 0o644); err != nil {
		t.Fatalf("写入配置失败: %v", err)
	}
	result, err := Ensure(context.Background(), environment, "system", 0)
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

func TestEnsure_WhenCustomPort_ExpectApplied(t *testing.T) {
	environment, _ := newFixture(t)
	result, err := Ensure(context.Background(), environment, "system", 8099)
	if err != nil {
		t.Fatalf("开启 Telnet 失败: %v", err)
	}
	if result.Port != 8099 || result.Addr != "127.0.0.1:8099" {
		t.Fatalf("应使用自定义端口，实际 %+v", result)
	}
}

func TestEnsure_WhenConfigMissing_ExpectNotFound(t *testing.T) {
	environment, configPath := newFixture(t)
	if err := os.Remove(configPath); err != nil {
		t.Fatalf("删除配置失败: %v", err)
	}
	if _, err := Ensure(context.Background(), environment, "system", 0); err == nil {
		t.Fatal("缺少配置文件时应返回错误")
	} else if !strings.Contains(err.Error(), "serverconfig.xml") {
		t.Fatalf("错误应提示缺少 serverconfig.xml，实际 %v", err)
	}
}
