package reports

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// schemaNode 覆盖报告输入 schema 实际使用的 JSON Schema 子集。
type schemaNode struct {
	Type                 string                `json:"type"`
	Required             []string              `json:"required"`
	Properties           map[string]schemaNode `json:"properties"`
	AdditionalProperties *bool                 `json:"additionalProperties"`
	Items                *schemaNode           `json:"items"`
	Minimum              *float64              `json:"minimum"`
	Maximum              *float64              `json:"maximum"`
	ExclusiveMinimum     *float64              `json:"exclusiveMinimum"`
	MinLength            *int                  `json:"minLength"`
	MaxLength            *int                  `json:"maxLength"`
	MinItems             *int                  `json:"minItems"`
	MaxItems             *int                  `json:"maxItems"`
	Enum                 []any                 `json:"enum"`
	Const                *any                  `json:"const"`
	AnyOf                []schemaNode          `json:"anyOf"`
	Pattern              string                `json:"pattern"`
	Format               string                `json:"format"`
}

// ValidateParams 校验报告参数是否符合冻结输入 schema。
func ValidateParams(spec ReportSpec, raw json.RawMessage) error {
	if len(raw) == 0 {
		raw = json.RawMessage(`{}`)
	}
	var schema schemaNode
	if err := json.Unmarshal(spec.InputSchema, &schema); err != nil {
		return fmt.Errorf("报告 %s 的输入 schema 非法: %w", spec.ID, err)
	}
	var value any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return fmt.Errorf("参数不是合法 JSON: %w", err)
	}
	if err := validateValue(schema, value, ""); err != nil {
		return fmt.Errorf("报告 %s 参数校验失败: %w", spec.ID, err)
	}
	return nil
}

func validateValue(schema schemaNode, value any, path string) error {
	if len(schema.AnyOf) > 0 {
		var errs []string
		for _, branch := range schema.AnyOf {
			if err := validateValue(branch, value, path); err == nil {
				return nil
			} else {
				errs = append(errs, err.Error())
			}
		}
		return fmt.Errorf("%s 不匹配任何允许的形式（%s）", displayPath(path), strings.Join(errs, "; "))
	}
	if schema.Const != nil && !jsonEqual(*schema.Const, value) {
		return fmt.Errorf("%s 必须等于 %v", displayPath(path), *schema.Const)
	}
	if len(schema.Enum) > 0 {
		matched := false
		for _, allowed := range schema.Enum {
			if jsonEqual(allowed, value) {
				matched = true
				break
			}
		}
		if !matched {
			return fmt.Errorf("%s 必须是 %v 之一", displayPath(path), schema.Enum)
		}
	}
	switch schema.Type {
	case "object":
		obj, ok := value.(map[string]any)
		if !ok {
			return fmt.Errorf("%s 必须是对象", displayPath(path))
		}
		for _, key := range schema.Required {
			if _, exists := obj[key]; !exists {
				return fmt.Errorf("%s 缺少必填字段 %s", displayPath(path), key)
			}
		}
		for key, child := range obj {
			prop, exists := schema.Properties[key]
			if !exists {
				if schema.AdditionalProperties != nil && !*schema.AdditionalProperties {
					return fmt.Errorf("%s 不允许字段 %s", displayPath(path), key)
				}
				continue
			}
			if err := validateValue(prop, child, joinPath(path, key)); err != nil {
				return err
			}
		}
	case "array":
		items, ok := value.([]any)
		if !ok {
			return fmt.Errorf("%s 必须是数组", displayPath(path))
		}
		if schema.MinItems != nil && len(items) < *schema.MinItems {
			return fmt.Errorf("%s 至少需要 %d 项", displayPath(path), *schema.MinItems)
		}
		if schema.MaxItems != nil && len(items) > *schema.MaxItems {
			return fmt.Errorf("%s 最多允许 %d 项", displayPath(path), *schema.MaxItems)
		}
		if schema.Items != nil {
			for index, item := range items {
				if err := validateValue(*schema.Items, item, fmt.Sprintf("%s[%d]", path, index)); err != nil {
					return err
				}
			}
		}
	case "string":
		text, ok := value.(string)
		if !ok {
			return fmt.Errorf("%s 必须是字符串", displayPath(path))
		}
		length := utf8.RuneCountInString(text)
		if schema.MinLength != nil && length < *schema.MinLength {
			return fmt.Errorf("%s 长度不能小于 %d", displayPath(path), *schema.MinLength)
		}
		if schema.MaxLength != nil && length > *schema.MaxLength {
			return fmt.Errorf("%s 长度不能大于 %d", displayPath(path), *schema.MaxLength)
		}
		if schema.Pattern != "" {
			pattern := strings.ReplaceAll(schema.Pattern, "(?:", "(")
			re, err := regexp.Compile(pattern)
			if err == nil && !re.MatchString(text) {
				return fmt.Errorf("%s 格式不匹配", displayPath(path))
			}
		}
		if err := validateFormat(schema.Format, text); err != nil {
			return fmt.Errorf("%s %w", displayPath(path), err)
		}
	case "integer":
		number, ok := numberValue(value)
		if !ok || math.Trunc(number) != number {
			return fmt.Errorf("%s 必须是整数", displayPath(path))
		}
		if err := validateNumberRange(schema, number, path); err != nil {
			return err
		}
	case "number":
		number, ok := numberValue(value)
		if !ok {
			return fmt.Errorf("%s 必须是数字", displayPath(path))
		}
		if err := validateNumberRange(schema, number, path); err != nil {
			return err
		}
	case "boolean":
		if _, ok := value.(bool); !ok {
			return fmt.Errorf("%s 必须是布尔值", displayPath(path))
		}
	case "":
		// 无类型约束。
	default:
		return fmt.Errorf("%s 的 schema 类型 %s 未实现", displayPath(path), schema.Type)
	}
	return nil
}

func validateNumberRange(schema schemaNode, number float64, path string) error {
	if schema.Minimum != nil && number < *schema.Minimum {
		return fmt.Errorf("%s 不能小于 %v", displayPath(path), *schema.Minimum)
	}
	if schema.Maximum != nil && number > *schema.Maximum {
		return fmt.Errorf("%s 不能大于 %v", displayPath(path), *schema.Maximum)
	}
	if schema.ExclusiveMinimum != nil && number <= *schema.ExclusiveMinimum {
		return fmt.Errorf("%s 必须大于 %v", displayPath(path), *schema.ExclusiveMinimum)
	}
	return nil
}

func validateFormat(format, text string) error {
	switch format {
	case "date":
		if _, err := time.Parse("2006-01-02", text); err != nil {
			return fmt.Errorf("必须是 YYYY-MM-DD 日期")
		}
	case "uri":
		parsed, err := url.Parse(text)
		if err != nil || parsed.Scheme == "" {
			return fmt.Errorf("必须是绝对 URI")
		}
	}
	return nil
}

func numberValue(value any) (float64, bool) {
	switch typed := value.(type) {
	case json.Number:
		number, err := strconv.ParseFloat(typed.String(), 64)
		return number, err == nil
	case float64:
		return typed, true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	default:
		return 0, false
	}
}

func jsonEqual(a, b any) bool {
	left, errLeft := json.Marshal(a)
	right, errRight := json.Marshal(b)
	return errLeft == nil && errRight == nil && bytes.Equal(left, right)
}

func joinPath(parent, key string) string {
	if parent == "" {
		return key
	}
	return parent + "." + key
}

func displayPath(path string) string {
	if path == "" {
		return "参数"
	}
	return path
}
