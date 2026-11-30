//go:build windows

package update

import "github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"

func selfUpdateSupported() bool {
	return false
}

func execSelf() error {
	return apperr.New(apperr.CodePlatformUnsupported, "Windows 不支持面板自更新，请从 GitHub 手动下载替换")
}
