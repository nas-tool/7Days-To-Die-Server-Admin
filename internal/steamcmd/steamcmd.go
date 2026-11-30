package steamcmd

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
)

const (
	linuxDownloadURL   = "https://steamcdn-a.akamaihd.net/client/installer/steamcmd_linux.tar.gz"
	windowsDownloadURL = "https://steamcdn-a.akamaihd.net/client/installer/steamcmd.zip"
	maxArchiveBytes    = 1 << 30
	minArchiveBytes    = 64 << 10
	maxArchiveEntries  = 5000
	downloadAttempts   = 3
	maxRunAttempts     = 3
)

var httpClient = &http.Client{Timeout: 30 * time.Minute}

var (
	progressPattern        = regexp.MustCompile(`progress:\s*([0-9]+(?:\.[0-9]+)?)`)
	bracketProgressPattern = regexp.MustCompile(`\[\s*([0-9]{1,3})%\]`)
)

var benignOutput = []string{
	"ilocalize::addfile",
	"failed to load file \"public/",
	"steambootstrapper",
}

var runMutex sync.Mutex

type Result struct {
	Found   bool
	Path    string
	Source  string
	Warning string
}

type Progress func(percent int, message string)

func DownloadURL(mirror string) string {
	if mirror != "" {
		return mirror
	}
	if runtime.GOOS == "windows" {
		return windowsDownloadURL
	}
	return linuxDownloadURL
}

func ExecutableName() string {
	if runtime.GOOS == "windows" {
		return "steamcmd.exe"
	}
	return "steamcmd.sh"
}

func Detect(dataDir, configured string) Result {
	candidates := []string{}
	if configured != "" {
		candidates = append(candidates, configured)
	}
	if found, err := exec.LookPath("steamcmd"); err == nil {
		candidates = append(candidates, found)
	}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, filepath.Join(home, "steamcmd", ExecutableName()))
	}
	candidates = append(candidates,
		filepath.Join("/usr/games", ExecutableName()),
		filepath.Join("/usr/bin", ExecutableName()),
		filepath.Join("/opt/steamcmd", ExecutableName()),
		filepath.Join(dataDir, "steamcmd", ExecutableName()),
	)
	if runtime.GOOS == "windows" {
		candidates = append(candidates,
			`C:\steamcmd\steamcmd.exe`,
			filepath.Join(os.Getenv("ProgramFiles"), "steamcmd", "steamcmd.exe"),
			filepath.Join(os.Getenv("LOCALAPPDATA"), "steamcmd", "steamcmd.exe"),
		)
	}
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		info, err := os.Stat(candidate)
		if err != nil || info.IsDir() {
			continue
		}
		source := "external"
		if configured != "" && candidate == configured {
			source = "external"
		}
		if strings.HasPrefix(candidate, filepath.Join(dataDir, "steamcmd")) {
			source = "managed"
		}
		return Result{Found: true, Path: candidate, Source: source}
	}
	return Result{Found: false, Source: "missing"}
}

func Run(ctx context.Context, executable string, args []string, progress Progress, logger func(string), label string) error {
	runMutex.Lock()
	defer runMutex.Unlock()

	if _, err := os.Stat(executable); err != nil {
		return apperr.Wrap(apperr.CodeSteamCMDInstallFailed, fmt.Sprintf("%s 启动失败：找不到可执行文件 %s", label, executable), err)
	}
	var lastErr error
	for attempt := 1; attempt <= maxRunAttempts; attempt++ {
		lastErr = runOnce(ctx, executable, args, progress, logger, label)
		if lastErr == nil {
			return nil
		}
		reason := retryReason(lastErr)
		if reason == "" || attempt == maxRunAttempts || ctx.Err() != nil {
			return lastErr
		}
		if logger != nil {
			logger(reason + "，自动重新执行（第 " + fmt.Sprintf("%d", attempt) + " 次重试）")
		}
		if progress != nil {
			progress(-1, label+"："+reason+"，正在重试")
		}
	}
	return lastErr
}

