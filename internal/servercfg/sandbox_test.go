package servercfg

import (
	"strings"
	"testing"
)

func TestDecodeSandboxCodeRealWorld(t *testing.T) {
	// 取自 7 Days to Die V3.4.0 (b10) 生成的 serverconfig.xml。
	values, err := DecodeSandboxCode("AAAJABJACJADJARFBNC")
	if err != nil {
		t.Fatalf("解码失败: %v", err)
	}
	want := map[int]int{0: 9, 1: 9, 2: 9, 3: 9, 17: 5, 39: 2}
	if len(values) != len(want) {
		t.Fatalf("解析出 %d 项，期望 %d 项: %v", len(values), len(want), values)
	}
	for key, expected := range want {
		if values[key] != expected {
			t.Fatalf("选项 %d 解析为 %d，期望 %d", key, values[key], expected)
		}
	}
}

func TestEncodeSandboxCodeRoundTrip(t *testing.T) {
	values, err := DecodeSandboxCode("AAAJABJACJADJARFBNC")
	if err != nil {
		t.Fatalf("解码失败: %v", err)
	}
	code, err := EncodeSandboxCode(values)
	if err != nil {
		t.Fatalf("编码失败: %v", err)
	}
	if code != "AAAJABJACJADJARFBNC" {
		t.Fatalf("往返编码不一致: %s", code)
	}
}

func TestDecodeSandboxCodeRejectsBrokenInput(t *testing.T) {
	cases := map[string]string{
		"版本字符不是 A":  "BAAJ",
		"长度不是 3n+1": "AAAJA",
		"含非法字符":     "AA1J",
		"未知选项编号":    "ZZJ",
		"取值越界":      "AAAQ",
	}
	for name, code := range cases {
		if _, err := DecodeSandboxCode(code); err == nil {
			t.Fatalf("%s: 期望报错，实际通过（%s）", name, code)
		}
	}
}

func TestSandboxRenderUsesDefaultsWhenMissing(t *testing.T) {
	meta, err := LoadSandboxMeta()
	if err != nil {
		t.Fatalf("加载元数据失败: %v", err)
	}
	view, err := meta.RenderSandbox("")
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	if view.Available || view.Overrides != 0 {
		t.Fatalf("空代码不应标记为可用或有覆盖项: %+v", view)
	}
	total := 0
	for _, group := range view.Groups {
		total += len(group.Fields)
		for _, field := range group.Fields {
			if field.ValueText == "" {
				t.Fatalf("选项 %s 缺少显示文本", field.Key)
			}
		}
	}
	if total != len(meta.Options) {
		t.Fatalf("渲染出 %d 个选项，期望 %d 个", total, len(meta.Options))
	}
}

func TestApplySandboxChanges(t *testing.T) {
	meta, err := LoadSandboxMeta()
	if err != nil {
		t.Fatalf("加载元数据失败: %v", err)
	}
	option, ok := meta.Option("XPMultiplier")
	if !ok {
		t.Fatal("缺少 XPMultiplier 选项")
	}
	labels := meta.Labels(option)
	target := -1
	for i, label := range labels {
		if label == "200%" {
			target = i
			break
		}
	}
	if target < 0 {
		t.Fatalf("XPMultiplier 没有 200%% 档: %v", labels)
	}
	code, err := meta.ApplySandboxChanges("", map[string]int{"XPMultiplier": target})
	if err != nil {
		t.Fatalf("应用改动失败: %v", err)
	}
	if !strings.HasPrefix(code, meta.CodeVersion) || len(code) != 4 {
		t.Fatalf("生成的代码格式不对: %s", code)
	}
	values, err := DecodeSandboxCode(code)
	if err != nil {
		t.Fatalf("回读失败: %v", err)
	}
	if values[option.Index] != target {
		t.Fatalf("回读值为 %d，期望 %d", values[option.Index], target)
	}
	if _, err := meta.ApplySandboxChanges("", map[string]int{"NoSuchOption": 0}); err == nil {
		t.Fatal("未知选项应当报错")
	}
}
