// Package serveradmin 负责读写游戏的 Saves/serveradmin.xml，只处理白名单节点，
// 其余内容按原字节保留（包括注释与缩进），避免破坏游戏自己维护的文件。
package serveradmin

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Entry 是白名单条目；Group 为 true 表示 Steam 群组（steamID 是群组 ID）。
type Entry struct {
	Platform string `json:"platform"`
	SteamID  string `json:"steam_id"`
	Name     string `json:"name"`
	Group    bool   `json:"group"`
}

// Document 是 serveradmin.xml 的可编辑视图。
type Document struct {
	path    string
	raw     string
	exists  bool
	entries []Entry
}

var (
	openTagPattern   = regexp.MustCompile(`(?i)<whitelist\b[^>]*>`)
	closeTag         = "</whitelist>"
	elementPattern   = regexp.MustCompile(`(?is)<(user|group)\b([^>]*)/?>`)
	attributePattern = regexp.MustCompile(`(?i)([a-z_]+)\s*=\s*"([^"]*)"`)
)

// PathFor 返回给定 Saves 目录下的 serveradmin.xml 路径。
func PathFor(savesDir string) string {
	return filepath.Join(savesDir, "serveradmin.xml")
}

// Load 读取 serveradmin.xml；文件不存在时返回 exists=false 的空文档。
func Load(path string) (*Document, error) {
	document := &Document{path: path}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return document, nil
		}
		return nil, err
	}
	document.raw = string(data)
	document.exists = true
	document.entries = parseWhitelist(document.raw)
	return document, nil
}

func (d *Document) Path() string { return d.path }
func (d *Document) Exists() bool { return d.exists }
func (d *Document) Entries() []Entry {
	result := make([]Entry, len(d.entries))
	copy(result, d.entries)
	return result
}

// Add 追加一条白名单；已存在时返回 false。
func (d *Document) Add(entry Entry) (bool, error) {
	if !d.exists {
		return false, fmt.Errorf("游戏还没有生成 serveradmin.xml，请先启动过一次服务端")
	}
	if d.Has(entry.SteamID) {
		return false, nil
	}
	if entry.Platform == "" {
		entry.Platform = DetectPlatform(entry.SteamID)
	}
	start, end, ok := whitelistRange(d.raw)
	if !ok {
		return false, fmt.Errorf("serveradmin.xml 里没有 <whitelist> 节点，无法写入白名单")
	}
	indent := detectIndent(d.raw[start:end])
	lineStart := strings.LastIndex(d.raw[:end], "\n") + 1
	if lineStart < start {
		lineStart = start
	}
	line := indent + formatElement(entry) + "\n"
	d.raw = d.raw[:lineStart] + line + d.raw[lineStart:]
	d.entries = parseWhitelist(d.raw)
	return true, nil
}

// Remove 移除一条白名单，返回是否真的删除了内容。
func (d *Document) Remove(steamID string) (bool, error) {
	if !d.exists {
		return false, fmt.Errorf("游戏还没有生成 serveradmin.xml")
	}
	start, end, ok := whitelistRange(d.raw)
	if !ok {
		return false, nil
	}
	section := d.raw[start:end]
	pattern := regexp.MustCompile(`(?i)(?m)^[ \t]*<(user|group)\b[^>]*(userid|steamid)="` + regexp.QuoteMeta(steamID) + `"[^>]*/>[ \t]*\r?\n?`)
	cleaned := pattern.ReplaceAllString(section, "")
	if cleaned == section {
		return false, nil
	}
	d.raw = d.raw[:start] + cleaned + d.raw[end:]
	d.entries = parseWhitelist(d.raw)
	return true, nil
}

// Has 判断白名单里是否已有该 ID。
func (d *Document) Has(steamID string) bool {
	for _, entry := range d.entries {
		if entry.SteamID == steamID {
			return true
		}
	}
	return false
}

// Save 原子写回文件，并保留一份 .bak 备份。
func (d *Document) Save() error {
	if !d.exists {
		return fmt.Errorf("serveradmin.xml 不存在，拒绝创建")
	}
	mode := os.FileMode(0o644)
	if info, err := os.Stat(d.path); err == nil {
		mode = info.Mode().Perm()
		_ = os.WriteFile(d.path+".bak", []byte(readOrEmpty(d.path)), mode)
	}
	temp := d.path + ".tmp"
	if err := os.WriteFile(temp, []byte(d.raw), mode); err != nil {
		return err
	}
	return os.Rename(temp, d.path)
}

func parseWhitelist(raw string) []Entry {
	start, end, ok := whitelistRange(raw)
	if !ok {
		return nil
	}
	section := raw[start:end]
	matches := elementPattern.FindAllStringSubmatch(section, -1)
	entries := make([]Entry, 0, len(matches))
	for _, match := range matches {
		attributes := parseAttributes(match[2])
		entry := Entry{
			Platform: attributes["platform"],
			SteamID:  firstNonEmpty(attributes["userid"], attributes["steamid"]),
			Name:     attributes["name"],
			Group:    strings.EqualFold(match[1], "group"),
		}
		if entry.SteamID == "" {
			continue
		}
		entries = append(entries, entry)
	}
	return entries
}

func whitelistRange(raw string) (int, int, bool) {
	open := openTagPattern.FindStringIndex(raw)
	if open == nil {
		return 0, 0, false
	}
	rest := raw[open[1]:]
	closeOffset := strings.Index(strings.ToLower(rest), closeTag)
	if closeOffset < 0 {
		return 0, 0, false
	}
	return open[1], open[1] + closeOffset, true
}

func parseAttributes(raw string) map[string]string {
	result := make(map[string]string, 4)
	for _, match := range attributePattern.FindAllStringSubmatch(raw, -1) {
		result[strings.ToLower(match[1])] = strings.TrimSpace(match[2])
	}
	return result
}

func detectIndent(section string) string {
	for _, line := range strings.Split(section, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "<user") || strings.HasPrefix(trimmed, "<group") {
			return line[:len(line)-len(strings.TrimLeft(line, " \t"))]
		}
	}
	return "    "
}

func formatElement(entry Entry) string {
	tag := "user"
	if entry.Group {
		tag = "group"
	}
	builder := strings.Builder{}
	builder.WriteString("<")
	builder.WriteString(tag)
	builder.WriteString(` platform="`)
	builder.WriteString(escape(entry.Platform))
	builder.WriteString(`" userid="`)
	builder.WriteString(escape(entry.SteamID))
	builder.WriteString(`"`)
	if entry.Name != "" {
		builder.WriteString(` name="`)
		builder.WriteString(escape(entry.Name))
		builder.WriteString(`"`)
	}
	builder.WriteString(" />")
	return builder.String()
}

func escape(value string) string {
	replacer := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	return replacer.Replace(value)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func readOrEmpty(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}

// DetectPlatform 按 ID 形态推断平台：17 位数字视为 Steam，32 位十六进制视为 EOS。
func DetectPlatform(id string) string {
	if len(id) == 17 && isDigits(id) {
		return "Steam"
	}
	if len(id) == 32 && isHex(id) {
		return "EOS"
	}
	return "Steam"
}

func isDigits(value string) bool {
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return value != ""
}

func isHex(value string) bool {
	for _, char := range value {
		switch {
		case char >= '0' && char <= '9':
		case char >= 'a' && char <= 'f':
		case char >= 'A' && char <= 'F':
		default:
			return false
		}
	}
	return value != ""
}
