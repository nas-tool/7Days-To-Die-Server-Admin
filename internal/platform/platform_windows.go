//go:build windows

package platform

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
)

const createNoWindow = 0x08000000

type windowsPlatform struct{}

func current() Platform {
	return windowsPlatform{}
}

func (windowsPlatform) Name() string {
	return runtime.GOOS
}

func (windowsPlatform) DefaultUserDataDir() string {
	appData := os.Getenv("APPDATA")
	if appData == "" {
		return ""
	}
	return filepath.Join(appData, "7DaysToDie")
}

func (windowsPlatform) Spawn(ctx context.Context, opts SpawnOptions) (Process, error) {
	cmd := exec.CommandContext(ctx, opts.Path, opts.Args...)
	cmd.Dir = opts.Dir
	if len(opts.Env) > 0 {
		cmd.Env = opts.Env
	}
	cmd.Stdout = opts.Stdout
	cmd.Stderr = opts.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
	if err := cmd.Start(); err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "启动游戏进程失败", err)
	}
	return &cmdProcess{cmd: cmd}, nil
}

func (windowsPlatform) Inspect(pid int) (ProcInfo, error) {
	return inspectProcess(pid)
}

func (windowsPlatform) Terminate(p Process, force bool) error {
	proc, err := os.FindProcess(p.PID())
	if err != nil {
		return apperr.Wrap(apperr.CodeInternal, "未找到游戏进程", err)
	}
	if err := proc.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return apperr.Wrap(apperr.CodeInternal, "结束游戏进程失败", err)
	}
	return nil
}

func (windowsPlatform) IsElevated() bool {
	file, err := os.Open(`\\.\PHYSICALDRIVE0`)
	if err != nil {
		return false
	}
	_ = file.Close()
	return true
}

func (windowsPlatform) AtomicWrite(path string, data []byte, perm fs.FileMode) error {
	return atomicWrite(path, data, perm)
}
