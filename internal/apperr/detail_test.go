package apperr

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestDetail_WhenWrappedCause_ExpectMessageWithCause(t *testing.T) {
	base := fmt.Errorf("mkdir D:\\7dtd: The system cannot find the path specified.")
	wrapped := Wrap(CodeInternal, "创建安装目录失败（D:\\7dtd）", base)
	got := Detail(wrapped)
	if !strings.Contains(got, "创建安装目录失败") || !strings.Contains(got, "The system cannot find the path specified") {
		t.Fatalf("Detail 应包含消息与底层原因，实际 %s", got)
	}
}

func TestDetail_WhenPlainError_ExpectRaw(t *testing.T) {
	if got := Detail(errors.New("boom")); got != "boom" {
		t.Fatalf("普通错误应原样返回，实际 %s", got)
	}
}

func TestDetail_WhenCauseDuplicate_ExpectNoRepeat(t *testing.T) {
	base := errors.New("exit status 1")
	wrapped := Wrap(CodeSteamCMDInstallFailed, "exit status 1", base)
	if got := Detail(wrapped); strings.Count(got, "exit status 1") != 1 {
		t.Fatalf("重复原因不应拼接两次，实际 %s", got)
	}
}
