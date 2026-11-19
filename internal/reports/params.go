package reports

import (
	"encoding/json"
	"fmt"
	"strconv"
)

// Params 是报告的原始参数对象；读取时按冻结 schema 的类型解释。
type Params map[string]json.RawMessage

// ParseParams 解析参数对象；空输入视为 {}。
func ParseParams(raw json.RawMessage) (Params, error) {
	if len(raw) == 0 {
		return Params{}, nil
	}
	var params Params
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil, fmt.Errorf("参数必须是 JSON 对象: %w", err)
	}
	if params == nil {
		return Params{}, nil
	}
	return params, nil
}

// String 读取字符串参数。
func (p Params) String(key string) (string, bool) {
	raw, ok := p[key]
	if !ok {
		return "", false
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", false
	}
	return value, true
}

// RequiredString 读取必填字符串。
func (p Params) RequiredString(key string) (string, error) {
	value, ok := p.String(key)
	if !ok || value == "" {
		return "", fmt.Errorf("缺少必填参数 %s", key)
	}
	return value, nil
}

// Int 读取整数参数；缺失时返回默认值。
func (p Params) Int(key string, fallback int) (int, error) {
	raw, ok := p[key]
	if !ok {
		return fallback, nil
	}
	var number json.Number
	if err := json.Unmarshal(raw, &number); err != nil {
		return 0, fmt.Errorf("参数 %s 必须是整数", key)
	}
	value, err := strconv.Atoi(number.String())
	if err != nil {
		return 0, fmt.Errorf("参数 %s 必须是整数", key)
	}
	return value, nil
}

// Bool 读取布尔参数；缺失时返回默认值。
func (p Params) Bool(key string, fallback bool) (bool, error) {
	raw, ok := p[key]
	if !ok {
		return fallback, nil
	}
	var value bool
	if err := json.Unmarshal(raw, &value); err != nil {
		return false, fmt.Errorf("参数 %s 必须是布尔值", key)
	}
	return value, nil
}

// Strings 读取字符串数组参数。
func (p Params) Strings(key string) ([]string, error) {
	raw, ok := p[key]
	if !ok {
		return nil, nil
	}
	var values []string
	if err := json.Unmarshal(raw, &values); err != nil {
		return nil, fmt.Errorf("参数 %s 必须是字符串数组", key)
	}
	return values, nil
}
