//go:build windows

package platform

import "syscall"

var (
	kernel32Console        = syscall.NewLazyDLL("kernel32.dll")
	procSetConsoleOutputCP = kernel32Console.NewProc("SetConsoleOutputCP")
	procSetConsoleCP       = kernel32Console.NewProc("SetConsoleCP")
)

func EnableConsoleUTF8() {
	_, _, _ = procSetConsoleOutputCP.Call(65001)
	_, _, _ = procSetConsoleCP.Call(65001)
}
