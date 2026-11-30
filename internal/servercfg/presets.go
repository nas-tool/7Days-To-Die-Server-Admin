package servercfg

import (
	"embed"
	"encoding/json"
	"sort"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
)

//go:embed presets.json
var presetFS embed.FS

type Preset struct {
	Key         string            `json:"key"`
	Label       string            `json:"label"`
	Description string            `json:"description"`
	Changes     map[string]string `json:"changes"`
	// Sandbox 的键是沙盒选项名，值是该选项的可选值索引。
	Sandbox map[string]int `json:"sandbox,omitempty"`
}

type presetSet struct {
	Version string   `json:"version"`
	Presets []Preset `json:"presets"`
}

var cachedPresets []Preset

func LoadPresets() ([]Preset, error) {
	if cachedPresets != nil {
		return cachedPresets, nil
	}
	raw, err := presetFS.ReadFile("presets.json")
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "读取开服预设失败", err)
	}
	var set presetSet
	if err := json.Unmarshal(raw, &set); err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "解析开服预设失败", err)
	}
	schema, err := LoadSchema()
	if err != nil {
		return nil, err
	}
	for index := range set.Presets {
		if err := validatePreset(schema, set.Presets[index]); err != nil {
			return nil, err
		}
	}
	cachedPresets = set.Presets
	return cachedPresets, nil
}

func FindPreset(key string) (Preset, bool, error) {
	presets, err := LoadPresets()
	if err != nil {
		return Preset{}, false, err
	}
	for _, preset := range presets {
		if preset.Key == key {
			return preset, true, nil
		}
	}
	return Preset{}, false, nil
}

func validatePreset(schema *Schema, preset Preset) error {
	if preset.Key == "" || preset.Label == "" {
		return apperr.Newf(apperr.CodeInternal, "开服预设 %q 缺少标识或名称", preset.Key)
	}
	if len(preset.Changes) == 0 && len(preset.Sandbox) == 0 {
		return apperr.Newf(apperr.CodeInternal, "开服预设 %s 没有任何配置项", preset.Key)
	}
	for key, value := range preset.Changes {
		if _, known := schema.Field(key); !known {
			return apperr.Newf(apperr.CodeInternal, "开服预设 %s 引用了未收录的配置项 %s", preset.Key, key)
		}
		if err := schema.Validate(map[string]string{key: value}); err != nil {
			return apperr.Wrap(apperr.CodeInternal, "开服预设 "+preset.Key+" 的取值不合法（"+key+"）", err)
		}
	}
	if len(preset.Sandbox) > 0 {
		meta, err := LoadSandboxMeta()
		if err != nil {
			return err
		}
		for key, value := range preset.Sandbox {
			option, known := meta.Option(key)
			if !known {
				return apperr.Newf(apperr.CodeInternal, "开服预设 %s 引用了未收录的沙盒选项 %s", preset.Key, key)
			}
			if value < 0 || value >= len(meta.Labels(option)) {
				return apperr.Newf(apperr.CodeInternal, "开服预设 %s 的沙盒选项 %s 取值超出范围", preset.Key, key)
			}
		}
	}
	return nil
}

// Keys 返回预设涉及的普通配置项，按名称排序。
func (p Preset) Keys() []string {
	keys := make([]string, 0, len(p.Changes))
	for key := range p.Changes {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// SandboxKeys 返回预设涉及的沙盒选项，按名称排序。
func (p Preset) SandboxKeys() []string {
	keys := make([]string, 0, len(p.Sandbox))
	for key := range p.Sandbox {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func PresetKeys(preset Preset) []string {
	keys := make([]string, 0, len(preset.Changes))
	for key := range preset.Changes {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
