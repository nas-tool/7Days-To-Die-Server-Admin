package native

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/driver"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/platform"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/servercfg"
	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/steamcmd"
)

const (
	appID            = "294420"
	configFileName   = "serverconfig.xml"
	startWaitTimeout = 3 * time.Minute
)

var acfBuildIDPattern = regexp.MustCompile(`"buildid"\s+"(\d+)"`)

type Options struct {
	InstallDir     string
	UserDataDir    string
	Executable     string
	ExtraArgs      []string
	DataDir        string
	LogDir         string
	RunDir         string
	Branch         string
	SteamCMDPath   string
	SteamCMDMirror string
}

type pidRecord struct {
	PID       int    `json:"pid"`
	StartedAt int64  `json:"started_at"`
	ExePath   string `json:"exe_path"`
}

type Driver struct {
	opts   Options
	plat   platform.Platform
	mu     sync.Mutex
	proc   platform.Process
	status driver.Status
	last   error
}

func New(opts Options) *Driver {
	if opts.Executable == "" {
		if runtime.GOOS == "windows" {
			opts.Executable = "7DaysToDieServer.exe"
		} else {
			opts.Executable = "7DaysToDieServer.x86_64"
		}
	}
	opts.InstallDir = absolutePath(opts.InstallDir)
	opts.UserDataDir = absolutePath(opts.UserDataDir)
	return &Driver{
		opts:   opts,
		plat:   platform.Current(),
		status: driver.Status{State: driver.StateUnknown},
	}
}