func retryReason(err error) string {
	message := strings.ToLower(apperr.Detail(err))
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 7 {
		return "SteamCMD 完成自更新并返回 7（按官方约定需重启进程）"
	}
	if strings.Contains(message, "missing configuration") {
		return "首次安装提示 Missing configuration（新 SteamCMD 尚未缓存应用元数据，重跑即可恢复）"
	}
	return ""
}

func runOnce(ctx context.Context, executable string, args []string, progress Progress, logger func(string), label string) error {
	command := exec.CommandContext(ctx, executable, args...)
	command.Dir = filepath.Dir(executable)
	stdout, err := command.StdoutPipe()
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "无法读取 SteamCMD 输出", err)
	}
	command.Stderr = command.Stdout
	if err := command.Start(); err != nil {
		return apperr.Wrap(apperr.CodeSteamCMDInstallFailed, fmt.Sprintf("%s 启动失败：%v", label, err), err)
	}
	tail := &outputTail{limit: 12}
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		tail.add(line)
		if logger != nil {
			logger(line)
		}
		if percent, ok := parseProgress(line); ok {
			if progress != nil {
				progress(percent, label+" "+line)
			}
			continue
		}
		if progress != nil && isFailureLine(line) {
			progress(-1, label+" "+line)
		}
	}
	scanErr := scanner.Err()
	waitErr := command.Wait()
	if scanErr != nil && waitErr == nil {
		waitErr = scanErr
	}
	if waitErr != nil {
		detail := tail.summary()
		if ctx.Err() != nil {
			return apperr.Newf(apperr.CodeSteamCMDInstallFailed, "%s 被中断：%v%s", label, ctx.Err(), detail)
		}
		return apperr.Wrap(apperr.CodeSteamCMDInstallFailed, fmt.Sprintf("%s 失败：%v%s", label, waitErr, detail), waitErr)
	}
	return nil
}

func isFailureLine(line string) bool {
	lower := strings.ToLower(line)
	for _, benign := range benignOutput {
		if strings.Contains(lower, benign) {
			return false
		}
	}
	return strings.Contains(lower, "error") || strings.Contains(lower, "failed") || strings.Contains(lower, "denied")
}

type outputTail struct {
	limit int
	lines []string
}

func (tail *outputTail) add(line string) {
	if len(line) > 240 {
		line = line[:240] + "…"
	}
	tail.lines = append(tail.lines, line)
	if len(tail.lines) > tail.limit {
		tail.lines = tail.lines[len(tail.lines)-tail.limit:]
	}
}

func (tail *outputTail) summary() string {
	if len(tail.lines) == 0 {
		return ""
	}
	return "；最后输出：" + strings.Join(tail.lines, " | ")
}

func parseProgress(line string) (int, bool) {
	match := progressPattern.FindStringSubmatch(line)
	if len(match) != 2 {
		match = bracketProgressPattern.FindStringSubmatch(line)
	}
	if len(match) != 2 {
		return 0, false
	}
	value, err := strconv.ParseFloat(match[1], 64)
	if err != nil {
		return 0, false
	}
	if value < 0 {
		value = 0
	}
	if value > 100 {
		value = 100
	}
	return int(value), true
}

func Install(ctx context.Context, dataDir, mirror string, progress Progress, logger func(string)) (string, error) {
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "386" {
		return "", apperr.Newf(apperr.CodePlatformUnsupported, "SteamCMD 与七日杀服务端仅提供 x86_64 版本，当前架构为 %s，需自行准备 box64/FEX 模拟环境", runtime.GOARCH)
	}
	return installPackage(ctx, dataDir, mirror, progress, logger)
}

