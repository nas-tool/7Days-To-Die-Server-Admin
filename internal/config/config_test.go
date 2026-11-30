package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
)

func emptyLookup(string) (string, bool) {
	return "", false
}

func mapLookup(values map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		value, ok := values[key]
		return value, ok
	}
}

func TestLoad_WhenNoFile_ExpectDefaults(t *testing.T) {
	cfg, err := load("", emptyLookup)
	if err != nil {
		t.Fatalf("加载默认配置失败: %v", err)
	}
	if cfg.Listen != "127.0.0.1:7777" {
		t.Fatalf("监听地址应为 127.0.0.1:7777，实际 %s", cfg.Listen)
	}
	if cfg.Driver.Kind != "native" {
		t.Fatalf("驱动应为 native，实际 %s", cfg.Driver.Kind)
	}
	if cfg.Session.CookieName != "sid" {
		t.Fatalf("Cookie 名应为 sid，实际 %s", cfg.Session.CookieName)
	}
	if cfg.SteamCMD.AppID != "294420" {
		t.Fatalf("AppID 应为 294420，实际 %s", cfg.SteamCMD.AppID)
	}
}

func TestLoad_WhenYamlProvided_ExpectFileValues(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := []byte("listen: 0.0.0.0:9000\ndataDir: " + dir + "\nhealth:\n  interval: 30s\n")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatalf("写入测试配置失败: %v", err)
	}
	cfg, err := load(path, emptyLookup)
	if err != nil {
		t.Fatalf("加载配置失败: %v", err)
	}
	if cfg.Listen != "0.0.0.0:9000" {
		t.Fatalf("监听地址应被文件覆盖，实际 %s", cfg.Listen)
	}
	if cfg.Health.Interval.Value().Seconds() != 30 {
		t.Fatalf("健康检查间隔应为 30s，实际 %s", cfg.Health.Interval.Value())
	}
	if cfg.SteamCMD.AppID != "294420" {
		t.Fatalf("未覆盖的字段应保留默认值，实际 %s", cfg.SteamCMD.AppID)
	}
}

func TestLoad_WhenEnvProvided_ExpectEnvWins(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("listen: 0.0.0.0:9000\n"), 0o600); err != nil {
		t.Fatalf("写入测试配置失败: %v", err)
	}
	cfg, err := load(path, mapLookup(map[string]string{
		"SEVEN_DAYS_ADMIN_LISTEN":      "127.0.0.1:9999",
		"SEVEN_DAYS_ADMIN_DATA_DIR":    dir,
		"SEVEN_DAYS_ADMIN_BACKUP_KEEP": "3",
	}))
	if err != nil {
		t.Fatalf("加载配置失败: %v", err)
	}
	if cfg.Listen != "127.0.0.1:9999" {
		t.Fatalf("环境变量应覆盖文件，实际 %s", cfg.Listen)
	}
	if cfg.Backup.Keep != 3 {
		t.Fatalf("备份保留份数应为 3，实际 %d", cfg.Backup.Keep)
	}
}

func TestLoad_WhenDriverIsNotNative_ExpectValidationError(t *testing.T) {
	_, err := load("", mapLookup(map[string]string{
		"SEVEN_DAYS_ADMIN_DRIVER_KIND": "docker",
		"SEVEN_DAYS_ADMIN_DATA_DIR":    t.TempDir(),
	}))
	if err == nil {
		t.Fatal("非 native 驱动应当被拒绝")
	}
	if !apperr.Is(err, apperr.CodeValidationFailed) {
		t.Fatalf("错误码应为 VALIDATION_FAILED，实际 %s", apperr.Code(err))
	}
	fields, ok := apperr.Details(err)["fields"].(map[string]string)
	if !ok {
		t.Fatalf("错误详情应包含字段级信息")
	}
	if _, exists := fields["driver.kind"]; !exists {
		t.Fatalf("错误详情应指出 driver.kind，实际 %v", fields)
	}
}

func TestLoad_WhenDurationInvalid_ExpectError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("dataDir: "+dir+"\nhealth:\n  interval: fast\n"), 0o600); err != nil {
		t.Fatalf("写入测试配置失败: %v", err)
	}
	if _, err := load(path, emptyLookup); err == nil {
		t.Fatal("非法时长应当被拒绝")
	}
}

func TestLoad_WhenListenInvalid_ExpectError(t *testing.T) {
	_, err := load("", mapLookup(map[string]string{
		"SEVEN_DAYS_ADMIN_LISTEN":   "7777",
		"SEVEN_DAYS_ADMIN_DATA_DIR": t.TempDir(),
	}))
	if err == nil {
		t.Fatal("非法监听地址应当被拒绝")
	}
}

func TestResolveDefaults_WhenInstallDirEmpty_ExpectDataDirServer(t *testing.T) {
	cfg := Defaults()
	cfg.DataDir = t.TempDir()
	cfg.ResolveDefaults()
	expected := filepath.Join(cfg.DataDir, "server")
	if cfg.Driver.Native.InstallDir != expected {
		t.Fatalf("installDir 应默认为 %s，实际 %s", expected, cfg.Driver.Native.InstallDir)
	}
}

func TestResolveDefaults_WhenInstallDirSet_ExpectKept(t *testing.T) {
	cfg := Defaults()
	cfg.DataDir = t.TempDir()
	cfg.Driver.Native.InstallDir = "D:\\7dtd"
	cfg.ResolveDefaults()
	if cfg.Driver.Native.InstallDir != "D:\\7dtd" {
		t.Fatalf("显式配置的 installDir 应保留，实际 %s", cfg.Driver.Native.InstallDir)
	}
}

func TestResolveDefaults_WhenDataDirChangedLater_ExpectUsesLatestDataDir(t *testing.T) {
	cfg := Defaults()
	cfg.ResolveDefaults()
	cfg.DataDir = t.TempDir()
	cfg.Driver.Native.InstallDir = ""
	cfg.ResolveDefaults()
	expected := filepath.Join(cfg.DataDir, "server")
	if cfg.Driver.Native.InstallDir != expected {
		t.Fatalf("installDir 应基于最新的 dataDir 解析为 %s，实际 %s", expected, cfg.Driver.Native.InstallDir)
	}
}
