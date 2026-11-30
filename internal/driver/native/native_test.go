package native

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/driver"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/steamcmd"
)

func TestReadVersion_WhenAppManifestExists_ExpectBuildID(t *testing.T) {
	root := t.TempDir()
	installDir := filepath.Join(root, "server")
	steamcmdDir := filepath.Join(root, "steamcmd")
	for _, dir := range []string{filepath.Join(steamcmdDir, "steamapps")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("创建目录失败: %v", err)
		}
	}
	manifest := "\"AppState\"\n{\n\t\"appid\"\t\t\"294420\"\n\t\"installdir\"\t\t\"7DaysToDieServer\"\n\t\"buildid\"\t\t\"412907\"\n}\n"
	if err := os.WriteFile(filepath.Join(steamcmdDir, "steamapps", "appmanifest_294420.acf"), []byte(manifest), 0o644); err != nil {
		t.Fatalf("写入清单失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(steamcmdDir, steamcmd.ExecutableName()), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("写入可执行文件失败: %v", err)
	}
	driver := New(Options{InstallDir: installDir, DataDir: root})
	if got := driver.readVersion(); got != "build 412907" {
		t.Fatalf("应从 appmanifest 读到 build 412907，实际 %q", got)
	}
}

func TestReadVersion_WhenNothingAvailable_ExpectEmpty(t *testing.T) {
	driver := New(Options{InstallDir: t.TempDir(), DataDir: t.TempDir()})
	if got := driver.readVersion(); got != "" {
		t.Fatalf("无版本来源时应返回空，实际 %q", got)
	}
}

func TestInstall_WhenInstallDirRelative_ExpectAbsoluteForceInstallDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("用 shell 脚本模拟 SteamCMD，仅在类 Unix 上验证")
	}
	root := t.TempDir()
	t.Chdir(root)
	steamcmdDir := filepath.Join(root, "data", "steamcmd")
	if err := os.MkdirAll(steamcmdDir, 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	fake := filepath.Join(steamcmdDir, steamcmd.ExecutableName())
	script := "#!/bin/sh\n{\n  echo \"$PWD\"\n  for arg in \"$@\"; do echo \"$arg\"; done\n} > \"$(dirname \"$0\")/invoked.log\"\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatalf("写入假 SteamCMD 失败: %v", err)
	}
	gameDriver := New(Options{InstallDir: filepath.Join("data", "server"), DataDir: filepath.Join(root, "data"), SteamCMDPath: fake})
	if err := gameDriver.Install(context.Background(), driver.InstallParams{}, nil); err != nil {
		t.Fatalf("安装应当成功: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(steamcmdDir, "invoked.log"))
	if err != nil {
		t.Fatalf("未记录 SteamCMD 调用参数: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	for index, line := range lines {
		if line != "+force_install_dir" || index+1 >= len(lines) {
			continue
		}
		if !filepath.IsAbs(lines[index+1]) {
			t.Fatalf("force_install_dir 必须是绝对路径，实际 %q", lines[index+1])
		}
		if lines[index+1] != filepath.Join(root, "data", "server") {
			t.Fatalf("force_install_dir 应指向 %s，实际 %s", filepath.Join(root, "data", "server"), lines[index+1])
		}
		return
	}
	t.Fatalf("SteamCMD 调用缺少 +force_install_dir：%v", lines)
}

func TestInspect_AfterExecutableAppears_ExpectInstalledTrue(t *testing.T) {
	root := t.TempDir()
	installDir := filepath.Join(root, "server")
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		t.Fatalf("创建安装目录失败: %v", err)
	}
	driverImpl := New(Options{
		InstallDir: installDir,
		LogDir:     filepath.Join(root, "logs"),
		RunDir:     filepath.Join(root, "run"),
		DataDir:    filepath.Join(root, "data"),
	})

	status, err := driverImpl.Inspect(context.Background())
	if err != nil {
		t.Fatalf("首次探测失败: %v", err)
	}
	if status.Installed {
		t.Fatal("可执行文件不存在时不应标记为已安装")
	}

	executable := filepath.Join(installDir, driverImpl.opts.Executable)
	if err := os.WriteFile(executable, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("写入可执行文件失败: %v", err)
	}

	status, err = driverImpl.Inspect(context.Background())
	if err != nil {
		t.Fatalf("安装后探测失败: %v", err)
	}
	if !status.Installed {
		t.Fatal("安装完成后 Inspect 仍返回 installed=false，需要重启面板才能纠正")
	}
	if status.Reason != "" {
		t.Fatalf("安装完成后仍残留原因: %q", status.Reason)
	}
}

func TestStreamLogs_WhenFileTruncated_ExpectContinueFromStart(t *testing.T) {
	logDir := t.TempDir()
	driver := New(Options{InstallDir: t.TempDir(), LogDir: logDir})
	path := filepath.Join(logDir, "server.log")
	if err := os.WriteFile(path, []byte("旧日志第一行\n旧日志第二行\n"), 0o644); err != nil {
		t.Fatalf("写入日志失败: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	lines, err := driver.StreamLogs(ctx)
	if err != nil {
		t.Fatalf("打开日志流失败: %v", err)
	}
	// 模拟游戏重启：-logfile 会截断并重写文件。
	if err := os.WriteFile(path, []byte("重启后第一行\n"), 0o644); err != nil {
		t.Fatalf("截断日志失败: %v", err)
	}
	select {
	case line, ok := <-lines:
		if !ok {
			t.Fatal("日志流意外关闭")
		}
		if !strings.Contains(line.Line, "重启后第一行") {
			t.Fatalf("截断后应读到新内容，实际 %q", line.Line)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("日志被截断后不再输出，日志流已静默")
	}
}
