package servercfg

import "testing"

func TestLoadPresets_ExpectEveryKeyCoveredBySchema(t *testing.T) {
	schema, err := LoadSchema()
	if err != nil {
		t.Fatalf("加载 schema 失败: %v", err)
	}
	presets, err := LoadPresets()
	if err != nil {
		t.Fatalf("加载预设失败: %v", err)
	}
	if len(presets) == 0 {
		t.Fatal("内置预设不应为空")
	}
	for _, preset := range presets {
		if preset.Key == "" || preset.Label == "" || preset.Description == "" {
			t.Fatalf("预设元信息不完整: %+v", preset)
		}
		for key, value := range preset.Changes {
			if _, known := schema.Field(key); !known {
				t.Fatalf("预设 %s 引用了未收录的键 %s", preset.Key, key)
			}
			if err := schema.Validate(map[string]string{key: value}); err != nil {
				t.Fatalf("预设 %s 的 %s=%s 不合法: %v", preset.Key, key, value, err)
			}
		}
	}
}

func TestFindPreset_WhenUnknown_ExpectFalse(t *testing.T) {
	if _, found, err := FindPreset("no-such-preset"); err != nil || found {
		t.Fatalf("未知预设应返回 found=false，实际 found=%v err=%v", found, err)
	}
}

func TestPresetKeys_ExpectSorted(t *testing.T) {
	preset, found, err := FindPreset("pve-casual")
	if err != nil || !found {
		t.Fatalf("应能取到 pve-casual，实际 found=%v err=%v", found, err)
	}
	keys := PresetKeys(preset)
	for index := 1; index < len(keys); index++ {
		if keys[index-1] > keys[index] {
			t.Fatalf("预设键应按字典序返回，实际 %v", keys)
		}
	}
}