func installPackage(ctx context.Context, dataDir, mirror string, progress Progress, logger func(string)) (string, error) {
	target := filepath.Join(dataDir, "steamcmd")
	staging := target + ".tmp"
	if err := os.RemoveAll(staging); err != nil {
		return "", apperr.Wrap(apperr.CodeInternal, "清理临时目录失败", err)
	}
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return "", apperr.Wrap(apperr.CodeInternal, "创建安装目录失败", err)
	}
	url := DownloadURL(mirror)
	archive, err := download(ctx, url, staging, progress)
	if err != nil {
		_ = os.RemoveAll(staging)
		return "", err
	}
	if progress != nil {
		progress(60, "正在解压 SteamCMD")
	}
	if err := extract(archive, staging); err != nil {
		_ = os.RemoveAll(staging)
		return "", err
	}
	_ = os.Remove(archive)
	executable := filepath.Join(staging, ExecutableName())
	if _, err := os.Stat(executable); err != nil {
		_ = os.RemoveAll(staging)
		return "", apperr.New(apperr.CodeSteamCMDInstallFailed, "下载内容不完整，缺少 SteamCMD 可执行文件")
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(executable, 0o755)
		_ = os.Chmod(filepath.Join(staging, "linux32", "steamcmd"), 0o755)
	}
	if err := os.RemoveAll(target); err != nil {
		_ = os.RemoveAll(staging)
		return "", apperr.Wrap(apperr.CodeInternal, "替换旧版本失败", err)
	}
	if err := os.Rename(staging, target); err != nil {
		_ = os.RemoveAll(staging)
		return "", apperr.Wrap(apperr.CodeInternal, "安装 SteamCMD 失败", err)
	}
	executable = filepath.Join(target, ExecutableName())
	if progress != nil {
		progress(70, "首次自更新，需要下载运行库，可能需要数分钟")
	}
	firstRunCtx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	scaled := func(percent int, message string) {
		if progress == nil {
			return
		}
		if percent < 0 {
			progress(-1, message)
			return
		}
		progress(70+percent*30/100, message)
	}
	if err := Run(firstRunCtx, executable, []string{"+quit"}, scaled, logger, "SteamCMD 首次自更新"); err != nil {
		_ = os.RemoveAll(target)
		return "", err
	}
	if progress != nil {
		progress(100, "SteamCMD 安装完成")
	}
	return executable, nil
}

func download(ctx context.Context, url, dir string, progress Progress) (string, error) {
	var lastErr error
	for attempt := 1; attempt <= downloadAttempts; attempt++ {
		path, retryable, err := downloadOnce(ctx, url, dir, progress)
		if err == nil {
			return path, nil
		}
		lastErr = err
		if ctx.Err() != nil || !retryable {
			return "", lastErr
		}
		if attempt == downloadAttempts {
			break
		}
		if progress != nil {
			progress(0, fmt.Sprintf("下载中断，正在重试（%d/%d）", attempt+1, downloadAttempts))
		}
		select {
		case <-ctx.Done():
			return "", lastErr
		case <-time.After(time.Duration(attempt) * 2 * time.Second):
		}
	}
	return "", lastErr
}

