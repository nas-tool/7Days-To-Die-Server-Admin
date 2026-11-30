// Package gamecatalog 从游戏安装目录与 Telnet 回显中提取物品、指令清单。
package gamecatalog

import (
	"encoding/csv"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
)

// Item 是 `give` 可用的物品：Name 为指令要求的精确名称，Label 为本地化显示名。
type Item struct {
	Name  string `json:"name"`
	Label string `json:"label"`
}

// Command 是游戏控制台的一条指令。
type Command struct {
	Name        string   `json:"name"`
	Aliases     []string `json:"aliases,omitempty"`
	Description string   `json:"description"`
}

// helpLinePattern 匹配 `help` 输出里的指令行，例如 ` teleportplayer tele => Teleport a given player`。
var helpLinePattern = regexp.MustCompile(`^\s*([A-Za-z0-9_]+)((?:\s+[A-Za-z0-9_]+)*)\s*=>\s*(.*)$`)

// ParseItems 读取 items.xml，返回全部 `<item name="...">` 的物品名（去重、升序）。
func ParseItems(r io.Reader) ([]string, error) {
	decoder := xml.NewDecoder(r)
	seen := make(map[string]struct{}, 2048)
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "item" {
			continue
		}
		for _, attr := range start.Attr {
			if attr.Name.Local == "name" && attr.Value != "" {
				seen[attr.Value] = struct{}{}
			}
		}
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}

// ParseLocalization 读取 Localization.csv，只保留 keys 中的条目，优先取简体中文、其次英文。
func ParseLocalization(r io.Reader, keys map[string]struct{}) (map[string]string, error) {
	reader := csv.NewReader(r)
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	header, err := reader.Read()
	if err != nil {
		return nil, err
	}
	keyIndex, zhIndex, enIndex := -1, -1, -1
	for index, column := range header {
		switch strings.ToLower(strings.TrimSpace(column)) {
		case "key":
			keyIndex = index
		case "schinese":
			zhIndex = index
		case "english":
			enIndex = index
		}
	}
	if keyIndex < 0 {
		return nil, fmt.Errorf("Localization.csv 缺少 Key 列")
	}
	labels := make(map[string]string, len(keys))
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if keyIndex >= len(record) {
			continue
		}
		key := record[keyIndex]
		if _, ok := keys[key]; !ok {
			continue
		}
		label := fieldAt(record, zhIndex)
		if label == "" {
			label = fieldAt(record, enIndex)
		}
		if label == "" {
			continue
		}
		labels[key] = label
	}
	return labels, nil
}

// MergeItems 把物品名与本地化名合并成展示列表，缺失本地化时退化为物品名。
func MergeItems(names []string, labels map[string]string) []Item {
	items := make([]Item, 0, len(names))
	for _, name := range names {
		label := labels[name]
		if label == "" {
			label = name
		}
		items = append(items, Item{Name: name, Label: label})
	}
	return items
}

// ParseHelp 解析 `help` 输出，返回指令名、别名与一句话说明。
func ParseHelp(output string) []Command {
	result := make([]Command, 0, 256)
	index := make(map[string]int, 256)
	for _, raw := range strings.Split(output, "\n") {
		match := helpLinePattern.FindStringSubmatch(strings.TrimRight(raw, "\r"))
		if len(match) != 4 {
			continue
		}
		name := match[1]
		if name == "" {
			continue
		}
		// 多词且首字母大写的条目（如 `Dynamic mesh zz`）是内部调试指令，按单 token 调用无效，跳过。
		if len(match[2]) > 0 && name[0] >= 'A' && name[0] <= 'Z' {
			continue
		}
		if position, ok := index[name]; ok {
			if result[position].Description == "" {
				result[position].Description = strings.TrimSpace(match[3])
			}
			continue
		}
		index[name] = len(result)
		result = append(result, Command{
			Name:        name,
			Aliases:     strings.Fields(match[2]),
			Description: strings.TrimSpace(match[3]),
		})
	}
	sort.Slice(result, func(left, right int) bool { return result[left].Name < result[right].Name })
	return result
}

func fieldAt(record []string, index int) string {
	if index < 0 || index >= len(record) {
		return ""
	}
	return strings.TrimSpace(record[index])
}
