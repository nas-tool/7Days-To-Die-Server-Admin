package steamcmd

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"errors"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func buildZip(t *testing.T, size int) []byte {
	t.Helper()
	payload := make([]byte, size)
	if _, err := rand.Read(payload); err != nil {
		t.Fatalf("生成测试数据失败: %v", err)
	}
	buffer := &bytes.Buffer{}
	writer := zip.NewWriter(buffer)
	entry, err := writer.Create("steamcmd.exe")
	if err != nil {
		t.Fatalf("创建压缩包条目失败: %v", err)
	}
	if _, err := entry.Write(payload); err != nil {
		t.Fatalf("写入压缩包条目失败: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("关闭压缩包失败: %v", err)
	}
	return buffer.Bytes()
}

func TestDownload_WhenArchiveSmallerThanOneMegabyte_ExpectSuccess(t *testing.T) {
	archive := buildZip(t, 500*1024)
	if len(archive) >= 1<<20 {
		t.Fatalf("测试数据应小于 1MB，实际 %d", len(archive))
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/zip")
		_, _ = w.Write(archive)
	}))
	defer server.Close()
	path, err := download(context.Background(), server.URL, t.TempDir(), nil)
	if err != nil {
		t.Fatalf("下载小于 1MB 的合法压缩包不应失败: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("下载文件应存在: %v", err)
	}
	if info.Size() != int64(len(archive)) {
		t.Fatalf("文件大小应为 %d，实际 %d", len(archive), info.Size())
	}
}

func TestDownload_WhenServerReturnsHTML_ExpectError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<html><body>blocked</body></html>"))
	}))
	defer server.Close()
	if _, err := download(context.Background(), server.URL, t.TempDir(), nil); err == nil {
		t.Fatal("返回网页内容时应报错")
	}
}

func TestDownload_WhenBodyNotArchive_ExpectError(t *testing.T) {
	payload := bytes.Repeat([]byte("x"), 128*1024)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(payload)
	}))
	defer server.Close()
	if _, err := download(context.Background(), server.URL, t.TempDir(), nil); err == nil {
		t.Fatal("非压缩包内容应报错")
	}
}

func TestValidateArchive_WhenGzipMagic_ExpectOK(t *testing.T) {
	path := t.TempDir() + "/sample.tar.gz"
	if err := os.WriteFile(path, []byte{0x1f, 0x8b, 0x08, 0x00, 0x01, 0x02}, 0o644); err != nil {
		t.Fatalf("写入测试文件失败: %v", err)
	}
	if err := validateArchive(path); err != nil {
		t.Fatalf("gzip 头应通过校验: %v", err)
	}
}

func TestValidateArchive_WhenTooShort_ExpectError(t *testing.T) {
	path := t.TempDir() + "/tiny.bin"
	if err := os.WriteFile(path, []byte{0x01}, 0o644); err != nil {
		t.Fatalf("写入测试文件失败: %v", err)
	}
	if err := validateArchive(path); err == nil {
		t.Fatal("过短文件应报错")
	}
}

func buildTarGz(t *testing.T, name, script string, padding int) []byte {
	t.Helper()
	buffer := &bytes.Buffer{}
	gzipWriter := gzip.NewWriter(buffer)
	tarWriter := tar.NewWriter(gzipWriter)
	header := &tar.Header{
		Name:     name,
		Mode:     0o755,
		Size:     int64(len(script)),
		Typeflag: tar.TypeReg,
	}
	if err := tarWriter.WriteHeader(header); err != nil {
		t.Fatalf("写入 tar 头失败: %v", err)
	}
	if _, err := tarWriter.Write([]byte(script)); err != nil {
		t.Fatalf("写入 tar 内容失败: %v", err)
	}
	if padding > 0 {
		filler := make([]byte, padding)
		if _, err := rand.Read(filler); err != nil {
			t.Fatalf("生成填充数据失败: %v", err)
		}
		fillerHeader := &tar.Header{Name: "filler.bin", Mode: 0o644, Size: int64(padding), Typeflag: tar.TypeReg}
		if err := tarWriter.WriteHeader(fillerHeader); err != nil {
			t.Fatalf("写入填充头失败: %v", err)
		}
		if _, err := tarWriter.Write(filler); err != nil {
			t.Fatalf("写入填充内容失败: %v", err)
		}
	}
	if err := tarWriter.Close(); err != nil {
		t.Fatalf("关闭 tar 失败: %v", err)
	}
	if err := gzipWriter.Close(); err != nil {
		t.Fatalf("关闭 gzip 失败: %v", err)
	}
	return buffer.Bytes()
}

func serveArchive(t *testing.T, payload []byte) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/gzip")
		_, _ = w.Write(payload)
	}))
	t.Cleanup(server.Close)
	return server
}

func TestInstallPackage_WhenFirstRunSucceeds_ExpectExecutableAtTarget(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 需要 steamcmd.exe")
	}
	script := "#!/bin/sh\necho 'progress: 40'\necho 'SteamCMD update complete'\nexit 0\n"
	server := serveArchive(t, buildTarGz(t, "steamcmd.sh", script, 80*1024))
	dataDir := t.TempDir()
	lastProgress := -1
	path, err := installPackage(context.Background(), dataDir, server.URL, func(percent int, message string) {
		if percent >= 0 {
			lastProgress = percent
		}
	}, nil)
	if err != nil {
		t.Fatalf("安装失败: %v", err)
	}
	expected := filepath.Join(dataDir, "steamcmd", "steamcmd.sh")
	if path != expected {
		t.Fatalf("返回路径应为 %s，实际 %s", expected, path)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("安装后应存在可执行文件: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "steamcmd.tmp")); !os.IsNotExist(err) {
		t.Fatal("临时目录应已被重命名清理")
	}
	if lastProgress != 100 {
		t.Fatalf("成功后进度应为 100，实际 %d", lastProgress)
	}
}