func absolutePath(path string) string {
	if strings.TrimSpace(path) == "" || filepath.IsAbs(path) {
		return path
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	return absolute
}

func (d *Driver) Kind() string {
	return "native"
}

func (d *Driver) Capabilities() driver.Capabilities {
	return driver.Capabilities{
		CanUpdate:        true,
		CanAttach:        true,
		CanStreamLogs:    true,
		CanMetrics:       true,
		ManageModsByFS:   true,
		RestartOwnedByUs: true,
	}
}

func (d *Driver) Paths() driver.Paths {
	savesRoot := d.opts.UserDataDir
	if savesRoot == "" {
		savesRoot = d.resolveUserDataRoot()
	}
	return driver.Paths{
		InstallDir:      d.opts.InstallDir,
		ConfigFile:      filepath.Join(d.opts.InstallDir, configFileName),
		ModsDir:         filepath.Join(d.opts.InstallDir, "Mods"),
		DisabledModsDir: filepath.Join(d.opts.InstallDir, "Mods.disabled"),
		SavesDir:        filepath.Join(savesRoot, "Saves"),
		LogDir:          d.opts.LogDir,
	}
}

func (d *Driver) resolveUserDataRoot() string {
	configPath := filepath.Join(d.opts.InstallDir, configFileName)
	if document, err := servercfg.Load(configPath); err == nil {
		if value, ok := document.Get("UserDataFolder"); ok && strings.TrimSpace(value) != "" {
			if filepath.IsAbs(value) {
				return value
			}
			if home, err := os.UserHomeDir(); err == nil {
				return filepath.Join(home, value)
			}
		}
	}
	return d.plat.DefaultUserDataDir()
}

func (d *Driver) executablePath() string {
	return filepath.Join(d.opts.InstallDir, d.opts.Executable)
}

func (d *Driver) logFilePath() string {
	return filepath.Join(d.opts.LogDir, "server.log")
}

func (d *Driver) pidFilePath() string {
	return filepath.Join(d.opts.RunDir, "game.pid")
}

func (d *Driver) Inspect(ctx context.Context) (driver.Status, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.inspectLocked(ctx)
}

func (d *Driver) inspectLocked(ctx context.Context) (driver.Status, error) {
	if !d.executableInstalled() {
		d.status = driver.Status{State: driver.StateStopped, Reason: "服务端尚未安装", Version: d.readVersion()}
		return d.status, nil
	}
	if d.proc != nil {
		info, err := d.plat.Inspect(d.proc.PID())
		if err != nil {
			return d.status, err
		}
		if !info.Exists {
			d.proc = nil
			d.status = driver.Status{State: driver.StateCrashed, Reason: "进程已退出", Version: d.readVersion(), Installed: true}
			return d.status, nil
		}
		d.status.PID = info.PID
		d.status.Version = d.readVersion()
		d.status.Installed = true
		if d.status.State == driver.StateStarting {
			d.status.State = driver.StateRunning
		}
		return d.status, nil
	}
	record, ok := d.readPidRecord()
	if ok && d.matchesRecord(record) {
		d.status = driver.Status{
			State:     driver.StateRunning,
			PID:       record.PID,
			StartedAt: time.Unix(record.StartedAt, 0),
			Version:   d.readVersion(),
			Installed: true,
			Healthy:   d.status.Healthy,
		}
		return d.status, nil
	}
	if d.status.State == driver.StateInstalling {
		return d.status, nil
	}
	if d.status.State == driver.StateUnknown || d.status.State.IsRunning() || !d.status.Installed {
		d.status = driver.Status{State: driver.StateStopped, Version: d.readVersion(), Installed: true}
	}
	return d.status, nil
}

func (d *Driver) executableInstalled() bool {
	info, err := os.Stat(d.executablePath())
	return err == nil && !info.IsDir()
}

func (d *Driver) Attach(ctx context.Context) (driver.Status, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	installed := d.executableInstalled()
	record, ok := d.readPidRecord()
	if !ok {
		d.status = driver.Status{State: driver.StateStopped, Version: d.readVersion(), Installed: installed}
		return d.status, nil
	}
	if !d.matchesRecord(record) {
		_ = os.Remove(d.pidFilePath())
		d.status = driver.Status{State: driver.StateStopped, Version: d.readVersion(), Installed: installed}
		return d.status, nil
	}
	d.status = driver.Status{
		State:     driver.StateRunning,
		PID:       record.PID,
		StartedAt: time.Unix(record.StartedAt, 0),
		Version:   d.readVersion(),
		Installed: installed,
	}
	return d.status, nil
}

func (d *Driver) matchesRecord(record pidRecord) bool {
	info, err := d.plat.Inspect(record.PID)
	if err != nil || !info.Exists {
		return false
	}
	if record.StartedAt > 0 && !info.StartTime.IsZero() {
		delta := info.StartTime.Unix() - record.StartedAt
		if delta > 5 || delta < -5 {
			return false
		}
	}
	if record.ExePath != "" && info.ExePath != "" {
		if !strings.EqualFold(filepath.Base(info.ExePath), filepath.Base(record.ExePath)) {
			return false
		}
	}
	return true
}

func (d *Driver) Start(ctx context.Context) error {
	d.mu.Lock()
	if d.status.State.IsRunning() {
		d.mu.Unlock()
		return apperr.New(apperr.CodeServerAlreadyRunning, "服务器已在运行")
	}
	executable := d.executablePath()
	if info, err := os.Stat(executable); err != nil || info.IsDir() {
		d.mu.Unlock()
		return apperr.Newf(apperr.CodeDriverNotReady,
			"未找到服务端可执行文件（%s），请先到「服务端与依赖」页安装服务端", executable)
	}
	if err := os.MkdirAll(d.opts.LogDir, 0o755); err != nil {
		d.mu.Unlock()
		return apperr.Wrap(apperr.CodeInternal, "创建日志目录失败", err)
	}
	if err := os.MkdirAll(d.opts.RunDir, 0o755); err != nil {
		d.mu.Unlock()
		return apperr.Wrap(apperr.CodeInternal, "创建运行目录失败", err)
	}
	logFile, err := os.OpenFile(d.logFilePath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		d.mu.Unlock()
		return apperr.Wrap(apperr.CodeInternal, "打开游戏日志文件失败", err)
	}
	header := "\n===== 面板启动服务端 " + time.Now().Format("2006-01-02 15:04:05") + " =====\n"
	if _, err := logFile.WriteString(header); err != nil {
		_ = logFile.Close()
		d.mu.Unlock()
		return apperr.Wrap(apperr.CodeInternal, "写入游戏日志失败", err)
	}
	args := d.buildArgs()
	env := os.Environ()
	if runtime.GOOS != "windows" {
		env = append(env, "LD_LIBRARY_PATH="+d.opts.InstallDir, "TERM=xterm")
	}
	process, err := d.plat.Spawn(context.Background(), platform.SpawnOptions{
		Path:   executable,
		Args:   args,
		Dir:    d.opts.InstallDir,
		Env:    env,
		Stdout: logFile,
		Stderr: logFile,
	})
	if err != nil {
		_ = logFile.Close()
		d.mu.Unlock()
		return err
	}
	_ = logFile.Close()
	d.proc = process
	d.last = nil
	startedAt := time.Now()
	d.status = driver.Status{
		State:     driver.StateStarting,
		PID:       process.PID(),
		StartedAt: startedAt,
		Version:   d.readVersion(),
		Installed: true,
	}
	d.writePidRecord(pidRecord{PID: process.PID(), StartedAt: startedAt.Unix(), ExePath: executable})
	d.mu.Unlock()

	go d.reap(process)
	return nil
}

func (d *Driver) buildArgs() []string {
	args := []string{
		"-logfile", d.logFilePath(),
		"-quit",
		"-batchmode",
		"-nographics",
		"-dedicated",
		"-configfile=" + filepath.Join(d.opts.InstallDir, configFileName),
	}
	args = append(args, d.opts.ExtraArgs...)
	return args
}

func (d *Driver) reap(process platform.Process) {
	err := process.Wait()
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.proc != process {
		return
	}
	d.proc = nil
	d.last = err
	if d.status.State == driver.StateStopping {
		d.status = driver.Status{State: driver.StateStopped, Version: d.readVersion(), Installed: true}
	} else {
		reason := "进程已退出"
		if err != nil {
			reason = err.Error()
		}
		d.status = driver.Status{State: driver.StateCrashed, Reason: reason, Version: d.readVersion(), Installed: true}
	}
	_ = os.Remove(d.pidFilePath())
}

func (d *Driver) Stop(ctx context.Context, options driver.StopOptions) (driver.StopResult, error) {
	d.mu.Lock()
	started := time.Now()
	var target platform.Process
	if d.proc != nil {
		target = d.proc
	} else if record, ok := d.readPidRecord(); ok && d.matchesRecord(record) {
		target = pidRef{pid: record.PID, plat: d.plat}
	}
	if target == nil {
		d.status = driver.Status{State: driver.StateStopped, Version: d.readVersion(), Installed: d.executableInstalled()}
		d.mu.Unlock()
		return driver.StopResult{Duration: time.Since(started)}, nil
	}
	d.status.State = driver.StateStopping
	d.mu.Unlock()

	forced := false
	if err := d.plat.Terminate(target, options.Force); err != nil {
		return driver.StopResult{Duration: time.Since(started)}, err
	}
	if !d.waitExit(ctx, target.PID(), 15*time.Second) {
		forced = true
		if err := d.plat.Terminate(target, true); err != nil {
			return driver.StopResult{Duration: time.Since(started)}, err
		}
		d.waitExit(ctx, target.PID(), 10*time.Second)
	}

	d.mu.Lock()
	d.proc = nil
	d.status = driver.Status{State: driver.StateStopped, Version: d.readVersion(), Installed: true}
	d.mu.Unlock()
	_ = os.Remove(d.pidFilePath())
	return driver.StopResult{Forced: forced, Duration: time.Since(started)}, nil
}

func (d *Driver) waitExit(ctx context.Context, pid int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return false
		}
		info, err := d.plat.Inspect(pid)
		if err != nil || !info.Exists {
			return true
		}
		time.Sleep(200 * time.Millisecond)
	}
	return false
}

