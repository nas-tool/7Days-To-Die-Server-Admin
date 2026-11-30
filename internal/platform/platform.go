package platform

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
	"github.com/shirou/gopsutil/v4/process"
)

type SpawnOptions struct {
	Path   string
	Args   []string
	Dir    string
	Env    []string
	Stdout io.Writer
	Stderr io.Writer
}

type Process interface {
	PID() int
	Wait() error
}

type ProcInfo struct {
	Exists     bool
	PID        int
	StartTime  time.Time
	ExePath    string
	CPUPercent float64
	MemBytes   uint64
}

type Platform interface {
	Name() string
	DefaultUserDataDir() string
	Spawn(ctx context.Context, opts SpawnOptions) (Process, error)
	Inspect(pid int) (ProcInfo, error)
	Terminate(p Process, force bool) error
	IsElevated() bool
	AtomicWrite(path string, data []byte, perm fs.FileMode) error
}

var currentPlatform = current()

func Current() Platform {
	return currentPlatform
}

type cmdProcess struct {
	cmd *exec.Cmd
}

func (p *cmdProcess) PID() int {
	return p.cmd.Process.Pid
}

func (p *cmdProcess) Wait() error {
	return p.cmd.Wait()
}

func inspectProcess(pid int) (ProcInfo, error) {
	proc, err := process.NewProcess(int32(pid))
	if err != nil {
		if errors.Is(err, process.ErrorProcessNotRunning) {
			return ProcInfo{PID: pid}, nil
		}
		return ProcInfo{PID: pid}, nil
	}
	createMillis, err := proc.CreateTime()
	if err != nil {
		return ProcInfo{PID: pid}, nil
	}
	info := ProcInfo{
		Exists:    true,
		PID:       pid,
		StartTime: time.UnixMilli(createMillis),
	}
	if exe, err := proc.Exe(); err == nil {
		info.ExePath = exe
	}
	if percent, err := proc.CPUPercent(); err == nil {
		info.CPUPercent = percent
	}
	if mem, err := proc.MemoryInfo(); err == nil && mem != nil {
		info.MemBytes = mem.RSS
	}
	return info, nil
}

func atomicWrite(path string, data []byte, perm fs.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return apperr.Wrap(apperr.CodeInternal, "创建目录失败", err)
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "创建临时文件失败", err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return apperr.Wrap(apperr.CodeInternal, "写入临时文件失败", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return apperr.Wrap(apperr.CodeInternal, "写入磁盘失败", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return apperr.Wrap(apperr.CodeInternal, "关闭临时文件失败", err)
	}
	if err := os.Chmod(tmpName, perm); err != nil {
		_ = os.Remove(tmpName)
		return apperr.Wrap(apperr.CodeInternal, "设置文件权限失败", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		if removeErr := os.Remove(path); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
			_ = os.Remove(tmpName)
			return apperr.Wrap(apperr.CodeInternal, "替换文件失败", err)
		}
		if renameErr := os.Rename(tmpName, path); renameErr != nil {
			_ = os.Remove(tmpName)
			return apperr.Wrap(apperr.CodeInternal, "替换文件失败", renameErr)
		}
	}
	return nil
}
