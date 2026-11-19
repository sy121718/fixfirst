// Package policy 负责参数规范化、审批匹配与金额校验。
package policy

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// HashParams 对参数做规范化 JSON 编码后取 SHA-256。
// 空参数视为 {}，字段顺序与空白不影响哈希。
func HashParams(raw json.RawMessage) (string, error) {
	normalized := []byte(`{}`)
	if len(raw) > 0 {
		var value any
		if err := json.Unmarshal(raw, &value); err != nil {
			return "", fmt.Errorf("参数不是合法 JSON: %w", err)
		}
		var err error
		normalized, err = json.Marshal(value)
		if err != nil {
			return "", fmt.Errorf("参数规范化失败: %w", err)
		}
	}
	sum := sha256.Sum256(normalized)
	return hex.EncodeToString(sum[:]), nil
}

// Target 从参数中提取审批绑定的对象标识。
func Target(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return ""
	}
	for _, key := range []string{"target", "url", "site", "domain"} {
		if value, ok := obj[key].(string); ok && value != "" {
			return value
		}
	}
	return ""
}