func (d *Driver) StreamLogs(ctx context.Context) (<-chan driver.LogLine, error) {
	path := d.logFilePath()
	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			lines := make(chan driver.LogLine)
			close(lines)
			return lines, nil
		}
		return nil, apperr.Wrap(apperr.CodeInternal, "读取游戏日志失败", err)
	}
	var offset int64
	if info, statErr := file.Stat(); statErr == nil {
		offset = info.Size()
	}
	if _, err := file.Seek(offset, 0); err != nil {
		_ = file.Close()
		return nil, apperr.Wrap(apperr.CodeInternal, "定位日志文件失败", err)
	}
	lines := make(chan driver.LogLine, 256)
	go func() {
		defer close(lines)
		current := file
		defer func() {
			_ = current.Close()
		}()
		reader := bufio.NewReader(current)
		ticker := time.NewTicker(300 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			// 游戏重启会截断 -logfile，轮转则会替换文件；两种情况都要重新定位，
			// 否则读指针停在旧偏移上，日志与聊天会永久静默。
			if reopened, reset := reopenIfRewritten(current, path, offset); reset {
				if reopened != nil {
					_ = current.Close()
					current = reopened
				}
				if _, seekErr := current.Seek(0, 0); seekErr == nil {
					reader = bufio.NewReader(current)
					offset = 0
				}
			}
			for {
				line, err := reader.ReadString('\n')
				offset += int64(len(line))
				if len(line) > 0 {
					select {
					case lines <- driver.LogLine{TS: time.Now(), Source: "stdout", Line: strings.TrimRight(line, "\r\n")}:
					case <-ctx.Done():
						return
					}
				}
				if err != nil {
					break
				}
			}
		}
	}()
	return lines, nil
}

