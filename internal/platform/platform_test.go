package platform

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestAtomicWrite_WhenTargetExists_ExpectReplacedAndNoTempLeft(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "serverconfig.xml")
	if err := Current().AtomicWrite(path, []byte("old"), 0o600); err != nil {
		t.Fatalf("首次写入失败: %v", err)
	}
	if err := Current().AtomicWrite(path, []byte("new"), 0o600); err != nil {
		t.Fatalf("覆盖写入失败: %v", err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取文件失败: %v", err)
	}
	if string(content) != "new" {
		t.Fatalf("文件内容应被替换为 new，实际 %s", string(content))
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("读取目录失败: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("不应残留临时文件，目录内实际 %d 个条目", len(entries))
	}
}

func TestInspect_WhenProcessAlive_ExpectDetails(t *testing.T) {
	info, err := Current().Inspect(os.Getpid())
	if err != nil {
		t.Fatalf("探测自身进程失败: %v", err)
	}
	if !info.Exists {
		t.Fatal("当前进程应被识别为存在")
	}
	if info.StartTime.IsZero() {
		t.Fatal("应返回进程启动时间")
	}
	if info.ExePath == "" {
		t.Fatal("应返回可执行文件路径")
	}
}

func TestInspect_WhenProcessMissing_ExpectNotExists(t *testing.T) {
	info, err := Current().Inspect(999999)
	if err != nil {
		t.Fatalf("探测不存在的进程不应报错: %v", err)
	}
	if info.Exists {
		t.Fatal("不存在的进程不应被识别为存在")
	}
}

func TestSpawn_WhenCommandSucceeds_ExpectOutputAndExit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 下没有 /bin/echo，跳过")
	}
	var buffer bytes.Buffer
	proc, err := Current().Spawn(context.Background(), SpawnOptions{
		Path:   "/bin/echo",
		Args:   []string{"hello-from-platform"},
		Stdout: &buffer,
	})
	if err != nil {
		t.Fatalf("启动进程失败: %v", err)
	}
	if proc.PID() <= 0 {
		t.Fatalf("应返回有效 PID，实际 %d", proc.PID())
	}
	done := make(chan error, 1)
	go func() {
		done <- proc.Wait()
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("进程退出异常: %v", err)
		}
	case <-time.After(10 * time.Second):
		_ = Current().Terminate(proc, true)
		t.Fatal("等待进程退出超时")
	}
	if buffer.String() != "hello-from-platform\n" {
		t.Fatalf("输出不符合预期: %q", buffer.String())
	}
}

func TestTerminate_WhenProcessRunning_ExpectExited(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 终止语义不同，由真机验收覆盖")
	}
	proc, err := Current().Spawn(context.Background(), SpawnOptions{
		Path: "/bin/sleep",
		Args: []string{"30"},
	})
	if err != nil {
		t.Fatalf("启动进程失败: %v", err)
	}
	if err := Current().Terminate(proc, true); err != nil {
		t.Fatalf("终止进程失败: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		done <- proc.Wait()
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("进程未被终止")
	}
}

func TestDefaultUserDataDir_ExpectNonEmpty(t *testing.T) {
	if Current().DefaultUserDataDir() == "" {
		t.Fatal("应返回默认存档目录")
	}
}
