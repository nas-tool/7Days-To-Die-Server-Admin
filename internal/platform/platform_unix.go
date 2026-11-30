//go:build linux || darwin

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

type unixPlatform struct{}

func current() Platform {
	return unixPlatform{}
}

func (unixPlatform) Name() string {
	return runtime.GOOS
}

func (unixPlatform) DefaultUserDataDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".local", "share", "7DaysToDie")
}

func (unixPlatform) Spawn(ctx context.Context, opts SpawnOptions) (Process, error) {
	cmd := exec.CommandContext(ctx, opts.Path, opts.Args...)
	cmd.Dir = opts.Dir
	if len(opts.Env) > 0 {
		cmd.Env = opts.Env
	}
	cmd.Stdout = opts.Stdout
	cmd.Stderr = opts.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "启动游戏进程失败", err)
	}
	return &cmdProcess{cmd: cmd}, nil
}

func (unixPlatform) Inspect(pid int) (ProcInfo, error) {
	return inspectProcess(pid)
}

func (unixPlatform) Terminate(p Process, force bool) error {
	signal := syscall.SIGTERM
	if force {
		signal = syscall.SIGKILL
	}
	pid := p.PID()
	if err := syscall.Kill(-pid, signal); err == nil {
		return nil
	}
	if err := syscall.Kill(pid, signal); err != nil && !errors.Is(err, syscall.ESRCH) {
		return apperr.Wrap(apperr.CodeInternal, "结束游戏进程失败", err)
	}
	return nil
}

func (unixPlatform) IsElevated() bool {
	return os.Geteuid() == 0
}

func (unixPlatform) AtomicWrite(path string, data []byte, perm fs.FileMode) error {
	return atomicWrite(path, data, perm)
}
