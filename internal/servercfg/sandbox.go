package servercfg

import (
	"embed"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
)

//go:embed sandbox.json
var sandboxFS embed.FS

// SandboxKey 是 SandboxCode 在 serverconfig.xml 中的属性名。
const SandboxKey = "SandboxCode"

type SandboxValueSet struct {
	Kind   string   `json:"kind"`
	Labels []string `json:"labels"`
}

type SandboxOption struct {
	Key          string `json:"key"`
	Index        int    `json:"index"`
	Label        string `json:"label"`
	Category     string `json:"category"`
	ValueSet     string `json:"valueset"`
	DefaultIndex int    `json:"default_index"`
	Advanced     bool   `json:"advanced"`
}

type SandboxCategory struct {
	Key   string `json:"key"`
	Title string `json:"title"`
}

type SandboxMeta struct {
	GameVersion string                     `json:"game_version"`
	CodeVersion string                     `json:"code_version"`
	Categories  []SandboxCategory          `json:"categories"`
	ValueSets   map[string]SandboxValueSet `json:"valuesets"`
	Options     []SandboxOption            `json:"options"`
}

var (
	sandboxOnce sync.Once
	sandboxData *SandboxMeta
	sandboxErr  error
)

func LoadSandboxMeta() (*SandboxMeta, error) {
	sandboxOnce.Do(func() {
		raw, err := sandboxFS.ReadFile("sandbox.json")
		if err != nil {
			sandboxErr = apperr.Wrap(apperr.CodeInternal, "读取沙盒选项定义失败", err)
			return
		}
		var meta SandboxMeta
		if err := json.Unmarshal(raw, &meta); err != nil {
			sandboxErr = apperr.Wrap(apperr.CodeInternal, "解析沙盒选项定义失败", err)
			return
		}
		if err := meta.validate(); err != nil {
			sandboxErr = err
			return
		}
		sandboxData = &meta
	})
	return sandboxData, sandboxErr
}

func (m *SandboxMeta) validate() error {
	if len(m.Options) == 0 || len(m.ValueSets) == 0 {
		return apperr.New(apperr.CodeInternal, "沙盒选项定义为空")
	}
	if len(m.CodeVersion) != 1 || m.CodeVersion[0] < 'A' || m.CodeVersion[0] > 'Z' {
		return apperr.New(apperr.CodeInternal, "沙盒代码版本字符不合法")
	}
	seen := make(map[int]struct{}, len(m.Options))
	for _, option := range m.Options {
		if option.Index < 0 || option.Index >= 676 {
			return apperr.Newf(apperr.CodeInternal, "沙盒选项 %s 的编号超出范围", option.Key)
		}
		if _, exists := seen[option.Index]; exists {
			return apperr.Newf(apperr.CodeInternal, "沙盒选项编号 %d 重复", option.Index)
		}
		seen[option.Index] = struct{}{}
		set, ok := m.ValueSets[option.ValueSet]
		if !ok {
			return apperr.Newf(apperr.CodeInternal, "沙盒选项 %s 引用了不存在的值集 %s", option.Key, option.ValueSet)
		}
		if option.DefaultIndex < 0 || option.DefaultIndex >= len(set.Labels) {
			return apperr.Newf(apperr.CodeInternal, "沙盒选项 %s 的默认值不在值集范围内", option.Key)
		}
	}
	return nil
}

func (m *SandboxMeta) Option(key string) (SandboxOption, bool) {
	for _, option := range m.Options {
		if option.Key == key {
			return option, true
		}
	}
	return SandboxOption{}, false
}

func (m *SandboxMeta) OptionByIndex(index int) (SandboxOption, bool) {
	for _, option := range m.Options {
		if option.Index == index {
			return option, true
		}
	}
	return SandboxOption{}, false
}

func (m *SandboxMeta) Labels(option SandboxOption) []string {
	return m.ValueSets[option.ValueSet].Labels
}

