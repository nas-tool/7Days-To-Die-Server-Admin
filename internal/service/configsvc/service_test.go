package configsvc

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
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/driver/native"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/game"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/platform"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/service/env"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/store"
)

const partialConfig = `<?xml version="1.0" encoding="UTF-8"?>
<ServerSettings>
	<property name="ServerName" value="原始名字"/>
	<property name="ServerMaxPlayerCount" value="4"/>
	<property name="ServerVisibility" value="1"/>
</ServerSettings>
`

func newConfigFixture(t *testing.T, raw string) (*Service, *env.Env, string) {
	t.Helper()
	root := t.TempDir()
	installDir := filepath.Join(root, "game")
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		t.Fatalf("创建安装目录失败: %v", err)
	}
	configPath := filepath.Join(installDir, "serverconfig.xml")
	if raw != "" {
		if err := os.WriteFile(configPath, []byte(raw), 0o644); err != nil {
			t.Fatalf("写入配置失败: %v", err)
		}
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
	gameDriver := native.New(native.Options{
		DataDir:    root,
		InstallDir: installDir,
		LogDir:     filepath.Join(root, "logs"),
		RunDir:     filepath.Join(root, "run"),
	})
	environment := &env.Env{
		Config:    &cfg,
		DB:        db,
		Audit:     audit.NewRecorder(db, nil),
		Driver:    gameDriver,
		Telnet:    game.NewClient("127.0.0.1:8081", "", time.Second, time.Second),
		Platform:  platform.Current(),
		DataDir:   root,
		LogDir:    filepath.Join(root, "logs"),
		BackupDir: filepath.Join(root, "backups"),
	}
	return New(environment), environment, configPath
}

func TestApplyPreset_WhenKeysMissingInFile_ExpectSkippedNotAppended(t *testing.T) {
	service, _, configPath := newConfigFixture(t, partialConfig)
	result, err := service.ApplyPreset(context.Background(), "pve-casual", "", "tester")
	if err != nil {
		t.Fatalf("套用预设失败: %v", err)
	}
	if len(result.Applied) != 2 {
		t.Fatalf("应只应用文件里存在的 2 个键，实际 %v", result.Applied)
	}
	if len(result.Skipped) != 2 {
		t.Fatalf("应跳过 2 个文件里没有的键，实际 %v", result.Skipped)
	}
	raw, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("读取配置失败: %v", err)
	}
	content := string(raw)
	for _, expected := range []string{`name="ServerMaxPlayerCount" value="8"`, `name="ServerVisibility" value="2"`} {
		if !strings.Contains(content, expected) {
			t.Fatalf("配置应包含 %s，实际:\n%s", expected, content)
		}
	}
	for _, forbidden := range []string{"PlayerKillingMode", "DropOnDeath"} {
		if strings.Contains(content, forbidden) {
			t.Fatalf("不应把 %s 追加进文件，实际:\n%s", forbidden, content)
		}
	}
	if !strings.Contains(content, `name="ServerName" value="原始名字"`) {
		t.Fatalf("未涉及的字段必须原样保留，实际:\n%s", content)
	}
}

func TestApplyPreset_WhenPresetUnknown_ExpectNotFound(t *testing.T) {
	service, _, _ := newConfigFixture(t, partialConfig)
	_, err := service.ApplyPreset(context.Background(), "no-such-preset", "", "tester")
	if err == nil {
		t.Fatal("未知预设应当报错")
	}
	if code := apperr.Code(err); code != apperr.CodeNotFound {
		t.Fatalf("应返回 NOT_FOUND，实际 %s", code)
	}
}

func TestCreateFromTemplate_WhenBaselineMissing_ExpectNotFound(t *testing.T) {
	service, _, configPath := newConfigFixture(t, "")
	_, err := service.CreateFromTemplate(context.Background(), "tester")
	if err == nil {
		t.Fatal("没有基线时应当报错")
	}
	if code := apperr.Code(err); code != apperr.CodeNotFound {
		t.Fatalf("应返回 NOT_FOUND，实际 %s", code)
	}
	if _, statErr := os.Stat(configPath); statErr == nil {
		t.Fatal("失败时不应创建配置文件")
	}
}

func TestCreateFromTemplate_WhenBaselineExists_ExpectConfigWritten(t *testing.T) {
	service, environment, configPath := newConfigFixture(t, "")
	baseline := filepath.Join(environment.DataDir, "config.baseline.xml")
	if err := os.WriteFile(baseline, []byte(partialConfig), 0o600); err != nil {
		t.Fatalf("写入基线失败: %v", err)
	}
	info := service.Template(context.Background())
	if !info.Available {
		t.Fatal("存在基线时 Template 应报告可用")
	}
	result, err := service.CreateFromTemplate(context.Background(), "tester")
	if err != nil {
		t.Fatalf("用基线创建配置失败: %v", err)
	}
	if result.Hash == "" {
		t.Fatal("应返回新文件的哈希")
	}
	raw, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("读取新建配置失败: %v", err)
	}
	if string(raw) != partialConfig {
		t.Fatalf("新建配置应与基线逐字节一致，实际:\n%s", string(raw))
	}
}

func TestCreateFromTemplate_WhenConfigExists_ExpectConflict(t *testing.T) {
	service, _, _ := newConfigFixture(t, partialConfig)
	_, err := service.CreateFromTemplate(context.Background(), "tester")
	if err == nil {
		t.Fatal("配置文件已存在时应当报错")
	}
	if code := apperr.Code(err); code != apperr.CodeConflict {
		t.Fatalf("应返回 CONFLICT，实际 %s", code)
	}
}