func downloadOnce(ctx context.Context, url, dir string, progress Progress) (string, bool, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", false, apperr.Wrap(apperr.CodeSteamCMDInstallFailed, "下载地址不合法", err)
	}
	request.Header.Set("User-Agent", "7dtd-admin/steamcmd-installer")
	response, err := httpClient.Do(request)
	if err != nil {
		return "", true, apperr.Wrap(apperr.CodeSteamCMDInstallFailed, "无法连接 Steam CDN，请检查网络或配置镜像地址", err)
	}
	defer func() {
		_ = response.Body.Close()
	}()
	if response.StatusCode != http.StatusOK {
		retryable := response.StatusCode >= 500 || response.StatusCode == http.StatusTooManyRequests
		return "", retryable, apperr.Newf(apperr.CodeSteamCMDInstallFailed, "下载失败，HTTP 状态码 %d，请检查下载地址或镜像", response.StatusCode)
	}
	contentType := strings.ToLower(response.Header.Get("Content-Type"))
	if strings.Contains(contentType, "text/html") {
		return "", false, apperr.Newf(apperr.CodeSteamCMDInstallFailed, "下载地址返回了网页而不是压缩包（Content-Type: %s），请检查镜像地址", contentType)
	}
	name := "steamcmd.tar.gz"
	if runtime.GOOS == "windows" {
		name = "steamcmd.zip"
	}
	path := filepath.Join(dir, name)
	file, err := os.Create(path)
	if err != nil {
		return "", false, apperr.Wrap(apperr.CodeInternal, "创建下载文件失败", err)
	}
	total := response.ContentLength
	written := int64(0)
	buffer := make([]byte, 64*1024)
	for {
		read, readErr := response.Body.Read(buffer)
		if read > 0 {
			if _, err := file.Write(buffer[:read]); err != nil {
				_ = file.Close()
				_ = os.Remove(path)
				return "", false, apperr.Wrap(apperr.CodeInternal, "写入下载文件失败", err)
			}
			written += int64(read)
			if progress != nil && total > 0 {
				progress(int(written*50/total), fmt.Sprintf("正在下载 SteamCMD（%s / %s）", humanBytes(uint64(written)), humanBytes(uint64(total))))
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = file.Close()
			_ = os.Remove(path)
			return "", true, apperr.Wrap(apperr.CodeSteamCMDInstallFailed, "下载中断，请重试或更换镜像", readErr)
		}
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return "", false, apperr.Wrap(apperr.CodeInternal, "关闭下载文件失败", err)
	}
	if total > 0 && written != total {
		_ = os.Remove(path)
		return "", true, apperr.Newf(apperr.CodeSteamCMDInstallFailed, "下载不完整：应接收 %s，实际只收到 %s", humanBytes(uint64(total)), humanBytes(uint64(written)))
	}
	if written < minArchiveBytes {
		_ = os.Remove(path)
		return "", true, apperr.Newf(apperr.CodeSteamCMDInstallFailed, "下载内容异常：仅收到 %s，未达到最小体积 %s，请检查网络或更换镜像", humanBytes(uint64(written)), humanBytes(minArchiveBytes))
	}
	if err := validateArchive(path); err != nil {
		_ = os.Remove(path)
		return "", false, err
	}
	return path, true, nil
}

func validateArchive(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "读取下载文件失败", err)
	}
	defer func() {
		_ = file.Close()
	}()
	header := make([]byte, 512)
	read, err := io.ReadFull(file, header)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return apperr.Wrap(apperr.CodeInternal, "读取下载文件失败", err)
	}
	header = header[:read]
	if len(header) < 4 {
		return apperr.Newf(apperr.CodeSteamCMDInstallFailed, "下载内容异常：文件过短（%d 字节），请更换镜像重试", len(header))
	}
	gzipMagic := header[0] == 0x1f && header[1] == 0x8b
	zipMagic := header[0] == 'P' && header[1] == 'K'
	if gzipMagic || zipMagic {
		return nil
	}
	trimmed := bytes.TrimSpace(header)
	if len(trimmed) > 0 && trimmed[0] == '<' {
		return apperr.New(apperr.CodeSteamCMDInstallFailed, "下载内容异常：镜像返回了网页内容而不是压缩包，请检查镜像地址")
	}
	return apperr.Newf(apperr.CodeSteamCMDInstallFailed, "下载内容异常：文件头 %x 不是有效的压缩包", header[:4])
}

func extract(archivePath, targetDir string) error {
	file, err := os.Open(archivePath)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "打开压缩包失败", err)
	}
	header := make([]byte, 4)
	read, readErr := io.ReadFull(file, header)
	_ = file.Close()
	if readErr != nil && readErr != io.ErrUnexpectedEOF {
		return apperr.Wrap(apperr.CodeInternal, "读取压缩包失败", readErr)
	}
	header = header[:read]
	if len(header) >= 2 && header[0] == 'P' && header[1] == 'K' {
		return extractZip(archivePath, targetDir)
	}
	return extractTarGz(archivePath, targetDir)
}

