package upstream

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	maxFields     = 32
	maxInputRunes = 16000
)

type Field struct {
	Name      string   `json:"name"`
	Label     string   `json:"label"`
	Type      string   `json:"type"`
	Required  bool     `json:"required"`
	Options   []string `json:"options"`
	Default   string   `json:"default"`
	MaxLength int64    `json:"max_length"`
}

var fieldName = regexp.MustCompile(`^[\pL\pN_-]{1,128}$`)

func parseFields(form []map[string]json.RawMessage) ([]Field, error) {
	if len(form) > maxFields {
		return nil, ErrUnsupported
	}
	fields := make([]Field, 0, len(form))
	seen := make(map[string]bool, len(form))
	for _, item := range form {
		if len(item) != 1 {
			return nil, ErrUnsupported
		}
		for kind, raw := range item {
			var spec struct {
				Variable  string
				Label     string
				Required  bool
				Options   []string
				Default   json.RawMessage
				MaxLength int64 `json:"max_length"`
			}
			if json.Unmarshal(raw, &spec) != nil || !fieldName.MatchString(spec.Variable) ||
				seen[spec.Variable] || spec.MaxLength < 0 {
				return nil, ErrUnsupported
			}
			seen[spec.Variable] = true
			f := Field{Name: spec.Variable, Label: strings.TrimSpace(spec.Label), Type: kind,
				Required: spec.Required, MaxLength: spec.MaxLength, Options: []string{}}
			if f.Label == "" {
				f.Label = f.Name
			}
			switch kind {
			case "text-input":
				f.Type = "text"
			case "paragraph", "number":
			case "select":
				if len(spec.Options) == 0 {
					return nil, ErrUnsupported
				}
				f.Options = spec.Options
			default:
				return nil, ErrUnsupported
			}
			if len(spec.Default) > 0 && json.Unmarshal(spec.Default, &f.Default) != nil {
				if f.Type != "number" {
					return nil, ErrUnsupported
				}
				f.Default = string(spec.Default)
			}
			if f.Default != "" {
				if _, err := f.value(f.Default); err != nil {
					return nil, ErrUnsupported
				}
			}
			fields = append(fields, f)
		}
	}
	return fields, nil
}

func (f Field) inputSize(s string) (int64, bool) {
	n := int64(utf8.RuneCountInString(s))
	return n, n <= maxInputRunes && (f.MaxLength == 0 || n <= f.MaxLength) &&
		utf8.ValidString(s) && !strings.ContainsRune(s, 0) && (!f.Required || strings.TrimSpace(s) != "")
}

func (f Field) value(s string) (any, error) {
	if _, ok := f.inputSize(s); !ok {
		return nil, ErrInputs
	}
	switch f.Type {
	case "text", "paragraph":
		return s, nil
	case "select":
		if slices.Contains(f.Options, s) {
			return s, nil
		}
	case "number":
		// Dify 数字字段使用 JSON 数字，保留原始十进制精度并拒绝 NaN、Inf 和溢出。
		number := json.Number(s)
		if _, err := number.Float64(); err == nil && json.Valid([]byte(s)) {
			return number, nil
		}
	}
	return nil, ErrInputs
}

// RemainingInputRunes 仅向工作台提供剩余字符数，不暴露固定参数。
func RemainingInputRunes(constants map[string]string) int64 {
	var remaining int64 = maxInputRunes
	for _, value := range constants {
		remaining -= int64(utf8.RuneCountInString(value))
	}
	return max(0, remaining)
}

// ValidateConstants 同时确保工作台至少能构造出一组合法参数。
func ValidateConstants(app App, fields []Field, values map[string]string) error {
	if _, err := buildInputs(app, Input{Fields: fields, Inputs: values}, true); err != nil {
		return err
	}
	remaining := RemainingInputRunes(values)
	for _, f := range fields {
		query := app.Kind == "workflow" && f.Name == "query"
		if _, fixed := values[f.Name]; fixed || (!query && !f.Required && f.Default == "") {
			continue
		}
		// 工作流 query 单独计数，但也必须有有效取值。
		minimum := f.minimumRunes()
		if minimum > maxInputRunes {
			return ErrInputs
		}
		if !query {
			remaining -= minimum
		}
	}
	if remaining < 0 {
		return ErrInputs
	}
	return nil
}

func (f Field) minimumRunes() int64 {
	if f.Type != "select" {
		return 1 // 文本可填单字，数字可填 0。
	}
	// 工作台会忽略空白值。选项已来自当前字段，无须逐项再次搜索整个选项列表。
	f.Required = true
	minimum := int64(maxInputRunes + 1)
	for _, option := range f.Options {
		if n, ok := f.inputSize(option); ok {
			minimum = min(minimum, n)
		}
	}
	return minimum
}

// ValidateInputs 在认领调用前校验固定值与用户输入的合并结果，不额外查询上游。
func ValidateInputs(app App, in Input) error {
	_, err := buildInputs(app, in, false)
	return err
}

func buildInputs(app App, in Input, constants bool) (map[string]any, error) {
	if len(in.Fields) > maxFields || len(in.Inputs) > len(in.Fields) {
		return nil, ErrInputs
	}
	if app.ExternalId != "" {
		if len(in.Fields) != 0 {
			return nil, ErrInputs
		}
		return nil, nil
	}
	out := make(map[string]any, len(in.Fields))
	// 旧版工作流没有同步表单，沿用 query。已同步的空表单应发送 {}。
	if in.Fields == nil && app.Kind == "workflow" && !constants {
		out["query"] = in.Query
	}
	provided, total := 0, 0
	for _, f := range in.Fields {
		value, ok := in.Inputs[f.Name]
		auto := app.Kind == "workflow" && f.Name == "query"
		if auto && ok {
			return nil, ErrInputs
		}
		if ok {
			provided++
		} else if constants {
			continue
		} else if auto {
			value = in.Query
		} else {
			value = f.Default
			if value == "" && !f.Required {
				continue
			}
		}
		v, err := f.value(value)
		if err != nil {
			return nil, err
		}
		if !auto {
			total += utf8.RuneCountInString(value)
		}
		out[f.Name] = v
	}
	if provided != len(in.Inputs) || total > maxInputRunes {
		return nil, ErrInputs
	}
	return out, nil
}
