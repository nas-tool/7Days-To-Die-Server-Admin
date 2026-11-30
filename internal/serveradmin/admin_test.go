package serveradmin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sample = "\ufeff<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n" +
	"<adminTools>\n" +
	"  <users>\n" +
	"    <user platform=\"Steam\" userid=\"11111111111111111\" permission_level=\"0\" />\n" +
	"  </users>\n" +
	"  <whitelist>\n" +
	"    <!-- <user platform=\"\" userid=\"\" name=\"\" /> -->\n" +
	"    <user platform=\"Steam\" userid=\"76561198021925107\" name=\"Old\" />\n" +
	"  </whitelist>\n" +
	"  <blacklist>\n" +
	"    <blacklisted platform=\"Steam\" userid=\"22222222222222222\" />\n" +
	"  </blacklist>\n" +
	"</adminTools>\n"

func writeSample(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "serveradmin.xml")
	if err := os.WriteFile(path, []byte(sample), 0o644); err != nil {
		t.Fatalf("写入样本失败：%v", err)
	}
	return path
}

func TestLoad_ParsesOnlyWhitelistEntries(t *testing.T) {
	document, err := Load(writeSample(t))
	if err != nil {
		t.Fatalf("读取失败：%v", err)
	}
	if !document.Exists() {
		t.Fatal("文件应存在")
	}
	entries := document.Entries()
	if len(entries) != 1 {
		t.Fatalf("应解析出 1 条白名单，实际 %d：%+v", len(entries), entries)
	}
	if entries[0].SteamID != "76561198021925107" || entries[0].Name != "Old" {
		t.Fatalf("解析结果不符：%+v", entries[0])
	}
}

func TestAdd_WritesInsideWhitelistAndKeepsOtherSections(t *testing.T) {
	path := writeSample(t)
	document, err := Load(path)
	if err != nil {
		t.Fatalf("读取失败：%v", err)
	}
	added, err := document.Add(Entry{SteamID: "76561199038029163", Name: "Leon"})
	if err != nil || !added {
		t.Fatalf("追加失败：added=%v err=%v", added, err)
	}
	if again, _ := document.Add(Entry{SteamID: "76561199038029163"}); again {
		t.Fatal("重复 ID 不应再次追加")
	}
	if err := document.Save(); err != nil {
		t.Fatalf("保存失败：%v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读回失败：%v", err)
	}
	content := string(raw)
	if !strings.Contains(content, `<user platform="Steam" userid="76561199038029163" name="Leon" />`) {
		t.Fatalf("文件里没有新条目：\n%s", content)
	}
	if !strings.Contains(content, "permission_level=\"0\"") {
		t.Error("users 节点应被保留")
	}
	if !strings.Contains(content, "<blacklisted") {
		t.Error("blacklist 节点应被保留")
	}
	if !strings.HasPrefix(content, "\ufeff") {
		t.Error("BOM 应被保留")
	}
	whitelistIndex := strings.Index(content, "<whitelist>")
	if index := strings.Index(content, "76561199038029163"); index < whitelistIndex {
		t.Error("新条目应写在 whitelist 节点之后")
	}
}

func TestRemove_DropsEntryOnly(t *testing.T) {
	path := writeSample(t)
	document, _ := Load(path)
	removed, err := document.Remove("76561198021925107")
	if err != nil || !removed {
		t.Fatalf("删除失败：removed=%v err=%v", removed, err)
	}
	if err := document.Save(); err != nil {
		t.Fatalf("保存失败：%v", err)
	}
	reloaded, _ := Load(path)
	if len(reloaded.Entries()) != 0 {
		t.Fatalf("删除后不应还有条目：%+v", reloaded.Entries())
	}
	content, _ := os.ReadFile(path)
	if !strings.Contains(string(content), "11111111111111111") {
		t.Error("users 节点不应被删除")
	}
}

func TestLoad_MissingFileIsNotAnError(t *testing.T) {
	document, err := Load(filepath.Join(t.TempDir(), "missing.xml"))
	if err != nil {
		t.Fatalf("缺文件不应报错：%v", err)
	}
	if document.Exists() {
		t.Fatal("缺文件时 Exists 应为 false")
	}
	if _, err := document.Add(Entry{SteamID: "76561198021925107"}); err == nil {
		t.Fatal("缺文件时 Add 应报错")
	}
}

func TestDetectPlatform(t *testing.T) {
	cases := map[string]string{
		"76561198021925107":                "Steam",
		"000272c0203f485781a997cc91ed1f2b": "EOS",
	}
	for id, want := range cases {
		if got := DetectPlatform(id); got != want {
			t.Errorf("%s 平台 = %s，期望 %s", id, got, want)
		}
	}
}