// reopenIfRewritten 判断日志文件是否被重建或截断。
// 返回需要替换的新文件句柄（轮转时为非 nil）以及是否需要把读位置重置到开头。
func reopenIfRewritten(file *os.File, path string, offset int64) (*os.File, bool) {
	latest, err := os.Stat(path)
	if err != nil {
		return nil, false
	}
	current, err := file.Stat()
	if err != nil {
		return nil, false
	}
	if !os.SameFile(current, latest) {
		reopened, openErr := os.Open(path)
		if openErr != nil {
			return nil, false
		}
		return reopened, true
	}
	if latest.Size() < offset {
		return nil, true
	}
	return nil, false
}

func (d *Driver) Metrics(ctx context.Context) (driver.Metrics, error) {
	metrics := driver.Metrics{}
	if d.status.PID > 0 {
		info, err := d.plat.Inspect(d.status.PID)
		if err == nil && info.Exists {
			metrics.CPUPercent = info.CPUPercent
			metrics.MemUsed = info.MemBytes
		}
	}
	memory, err := platform.MemoryInfo()
	if err == nil {
		metrics.MemTotal = memory.Total
		metrics.SwapTotal = memory.SwapTotal
		metrics.SwapUsed = memory.SwapUsed
		metrics.HostMem = memory.Used
	}
	if usage, err := platform.CPUUsageInfo(); err == nil {
		metrics.HostCPU = usage.Percent
	}
	disk, err := platform.DiskInfo(d.opts.InstallDir)
	if err == nil {
		metrics.DiskUsed = disk.Used
		metrics.DiskTotal = disk.Total
	}
	return metrics, nil
}

func (d *Driver) Install(ctx context.Context, params driver.InstallParams, progress driver.Progress) error {
	if err := d.ensureInstallDir(); err != nil {
		return err
	}
	executable := d.steamcmdExecutable()
	if executable == "" {
		return apperr.New(apperr.CodeSteamCMDNotFound, "未检测到 SteamCMD，请先安装")
	}
	return d.runAppUpdate(ctx, executable, params.Branch, true, progress, "正在安装服务端")
}

func (d *Driver) Update(ctx context.Context, params driver.UpdateParams, progress driver.Progress) error {
	if err := d.ensureInstallDir(); err != nil {
		return err
	}
	executable := d.steamcmdExecutable()
	if executable == "" {
		return apperr.New(apperr.CodeSteamCMDNotFound, "未检测到 SteamCMD，请先安装")
	}
	return d.runAppUpdate(ctx, executable, params.Branch, params.Validate, progress, "正在更新服务端")
}