func TestInstallPackage_WhenFirstRunFails_ExpectOutputInError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 需要 steamcmd.exe")
	}
	script := "#!/bin/sh\necho 'ERROR! Failed to install app'\nexit 7\n"
	server := serveArchive(t, buildTarGz(t, "steamcmd.sh", script, 80*1024))
	dataDir := t.TempDir()
	_, err := installPackage(context.Background(), dataDir, server.URL, nil, nil)
	if err == nil {
		t.Fatal("首次自更新失败时应返回错误")
	}
	message := err.Error()
	if !strings.Contains(message, "失败") {
		t.Fatalf("错误信息应包含失败描述，实际 %s", message)
	}
	if !strings.Contains(message, "Failed to install app") {
		t.Fatalf("错误信息应带出 SteamCMD 输出，实际 %s", message)
	}
	if _, statErr := os.Stat(filepath.Join(dataDir, "steamcmd")); !os.IsNotExist(statErr) {
		t.Fatal("首次自更新失败后应回滚安装目录，避免误报可用")
	}
}

func TestInstallPackage_WhenFirstRunExitsSeven_ExpectRetried(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 需要 steamcmd.exe")
	}
	script := "#!/bin/sh\n" +
		"MARKER=\"$(dirname \"$0\")/retry.marker\"\n" +
		"if [ ! -f \"$MARKER\" ]; then\n" +
		"  echo '[----] Update complete, launching...'\n" +
		"  touch \"$MARKER\"\n" +
		"  exit 7\n" +
		"fi\n" +
		"echo 'terminated successfully'\n" +
		"exit 0\n"
	server := serveArchive(t, buildTarGz(t, "steamcmd.sh", script, 80*1024))
	dataDir := t.TempDir()
	path, err := installPackage(context.Background(), dataDir, server.URL, nil, nil)
	if err != nil {
		t.Fatalf("退出码 7 应触发重试并成功，实际失败: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("安装后应存在可执行文件: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "steamcmd", "retry.marker")); err != nil {
		t.Fatalf("重试标记应存在: %v", err)
	}
}

func TestIsFailureLine_WhenKnownBenignWarning_ExpectFalse(t *testing.T) {
	line := `ILocalize::AddFile() failed to load file "public/steambootstrapper_english.txt".`
	if isFailureLine(line) {
		t.Fatal("SteamCMD 首次运行的 ILocalize 告警不应被当作失败")
	}
	if !isFailureLine("ERROR! Failed to install app '294420' (No subscription)") {
		t.Fatal("真实错误仍应被识别")
	}
}

func TestParseProgress_WhenBracketPercent_ExpectParsed(t *testing.T) {
	cases := map[string]int{
		"[ 32%] Downloading update (9,672 of 29,960 KB)...": 32,
		"[100%] Download Complete.":                         100,
		"[  0%] Checking for available updates...":          0,
	}
	for line, expected := range cases {
		value, ok := parseProgress(line)
		if !ok {
			t.Fatalf("%q 应能解析出进度", line)
		}
		if value != expected {
			t.Fatalf("%q 期望 %d，实际 %d", line, expected, value)
		}
	}
}

func TestRun_WhenMissingConfiguration_ExpectRetriedAndRecovered(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 需要 steamcmd.exe")
	}
	dir := t.TempDir()
	script := "#!/bin/sh\n" +
		"MARKER=\"$(dirname \"$0\")/retry.marker\"\n" +
		"if [ ! -f \"$MARKER\" ]; then\n" +
		"  echo \"ERROR! Failed to install app '294420' (Missing configuration)\"\n" +
		"  touch \"$MARKER\"\n" +
		"  exit 8\n" +
		"fi\n" +
		"echo 'Success! App fully installed.'\n" +
		"exit 0\n"
	executable := filepath.Join(dir, "steamcmd.sh")
	if err := os.WriteFile(executable, []byte(script), 0o755); err != nil {
		t.Fatalf("写入脚本失败: %v", err)
	}
	var retried []string
	err := Run(context.Background(), executable, []string{"+quit"}, nil, func(line string) {
		if strings.Contains(line, "重新执行") || strings.Contains(line, "Missing configuration") {
			retried = append(retried, line)
		}
	}, "安装测试")
	if err != nil {
		t.Fatalf("Missing configuration 应自动重试并成功，实际失败: %v", err)
	}
	if len(retried) == 0 {
		t.Fatal("重试日志应写明 Missing configuration 原因")
	}
}

func TestRetryReason_WhenMissingConfiguration_ExpectReasonText(t *testing.T) {
	base := errors.New("安装服务端 失败：exit status 8；ERROR! Failed to install app '294420' (Missing configuration)")
	if reason := retryReason(apperr.Wrap(apperr.CodeSteamCMDInstallFailed, base.Error(), base)); !strings.Contains(reason, "Missing configuration") {
		t.Fatalf("应识别 Missing configuration，实际 %q", reason)
	}
	command := exec.Command("sh", "-c", "exit 7")
	runErr := command.Run()
	var exitErr *exec.ExitError
	if !errors.As(runErr, &exitErr) {
		t.Fatalf("应产生 ExitError，实际 %v", runErr)
	}
	if reason := retryReason(exitErr); !strings.Contains(reason, "返回 7") {
		t.Fatalf("退出码 7 应返回重启原因，实际 %q", reason)
	}
}
