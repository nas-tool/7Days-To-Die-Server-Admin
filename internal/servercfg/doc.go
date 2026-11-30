package servercfg

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"sort"
	"strings"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
)

const maxConfigSize = 5 << 20

type Entry struct {
	Key      string
	Value    string
	Line     int
	ValStart int
	ValEnd   int
	Quoted   bool
}

type Document struct {
	Path       string
	Bytes      []byte
	Hash       string
	Entries    map[string]Entry
	Order      []string
	Duplicates []string
}

func Hash(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func Parse(raw []byte) (*Document, error) {
	if len(raw) > maxConfigSize {
		return nil, apperr.New(apperr.CodeValidationFailed, "配置文件体积异常")
	}
	document := &Document{
		Bytes:   raw,
		Hash:    Hash(raw),
		Entries: make(map[string]Entry),
	}
	if err := document.scan(); err != nil {
		return nil, err
	}
	return document, nil
}

func Load(path string) (*Document, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeNotFound, "配置文件不存在", err).WithField("config", path)
	}
	if info.Size() > maxConfigSize {
		return nil, apperr.New(apperr.CodeValidationFailed, "配置文件体积异常").WithField("config", path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "读取配置文件失败", err).WithField("config", path)
	}
	document, err := Parse(raw)
	if err != nil {
		return nil, err
	}
	document.Path = path
	return document, nil
}

func (d *Document) Get(key string) (string, bool) {
	entry, ok := d.Entries[key]
	if !ok {
		return "", false
	}
	return entry.Value, true
}

func (d *Document) Values() map[string]string {
	values := make(map[string]string, len(d.Entries))
	for key, entry := range d.Entries {
		values[key] = entry.Value
	}
	return values
}

func (d *Document) scan() error {
	raw := d.Bytes
	line := 1
	for i := 0; i < len(raw); {
		switch {
		case raw[i] == '\n':
			line++
			i++
		case hasPrefixAt(raw, i, "<!--"):
			end := indexFrom(raw, i+4, "-->")
			if end < 0 {
				return apperr.New(apperr.CodeValidationFailed, "配置文件中的注释未闭合")
			}
			line += strings.Count(string(raw[i:end]), "\n")
			i = end + 3
		case hasPropertyAt(raw, i):
			entry, next, err := parseProperty(raw, i, line)
			if err != nil {
				return err
			}
			line += strings.Count(string(raw[i:next]), "\n")
			if entry.Key != "" {
				if _, exists := d.Entries[entry.Key]; exists {
					d.Duplicates = append(d.Duplicates, entry.Key)
				} else if entry.Quoted {
					d.Entries[entry.Key] = entry
					d.Order = append(d.Order, entry.Key)
				}
			}
			if next <= i {
				next = i + 1
			}
			i = next
		default:
			i++
		}
	}
	sort.Strings(d.Duplicates)
	return nil
}

func (d *Document) Patch(changes map[string]string, expectedHash string) ([]byte, bool, error) {
	if len(changes) == 0 {
		return d.Bytes, false, nil
	}
	if expectedHash != "" && expectedHash != d.Hash {
		return nil, false, apperr.New(apperr.CodeConfigStale, "配置文件已被外部修改，请刷新后重试").
			WithDetails(map[string]any{"current_hash": d.Hash})
	}
	for _, duplicate := range d.Duplicates {
		if _, touched := changes[duplicate]; touched {
			return nil, false, apperr.New(apperr.CodeConfigInvalid, "配置项存在重复定义，请先手工去重").
				WithDetails(map[string]any{"key": duplicate})
		}
	}

	type edit struct {
		start int
		end   int
		text  string
	}
	var edits []edit
	var appendKeys []string
	changed := false
	keys := make([]string, 0, len(changes))
	for key := range changes {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		value := changes[key]
		entry, exists := d.Entries[key]
		if !exists {
			appendKeys = append(appendKeys, key)
			continue
		}
		if entry.Value == value {
			continue
		}
		edits = append(edits, edit{start: entry.ValStart, end: entry.ValEnd, text: escapeAttribute(value)})
		changed = true
	}

	sort.Slice(edits, func(i, j int) bool {
		return edits[i].start > edits[j].start
	})
	patched := make([]byte, len(d.Bytes))
	copy(patched, d.Bytes)
	for _, item := range edits {
		next := make([]byte, 0, len(patched)-(item.end-item.start)+len(item.text))
		next = append(next, patched[:item.start]...)
		next = append(next, item.text...)
		next = append(next, patched[item.end:]...)
		patched = next
	}

	if len(appendKeys) > 0 {
		appended, err := d.appendProperties(patched, appendKeys, changes)
		if err != nil {
			return nil, false, err
		}
		patched = appended
		changed = true
	}
	return patched, changed, nil
}