func extractTarGz(archivePath, targetDir string) error {
	file, err := os.Open(archivePath)
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "打开压缩包失败", err)
	}
	defer func() {
		_ = file.Close()
	}()
	gzipReader, err := gzip.NewReader(file)
	if err != nil {
		return apperr.Wrap(apperr.CodeSteamCMDInstallFailed, "压缩包格式异常", err)
	}
	defer func() {
		_ = gzipReader.Close()
	}()
	tarReader := tar.NewReader(gzipReader)
	total := int64(0)
	count := 0
	for {
		header, err := tarReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return apperr.Wrap(apperr.CodeSteamCMDInstallFailed, "解压失败", err)
		}
		count++
		if count > maxArchiveEntries {
			return apperr.New(apperr.CodeSteamCMDInstallFailed, "压缩包条目过多，已中止")
		}
		destination, err := safeJoin(targetDir, header.Name)
		if err != nil {
			return err
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(destination, 0o755); err != nil {
				return apperr.Wrap(apperr.CodeInternal, "创建目录失败", err)
			}
		case tar.TypeReg:
			total += header.Size
			if total > maxArchiveBytes {
				return apperr.New(apperr.CodeSteamCMDInstallFailed, "解压体积超限，已中止")
			}
			if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
				return apperr.Wrap(apperr.CodeInternal, "创建目录失败", err)
			}
			out, err := os.OpenFile(destination, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(header.Mode))
			if err != nil {
				return apperr.Wrap(apperr.CodeInternal, "写入文件失败", err)
			}
			if _, err := io.Copy(out, tarReader); err != nil {
				_ = out.Close()
				return apperr.Wrap(apperr.CodeSteamCMDInstallFailed, "解压文件失败", err)
			}
			_ = out.Close()
		}
	}
	return nil
}

func extractZip(archivePath, targetDir string) error {
	reader, err := zip.OpenReader(archivePath)
	if err != nil {
		return apperr.Wrap(apperr.CodeSteamCMDInstallFailed, "压缩包格式异常", err)
	}
	defer func() {
		_ = reader.Close()
	}()
	if len(reader.File) > maxArchiveEntries {
		return apperr.New(apperr.CodeSteamCMDInstallFailed, "压缩包条目过多，已中止")
	}
	total := int64(0)
	for _, entry := range reader.File {
		destination, err := safeJoin(targetDir, entry.Name)
		if err != nil {
			return err
		}
		if entry.FileInfo().IsDir() {
			if err := os.MkdirAll(destination, 0o755); err != nil {
				return apperr.Wrap(apperr.CodeInternal, "创建目录失败", err)
			}
			continue
		}
		total += int64(entry.UncompressedSize64)
		if total > maxArchiveBytes {
			return apperr.New(apperr.CodeSteamCMDInstallFailed, "解压体积超限，已中止")
		}
		if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
			return apperr.Wrap(apperr.CodeInternal, "创建目录失败", err)
		}
		source, err := entry.Open()
		if err != nil {
			return apperr.Wrap(apperr.CodeSteamCMDInstallFailed, "读取压缩包条目失败", err)
		}
		out, err := os.OpenFile(destination, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, entry.Mode())
		if err != nil {
			_ = source.Close()
			return apperr.Wrap(apperr.CodeInternal, "写入文件失败", err)
		}
		if _, err := io.Copy(out, source); err != nil {
			_ = source.Close()
			_ = out.Close()
			return apperr.Wrap(apperr.CodeSteamCMDInstallFailed, "解压文件失败", err)
		}
		_ = source.Close()
		_ = out.Close()
	}
	return nil
}

func safeJoin(base, name string) (string, error) {
	cleaned := filepath.Clean(filepath.Join(base, name))
	relative, err := filepath.Rel(base, cleaned)
	if err != nil {
		return "", apperr.New(apperr.CodeUnsupportedArchive, "压缩包包含非法路径")
	}
	if strings.HasPrefix(relative, "..") {
		return "", apperr.New(apperr.CodeUnsupportedArchive, "压缩包包含越界路径")
	}
	return cleaned, nil
}

func humanBytes(value uint64) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	index := 0
	size := float64(value)
	for size >= 1024 && index < len(units)-1 {
		size /= 1024
		index++
	}
	return fmt.Sprintf("%.1f %s", size, units[index])
}
