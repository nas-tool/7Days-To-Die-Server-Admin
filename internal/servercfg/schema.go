package servercfg

import (
	"embed"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/nas-tool/7Days-To-Die-Server-Admin/internal/apperr"
)

//go:embed schema.json
var schemaFS embed.FS

type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type Field struct {
	Key             string   `json:"key"`
	Group           string   `json:"group"`
	Label           string   `json:"label"`
	Type            string   `json:"type"`
	Min             *float64 `json:"min,omitempty"`
	Max             *float64 `json:"max,omitempty"`
	MultipleOf      *float64 `json:"multiple_of,omitempty"`
	MaxLength       int      `json:"max_length,omitempty"`
	Options         []Option `json:"options,omitempty"`
	Description     string   `json:"description"`
	RestartRequired bool     `json:"restart_required"`
	Advanced        bool     `json:"advanced"`
}

type Group struct {
	Key         string `json:"key"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Collapsed   bool   `json:"collapsed"`
}

type Schema struct {
	Version string  `json:"version"`
	Groups  []Group `json:"groups"`
	Fields  []Field `json:"fields"`
}

var cachedSchema *Schema

func LoadSchema() (*Schema, error) {
	if cachedSchema != nil {
		return cachedSchema, nil
	}
	raw, err := schemaFS.ReadFile("schema.json")
	if err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "读取配置字段定义失败", err)
	}
	var schema Schema
	if err := json.Unmarshal(raw, &schema); err != nil {
		return nil, apperr.Wrap(apperr.CodeInternal, "解析配置字段定义失败", err)
	}
	cachedSchema = &schema
	return cachedSchema, nil
}

func (s *Schema) Field(key string) (Field, bool) {
	for _, field := range s.Fields {
		if field.Key == key {
			return field, true
		}
	}
	return Field{}, false
}

func (s *Schema) Group(key string) (Group, bool) {
	for _, group := range s.Groups {
		if group.Key == key {
			return group, true
		}
	}
	return Group{}, false
}

func (s *Schema) Validate(values map[string]string) error {
	fields := map[string]string{}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		field, known := s.Field(key)
		if !known {
			fields[key] = "未收录的配置项"
			continue
		}
		if err := validateField(field, values[key]); err != nil {
			fields[key] = err.Error()
		}
	}
	if len(fields) > 0 {
		return apperr.New(apperr.CodeConfigInvalid, "配置项校验未通过").WithDetails(map[string]any{"fields": fields})
	}
	return nil
}

func validateField(field Field, raw string) error {
	switch field.Type {
	case "number":
		value, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
		if err != nil {
			return fmt.Errorf("%s 必须是数字", field.Label)
		}
		if field.Min != nil && value < *field.Min {
			return fmt.Errorf("%s 不能小于 %s", field.Label, formatNumber(*field.Min))
		}
		if field.Max != nil && value > *field.Max {
			return fmt.Errorf("%s 不能大于 %s", field.Label, formatNumber(*field.Max))
		}
		if field.MultipleOf != nil && *field.MultipleOf > 0 {
			remainder := value - *field.MultipleOf*float64(int64(value / *field.MultipleOf))
			if remainder < 0 {
				remainder = -remainder
			}
			if remainder > 0.0001 {
				return fmt.Errorf("%s 必须是 %s 的倍数", field.Label, formatNumber(*field.MultipleOf))
			}
		}
	case "bool":
		if raw != "true" && raw != "false" {
			return fmt.Errorf("%s 只能是 true 或 false", field.Label)
		}
	case "enum":
		matched := false
		for _, option := range field.Options {
			if option.Value == raw {
				matched = true
				break
			}
		}
		if !matched {
			return fmt.Errorf("%s 取值不在允许范围内", field.Label)
		}
	case "string", "password", "path":
		if field.MaxLength > 0 && len([]rune(raw)) > field.MaxLength {
			return fmt.Errorf("%s 长度不能超过 %d 个字符", field.Label, field.MaxLength)
		}
	}
	return nil
}

func formatNumber(value float64) string {
	if value == float64(int64(value)) {
		return strconv.FormatInt(int64(value), 10)
	}
	return strconv.FormatFloat(value, 'f', -1, 64)
}

type FieldView struct {
	Key             string   `json:"key"`
	Label           string   `json:"label"`
	Type            string   `json:"type"`
	Value           string   `json:"value"`
	Present         bool     `json:"present"`
	InvalidReason   string   `json:"invalid_reason,omitempty"`
	Min             *float64 `json:"min,omitempty"`
	Max             *float64 `json:"max,omitempty"`
	MultipleOf      *float64 `json:"multiple_of,omitempty"`
	MaxLength       int      `json:"max_length,omitempty"`
	Options         []Option `json:"options,omitempty"`
	Description     string   `json:"description"`
	RestartRequired bool     `json:"restart_required"`
	Advanced        bool     `json:"advanced"`
}

type GroupView struct {
	Key         string      `json:"key"`
	Title       string      `json:"title"`
	Description string      `json:"description"`
	Collapsed   bool        `json:"collapsed"`
	Fields      []FieldView `json:"fields"`
}

type UnknownField struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

func (s *Schema) Render(document *Document) ([]GroupView, []UnknownField) {
	values := document.Values()
	groups := make([]GroupView, 0, len(s.Groups))
	for _, group := range s.Groups {
		groups = append(groups, GroupView{
			Key:         group.Key,
			Title:       group.Title,
			Description: group.Description,
			Collapsed:   group.Collapsed,
			Fields:      []FieldView{},
		})
	}
	index := make(map[string]int, len(groups))
	for i, group := range groups {
		index[group.Key] = i
	}
	known := make(map[string]struct{}, len(s.Fields))
	for _, field := range s.Fields {
		known[field.Key] = struct{}{}
		position, ok := index[field.Group]
		if !ok {
			continue
		}
		value, present := values[field.Key]
		invalidReason := ""
		if present {
			if err := validateField(field, value); err != nil {
				invalidReason = err.Error()
			}
		}
		groups[position].Fields = append(groups[position].Fields, FieldView{
			Key:             field.Key,
			Label:           field.Label,
			Type:            field.Type,
			Value:           value,
			Present:         present,
			InvalidReason:   invalidReason,
			Min:             field.Min,
			Max:             field.Max,
			MultipleOf:      field.MultipleOf,
			MaxLength:       field.MaxLength,
			Options:         field.Options,
			Description:     field.Description,
			RestartRequired: field.RestartRequired,
			Advanced:        field.Advanced,
		})
	}
	unknown := make([]UnknownField, 0)
	for _, key := range document.Order {
		if _, ok := known[key]; ok {
			continue
		}
		unknown = append(unknown, UnknownField{Key: key, Value: values[key]})
	}
	return groups, unknown
}