func (d *Document) appendProperties(raw []byte, keys []string, changes map[string]string) ([]byte, error) {
	closing := indexFrom(raw, 0, "</ServerSettings>")
	if closing < 0 {
		return nil, apperr.New(apperr.CodeConfigInvalid, "配置文件中缺少 ServerSettings 根节点结束标签")
	}
	newline := "\n"
	if strings.Contains(string(raw), "\r\n") {
		newline = "\r\n"
	}
	indent := "\t"
	if len(d.Order) > 0 {
		last := d.Entries[d.Order[len(d.Order)-1]]
		if lineStart := lastLineStart(raw, last.ValStart); lineStart >= 0 {
			prefix := string(raw[lineStart:])
			if idx := strings.Index(prefix, "<"); idx > 0 {
				candidate := prefix[:idx]
				if strings.Trim(candidate, " \t") == "" {
					indent = candidate
				}
			}
		}
	}
	var builder strings.Builder
	for _, key := range keys {
		builder.WriteString(indent)
		builder.WriteString(`<property name="`)
		builder.WriteString(escapeAttribute(key))
		builder.WriteString(`" value="`)
		builder.WriteString(escapeAttribute(changes[key]))
		builder.WriteString(`"/>`)
		builder.WriteString(newline)
	}
	block := builder.String()
	position := closing
	if position > 0 && raw[position-1] != '\n' {
		block = newline + block
	}
	result := make([]byte, 0, len(raw)+len(block))
	result = append(result, raw[:position]...)
	result = append(result, block...)
	result = append(result, raw[position:]...)
	return result, nil
}

func lastLineStart(raw []byte, index int) int {
	if index <= 0 || index > len(raw) {
		return -1
	}
	for i := index - 1; i >= 0; i-- {
		if raw[i] == '\n' {
			return i + 1
		}
	}
	return 0
}

func hasPrefixAt(raw []byte, index int, prefix string) bool {
	if index+len(prefix) > len(raw) {
		return false
	}
	return string(raw[index:index+len(prefix)]) == prefix
}

func hasPropertyAt(raw []byte, index int) bool {
	if index+9 > len(raw) {
		return false
	}
	if !strings.EqualFold(string(raw[index:index+9]), "<property") {
		return false
	}
	if index+9 == len(raw) {
		return true
	}
	next := raw[index+9]
	return next == ' ' || next == '\t' || next == '\n' || next == '\r' || next == '>' || next == '/'
}

func indexFrom(raw []byte, start int, needle string) int {
	if start >= len(raw) {
		return -1
	}
	offset := strings.Index(string(raw[start:]), needle)
	if offset < 0 {
		return -1
	}
	return start + offset
}

func parseProperty(raw []byte, start, line int) (Entry, int, error) {
	entry := Entry{Line: line}
	i := start + len("<property")
	for {
		for i < len(raw) && isSpace(raw[i]) {
			i++
		}
		if i >= len(raw) {
			return entry, i, apperr.New(apperr.CodeConfigInvalid, "配置项标签未闭合")
		}
		if raw[i] == '>' {
			return entry, i + 1, nil
		}
		if raw[i] == '/' && i+1 < len(raw) && raw[i+1] == '>' {
			return entry, i + 2, nil
		}
		nameStart := i
		for i < len(raw) && raw[i] != '=' && !isSpace(raw[i]) && raw[i] != '>' && raw[i] != '/' {
			i++
		}
		name := string(raw[nameStart:i])
		for i < len(raw) && isSpace(raw[i]) {
			i++
		}
		if i >= len(raw) {
			return entry, i, apperr.New(apperr.CodeConfigInvalid, "配置项属性未闭合")
		}
		if raw[i] != '=' {
			continue
		}
		i++
		for i < len(raw) && isSpace(raw[i]) {
			i++
		}
		if i >= len(raw) {
			return entry, i, apperr.New(apperr.CodeConfigInvalid, "配置项属性值缺失")
		}
		quote := raw[i]
		if quote != '"' && quote != '\'' {
			valueStart := i
			for i < len(raw) && !isSpace(raw[i]) && raw[i] != '>' && raw[i] != '/' {
				i++
			}
			if strings.EqualFold(name, "name") {
				entry.Key = string(raw[valueStart:i])
			}
			continue
		}
		i++
		valueStart := i
		for i < len(raw) && raw[i] != quote {
			i++
		}
		if i >= len(raw) {
			return entry, i, apperr.New(apperr.CodeConfigInvalid, "配置项属性值未闭合")
		}
		valueEnd := i
		i++
		switch {
		case strings.EqualFold(name, "name"):
			entry.Key = string(raw[valueStart:valueEnd])
		case strings.EqualFold(name, "value"):
			entry.Value = string(raw[valueStart:valueEnd])
			entry.ValStart = valueStart
			entry.ValEnd = valueEnd
			entry.Quoted = true
		}
	}
}

func isSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

func escapeAttribute(value string) string {
	replacer := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		"'", "&apos;",
	)
	return replacer.Replace(value)
}