func (d *Driver) ensureInstallDir() error {
	if strings.TrimSpace(d.opts.InstallDir) == "" {
		return apperr.New(apperr.CodeConfigInvalid,
			"服务端安装目录未配置：请在 config.yaml 的 driver.native.installDir 填写游戏安装路径（例如 D:\\7dtd），保存后重启面板")
	}
	if err := os.MkdirAll(d.opts.InstallDir, 0o755); err != nil {
		return apperr.Wrap(apperr.CodeInternal, fmt.Sprintf("创建安装目录失败（%s）", d.opts.InstallDir), err)
	}
	return nil
}

func (d *Driver) runAppUpdate(ctx context.Context, executable, branch string, validate bool, progress driver.Progress, label string) error {
	args := []string{
		"+force_install_dir", d.opts.InstallDir,
		"+login", "anonymous",
		"+app_info_print", appID,
		"+app_update", appID,
	}
	if branch != "" {
		args = append(args, "-beta", branch)
	}
	if validate {
		args = append(args, "validate")
	}
	args = append(args, "+quit")
	var converted steamcmd.Progress
	if progress != nil {
		converted = func(percent int, message string) {
			progress(percent, message)
		}
	}
	if err := steamcmd.Run(ctx, executable, args, converted, nil, label); err != nil {
		return err
	}
	d.mu.Lock()
	d.status.Version = d.readVersion()
	d.mu.Unlock()
	if progress != nil {
		progress(100, label+"完成")
	}
	return nil
}

func (d *Driver) steamcmdExecutable() string {
	if d.opts.SteamCMDPath != "" {
		if info, err := os.Stat(d.opts.SteamCMDPath); err == nil && !info.IsDir() {
			return d.opts.SteamCMDPath
		}
	}
	result := steamcmd.Detect(d.opts.DataDir, "")
	if result.Found {
		return result.Path
	}
	return ""
}

func (d *Driver) readVersion() string {
	for _, path := range d.manifestPaths() {
		if buildID := parseACFBuildID(path); buildID != "" {
			return "build " + buildID
		}
	}
	if raw, err := os.ReadFile(filepath.Join(d.opts.InstallDir, "version.txt")); err == nil {
		return strings.TrimSpace(strings.SplitN(string(raw), "\n", 2)[0])
	}
	return ""
}

func (d *Driver) manifestPaths() []string {
	paths := make([]string, 0, 3)
	if executable := d.steamcmdExecutable(); executable != "" {
		paths = append(paths, filepath.Join(filepath.Dir(executable), "steamapps", "appmanifest_"+appID+".acf"))
	}
	paths = append(paths,
		filepath.Join(d.opts.DataDir, "steamcmd", "steamapps", "appmanifest_"+appID+".acf"),
		filepath.Join(d.opts.InstallDir, "steamapps", "appmanifest_"+appID+".acf"),
	)
	return paths
}

func parseACFBuildID(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	match := acfBuildIDPattern.FindStringSubmatch(string(raw))
	if len(match) != 2 {
		return ""
	}
	return match[1]
}

func (d *Driver) writePidRecord(record pidRecord) {
	raw, err := json.Marshal(record)
	if err != nil {
		return
	}
	_ = d.plat.AtomicWrite(d.pidFilePath(), raw, 0o600)
}

func (d *Driver) readPidRecord() (pidRecord, bool) {
	raw, err := os.ReadFile(d.pidFilePath())
	if err != nil {
		return pidRecord{}, false
	}
	var record pidRecord
	if err := json.Unmarshal(raw, &record); err != nil {
		return pidRecord{}, false
	}
	return record, record.PID > 0
}

type pidRef struct {
	pid  int
	plat platform.Platform
}

func (p pidRef) PID() int {
	return p.pid
}

func (p pidRef) Wait() error {
	for i := 0; i < 3600; i++ {
		info, err := p.plat.Inspect(p.pid)
		if err != nil || !info.Exists {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return nil
}
