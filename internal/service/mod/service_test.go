package mod

import (
	"os"
	"path/filepath"
	"testing"
)

func writeModInfo(t *testing.T, content string) string {
	t.Helper()
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, modInfoFileName), []byte(content), 0o644); err != nil {
		t.Fatalf("写入 ModInfo.xml 失败: %v", err)
	}
	return directory
}

func TestReadModInfo_AttributeStyle(t *testing.T) {
	// 7DtD 官方格式：属性式 value=。
	directory := writeModInfo(t, `<?xml version="1.0" encoding="UTF-8" ?>
<xml>
	<Name value="TFP_MarkersExample" />
	<DisplayName value="Markers (Example Web Mod)" />
	<Description value="test" />
	<Author value="Catalysm and Alloc" />
	<Version value="3.3.0.0" />
</xml>`)
	info, err := readModInfo(directory)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if info.Name != "TFP_MarkersExample" || info.DisplayName != "Markers (Example Web Mod)" ||
		info.Version != "3.3.0.0" || info.Author != "Catalysm and Alloc" {
		t.Fatalf("属性格式解析错误: %+v", info)
	}
}

func TestReadModInfo_TextStyle(t *testing.T) {
	// 少数模组的文本式格式。
	directory := writeModInfo(t, `<xml><Name>SomeMod</Name><DisplayName>Some Mod</DisplayName><Version>1.2</Version><Author>dev</Author></xml>`)
	info, err := readModInfo(directory)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if info.Name != "SomeMod" || info.DisplayName != "Some Mod" || info.Version != "1.2" || info.Author != "dev" {
		t.Fatalf("文本格式解析错误: %+v", info)
	}
}

func TestReadModInfo_Missing(t *testing.T) {
	if _, err := readModInfo(t.TempDir()); err == nil {
		t.Fatal("缺少 ModInfo.xml 应报错")
	}
}
