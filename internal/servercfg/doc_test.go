package servercfg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
)

const sampleXML = `<?xml version="1.0"?>
<ServerSettings>
	<!-- 这是注释，不能被改写 -->
	<property name="ServerName" value="原名字"/>
	<property name="ServerPort" value="26900"/>
	<property name="ServerPassword" value="secret"/>
	<property name="CustomKey" value="keep-me"/>
</ServerSettings>
`

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "serverconfig.xml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("写入测试配置失败: %v", err)
	}
	return path
}

func TestPatch_WhenChangingOneField_ExpectCommentsAndOtherLinesIntact(t *testing.T) {
	path := writeConfig(t, sampleXML)
	document, err := Load(path)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	patched, changed, err := document.Patch(map[string]string{"ServerName": "新名字"}, document.Hash)
	if err != nil {
		t.Fatalf("改写失败: %v", err)
	}
	if !changed {
		t.Fatal("应标记为已修改")
	}
	result := string(patched)
	if !strings.Contains(result, `<!-- 这是注释，不能被改写 -->`) {
		t.Fatal("注释丢失")
	}
	if !strings.Contains(result, `name="CustomKey" value="keep-me"`) {
		t.Fatal("未知配置项被破坏")
	}
	if !strings.Contains(result, `name="ServerName" value="新名字"`) {
		t.Fatal("目标字段未生效")
	}
	if lines := strings.Split(strings.TrimSuffix(sampleXML, "\n"), "\n"); len(lines) != len(strings.Split(strings.TrimSuffix(result, "\n"), "\n")) {
		t.Fatalf("行数发生变化，原文 %d 行，结果 %d 行", len(lines), len(strings.Split(strings.TrimSuffix(result, "\n"), "\n")))
	}
	before := strings.ReplaceAll(sampleXML, "原名字", "新名字")
	if result != before {
		t.Fatalf("改写了目标之外的内容\n期望:\n%s\n实际:\n%s", before, result)
	}
}

func TestPatch_WhenHashStale_ExpectConfigStale(t *testing.T) {
	path := writeConfig(t, sampleXML)
	document, err := Load(path)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	_, _, err = document.Patch(map[string]string{"ServerName": "x"}, "outdated-hash")
	if !apperr.Is(err, apperr.CodeConfigStale) {
		t.Fatalf("应返回 CONFIG_STALE，实际 %v", err)
	}
}

func TestPatch_WhenMultipleFields_ExpectAllAppliedInPlace(t *testing.T) {
	path := writeConfig(t, sampleXML)
	document, err := Load(path)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	patched, _, err := document.Patch(map[string]string{
		"ServerName": "A&B",
		"ServerPort": "26901",
	}, "")
	if err != nil {
		t.Fatalf("改写失败: %v", err)
	}
	result := string(patched)
	if !strings.Contains(result, `value="A&amp;B"`) {
		t.Fatal("特殊字符未转义")
	}
	if !strings.Contains(result, `name="ServerPort" value="26901"`) {
		t.Fatal("第二个字段未生效")
	}
	if strings.Count(result, "<property") != 4 {
		t.Fatal("配置项数量异常")
	}
}

func TestPatch_WhenUnknownKey_ExpectAppendedBeforeClosingTag(t *testing.T) {
	path := writeConfig(t, sampleXML)
	document, err := Load(path)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	patched, changed, err := document.Patch(map[string]string{"BrandNewKey": "1"}, "")
	if err != nil {
		t.Fatalf("追加失败: %v", err)
	}
	if !changed {
		t.Fatal("应标记为已修改")
	}
	result := string(patched)
	if !strings.Contains(result, `name="BrandNewKey" value="1"`) {
		t.Fatal("新键未追加")
	}
	if strings.Index(result, "BrandNewKey") > strings.Index(result, "</ServerSettings>") {
		t.Fatal("新键被追加到了根节点之外")
	}
	reparsed, err := Parse(patched)
	if err != nil {
		t.Fatalf("改写后的文件无法解析: %v", err)
	}
	if value, ok := reparsed.Get("BrandNewKey"); !ok || value != "1" {
		t.Fatalf("改写后的文件值不正确: %q %v", value, ok)
	}
}

func TestPatch_WhenCRLF_ExpectLineEndingsPreserved(t *testing.T) {
	path := writeConfig(t, strings.ReplaceAll(sampleXML, "\n", "\r\n"))
	document, err := Load(path)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	patched, _, err := document.Patch(map[string]string{"NewKey": "v"}, "")
	if err != nil {
		t.Fatalf("改写失败: %v", err)
	}
	result := string(patched)
	if strings.Count(result, "\n") != strings.Count(result, "\r\n") {
		t.Fatal("追加的行使用了 LF，与原文 CRLF 不一致")
	}
	if !strings.Contains(result, `name="NewKey" value="v"`) {
		t.Fatal("新键未追加")
	}
}

func TestPatch_WhenDuplicateKey_ExpectRejected(t *testing.T) {
	raw := `<ServerSettings>
	<property name="ServerName" value="a"/>
	<property name="ServerName" value="b"/>
</ServerSettings>`
	path := writeConfig(t, raw)
	document, err := Load(path)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if len(document.Duplicates) != 1 {
		t.Fatalf("应识别重复键，实际 %v", document.Duplicates)
	}
	_, _, err = document.Patch(map[string]string{"ServerName": "c"}, "")
	if !apperr.Is(err, apperr.CodeConfigInvalid) {
		t.Fatalf("修改重复键应被拒绝，实际 %v", err)
	}
}

func TestPatch_WhenValueUnchanged_ExpectNoChange(t *testing.T) {
	path := writeConfig(t, sampleXML)
	document, err := Load(path)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	patched, changed, err := document.Patch(map[string]string{"ServerName": "原名字"}, "")
	if err != nil {
		t.Fatalf("改写失败: %v", err)
	}
	if changed || string(patched) != sampleXML {
		t.Fatal("值未变化时应返回原字节")
	}
}

func TestLoadSchema_WhenCalled_ExpectGroupsAndFields(t *testing.T) {
	schema, err := LoadSchema()
	if err != nil {
		t.Fatalf("加载 schema 失败: %v", err)
	}
	if len(schema.Groups) == 0 || len(schema.Fields) == 0 {
		t.Fatal("schema 分组或字段为空")
	}
	if _, ok := schema.Field("ServerName"); !ok {
		t.Fatal("缺少 ServerName 字段")
	}
	if err := schema.Validate(map[string]string{"ServerName": "测试", "ServerPort": "26900"}); err != nil {
		t.Fatalf("合法值被拒绝: %v", err)
	}
	if err := schema.Validate(map[string]string{"ServerPort": "99999"}); err == nil {
		t.Fatal("越界端口应被拒绝")
	}
	document, err := Load(writeConfig(t, sampleXML))
	if err != nil {
		t.Fatalf("解析测试配置失败: %v", err)
	}
	groups, unknown := schema.Render(document)
	if len(groups) == 0 {
		t.Fatal("渲染分组为空")
	}
	foundUnknown := false
	for _, item := range unknown {
		if item.Key == "CustomKey" {
			foundUnknown = true
		}
	}
	if !foundUnknown {
		t.Fatal("未识别 schema 之外的自定义配置键")
	}
}