// DecodeSandboxCode 解析沙盒代码，返回"选项编号 -> 值索引"的映射。
// 格式为 <版本字符> + (<选项ID 2字母><值索引 1字母>)*，A-Z 为 26 进制，长度为 1+3n。
func DecodeSandboxCode(code string) (map[int]int, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return map[int]int{}, nil
	}
	meta, err := LoadSandboxMeta()
	if err != nil {
		return nil, err
	}
	upper := strings.ToUpper(code)
	if upper[0] != meta.CodeVersion[0] {
		return nil, apperr.Newf(apperr.CodeConfigInvalid,
			"沙盒代码版本为 %q，面板只支持当前版本 %q，请在游戏内重新生成后再粘贴", string(upper[0]), meta.CodeVersion)
	}
	body := upper[1:]
	if len(body)%3 != 0 {
		return nil, apperr.Newf(apperr.CodeConfigInvalid,
			"沙盒代码长度不是 3 的倍数（去掉版本字符后剩 %d 位），可能复制不完整", len(body))
	}
	values := make(map[int]int, len(body)/3)
	for i := 0; i < len(body); i += 3 {
		key, err := alpha2ToIndex(body[i : i+2])
		if err != nil {
			return nil, err
		}
		value, err := alphaToIndex(body[i+2])
		if err != nil {
			return nil, err
		}
		option, ok := meta.OptionByIndex(key)
		if !ok {
			return nil, apperr.Newf(apperr.CodeConfigInvalid,
				"沙盒代码包含未知选项编号 %d（%s），可能是更新版本的游戏生成，请升级面板", key, body[i:i+2])
		}
		if value >= len(meta.Labels(option)) {
			return nil, apperr.Newf(apperr.CodeConfigInvalid,
				"沙盒选项「%s」的取值 %d 超出可选范围（0-%d）", option.Label, value, len(meta.Labels(option))-1)
		}
		values[key] = value
	}
	return values, nil
}

