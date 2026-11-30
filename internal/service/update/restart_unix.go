//go:build !windows

package update

import (
	"os"
	"syscall"
)

func selfUpdateSupported() bool {
	return true
}

func execSelf() error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	return syscall.Exec(executable, os.Args, os.Environ())
}