// EncodeSandboxCode 把"选项编号 -> 值索引"编码为沙盒代码，按选项编号升序输出。
func EncodeSandboxCode(values map[int]int) (string, error) {
	meta, err := LoadSandboxMeta()
	if err != nil {
		return "", err
	}
	keys := make([]int, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Ints(keys)
	var builder strings.Builder
	builder.WriteString(meta.CodeVersion)
	for _, key := range keys {
		option, ok := meta.OptionByIndex(key)
		if !ok {
			return "", apperr.Newf(apperr.CodeConfigInvalid, "未知的沙盒选项编号 %d", key)
		}
		if values[key] < 0 || values[key] >= len(meta.Labels(option)) {
			return "", apperr.Newf(apperr.CodeConfigInvalid, "沙盒选项「%s」的取值超出范围", option.Label)
		}
		builder.WriteString(indexToAlpha2(key))
		builder.WriteByte(byte('A' + values[key]))
	}
	return builder.String(), nil
}

// ValidateSandboxCode 校验一串沙盒代码是否可解析。
func ValidateSandboxCode(code string) error {
	_, err := DecodeSandboxCode(code)
	return err
}

type SandboxOptionValue struct {
	Index int    `json:"index"`
	Label string `json:"label"`
}

type SandboxFieldView struct {
	Key          string               `json:"key"`
	Label        string               `json:"label"`
	ValueIndex   int                  `json:"value_index"`
	ValueText    string               `json:"value_text"`
	DefaultIndex int                  `json:"default_index"`
	DefaultText  string               `json:"default_text"`
	Overridden   bool                 `json:"overridden"`
	Advanced     bool                 `json:"advanced"`
	Values       []SandboxOptionValue `json:"values"`
}

type SandboxGroupView struct {
	Key         string             `json:"key"`
	Title       string             `json:"title"`
	Description string             `json:"description"`
	Fields      []SandboxFieldView `json:"fields"`
}

type SandboxView struct {
	Available   bool               `json:"available"`
	Code        string             `json:"code"`
	CodeVersion string             `json:"code_version"`
	GameVersion string             `json:"game_version"`
	Groups      []SandboxGroupView `json:"groups"`
	Overrides   int                `json:"overrides"`
}

type sandboxGroupCopy struct {
	key         string
	title       string
	description string
}

var sandboxGroupDescriptions = map[string]string{
	"General":   "伤害、速度、经验、死亡惩罚等玩家侧规则。",
	"Entities":  "僵尸速度、感知、生成密度与血月敌人。",
	"World":     "血月周期、空投、昼夜长度与地图信息。",
	"Resources": "搜刮阶段、各类物资丰度、采集与产出。",
	"Crafting":  "制作速度、工作台与设施产出。",
	"Traders":   "商人营业、价格与商品丰度。",
	"Tasks":     "任务与挑战的开关和数量。",
	"Misc":      "载具、电力与搞怪选项。",
}

// RenderSandbox 把当前沙盒代码渲染成分组视图。code 为空时视图可用但全部取默认值。
func (m *SandboxMeta) RenderSandbox(code string) (SandboxView, error) {
	values, err := DecodeSandboxCode(code)
	if err != nil {
		return SandboxView{}, err
	}
	groups := make([]sandboxGroupCopy, 0, len(m.Categories))
	for _, category := range m.Categories {
		groups = append(groups, sandboxGroupCopy{
			key:         category.Key,
			title:       category.Title,
			description: sandboxGroupDescriptions[category.Key],
		})
	}
	index := make(map[string]int, len(groups))
	for position, group := range groups {
		index[group.key] = position
	}
	view := SandboxView{
		Available:   strings.TrimSpace(code) != "",
		Code:        strings.TrimSpace(code),
		CodeVersion: m.CodeVersion,
		GameVersion: m.GameVersion,
		Groups:      make([]SandboxGroupView, len(groups)),
	}
	for position, group := range groups {
		view.Groups[position] = SandboxGroupView{
			Key:         group.key,
			Title:       group.title,
			Description: group.description,
			Fields:      []SandboxFieldView{},
		}
	}
	for _, option := range m.Options {
		position, ok := index[option.Category]
		if !ok {
			continue
		}
		labels := m.Labels(option)
		valueIndex := option.DefaultIndex
		overridden := false
		if raw, exists := values[option.Index]; exists {
			valueIndex = raw
			overridden = true
			view.Overrides++
		}
		valuesView := make([]SandboxOptionValue, len(labels))
		for i, label := range labels {
			valuesView[i] = SandboxOptionValue{Index: i, Label: label}
		}
		view.Groups[position].Fields = append(view.Groups[position].Fields, SandboxFieldView{
			Key:          option.Key,
			Label:        option.Label,
			ValueIndex:   valueIndex,
			ValueText:    labels[valueIndex],
			DefaultIndex: option.DefaultIndex,
			DefaultText:  labels[option.DefaultIndex],
			Overridden:   overridden,
			Advanced:     option.Advanced,
			Values:       valuesView,
		})
	}
	return view, nil
}

// ApplySandboxChanges 在现有代码基础上应用改动，返回新的沙盒代码。
func (m *SandboxMeta) ApplySandboxChanges(code string, changes map[string]int) (string, error) {
	values, err := DecodeSandboxCode(code)
	if err != nil {
		return "", err
	}
	for key, value := range changes {
		option, ok := m.Option(key)
		if !ok {
			return "", apperr.Newf(apperr.CodeValidationFailed, "未知的沙盒选项 %s", key).
				WithField(key, "未收录的选项")
		}
		labels := m.Labels(option)
		if value < 0 || value >= len(labels) {
			return "", apperr.Newf(apperr.CodeValidationFailed, "「%s」的可选值只有 %d 项", option.Label, len(labels)).
				WithField(key, "取值超出范围")
		}
		values[option.Index] = value
	}
	return EncodeSandboxCode(values)
}

func alphaToIndex(value byte) (int, error) {
	value = byte(strings.ToUpper(string(value))[0])
	if value < 'A' || value > 'Z' {
		return 0, apperr.New(apperr.CodeConfigInvalid, "沙盒代码只能包含字母 A-Z")
	}
	return int(value - 'A'), nil
}

func alpha2ToIndex(value string) (int, error) {
	if len(value) != 2 {
		return 0, apperr.New(apperr.CodeConfigInvalid, "沙盒选项编号必须是 2 个字母")
	}
	first, err := alphaToIndex(value[0])
	if err != nil {
		return 0, err
	}
	second, err := alphaToIndex(value[1])
	if err != nil {
		return 0, err
	}
	return first*26 + second, nil
}

func indexToAlpha2(index int) string {
	return fmt.Sprintf("%c%c", 'A'+index/26, 'A'+index%26)
}
