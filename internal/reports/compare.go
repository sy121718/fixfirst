package reports

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

// CompareOptions 控制报告差分比较的归一化与容差。
type CompareOptions struct {
	// FloatTolerance 是数字比较的绝对容差；小于等于该值视为相等。
	FloatTolerance float64
	// SortArraysBy 以数组路径为键、元素字段为值排序；未配置的数组保持原顺序。
	SortArraysBy map[string]string
	// NormalizeTimes 将 RFC3339 时间字符串归一化为 UTC。
	NormalizeTimes bool
}

// CompareJSON 比较两份报告 JSON，返回实质差异；不忽略缺失、额外字段或类型变化。
func CompareJSON(want, got json.RawMessage, opts CompareOptions) error {
	wantValue, err := decodeNormalized(want, opts)
	if err != nil {
		return fmt.Errorf("期望值解析失败: %w", err)
	}
	gotValue, err := decodeNormalized(got, opts)
	if err != nil {
		return fmt.Errorf("实际值解析失败: %w", err)
	}
	var problems []string
	diffValue("", wantValue, gotValue, opts, &problems)
	if len(problems) > 0 {
		return fmt.Errorf("报告差分不一致:\n%s", strings.Join(problems, "\n"))
	}
	return nil
}

func decodeNormalized(raw json.RawMessage, opts CompareOptions) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	return normalizeValue("", value, opts), nil
}

func normalizeValue(path string, value any, opts CompareOptions) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, child := range typed {
			out[key] = normalizeValue(joinPath(path, key), child, opts)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for index, child := range typed {
			out[index] = normalizeValue(fmt.Sprintf("%s[%d]", path, index), child, opts)
		}
		if field, ok := opts.SortArraysBy[path]; ok && field != "" {
			sort.SliceStable(out, func(i, j int) bool {
				return sortKey(out[i], field) < sortKey(out[j], field)
			})
		}
		return out
	case string:
		if opts.NormalizeTimes {
			if parsed, ok := parseTimeString(typed); ok {
				return parsed.UTC().Format(time.RFC3339Nano)
			}
		}
		return typed
	default:
		return value
	}
}

func sortKey(value any, field string) string {
	obj, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	child, ok := obj[field]
	if !ok {
		return ""
	}
	encoded, err := json.Marshal(child)
	if err != nil {
		return ""
	}
	return string(encoded)
}

func parseTimeString(value string) (time.Time, bool) {
	layouts := []string{time.RFC3339Nano, time.RFC3339}
	for _, layout := range layouts {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

func diffValue(path string, want, got any, opts CompareOptions, problems *[]string) {
	if want == nil || got == nil {
		if want != got {
			*problems = append(*problems, fmt.Sprintf("%s: 期望 %v，实际 %v", displayPath(path), want, got))
		}
		return
	}
	switch wantTyped := want.(type) {
	case map[string]any:
		gotTyped, ok := got.(map[string]any)
		if !ok {
			*problems = append(*problems, fmt.Sprintf("%s: 类型不一致（对象 vs %T）", displayPath(path), got))
			return
		}
		for key, wantChild := range wantTyped {
			gotChild, exists := gotTyped[key]
			if !exists {
				*problems = append(*problems, fmt.Sprintf("%s: 缺少字段 %s", displayPath(path), key))
				continue
			}
			diffValue(joinPath(path, key), wantChild, gotChild, opts, problems)
		}
		for key := range gotTyped {
			if _, exists := wantTyped[key]; !exists {
				*problems = append(*problems, fmt.Sprintf("%s: 多出字段 %s", displayPath(path), key))
			}
		}
	case []any:
		gotTyped, ok := got.([]any)
		if !ok {
			*problems = append(*problems, fmt.Sprintf("%s: 类型不一致（数组 vs %T）", displayPath(path), got))
			return
		}
		if len(wantTyped) != len(gotTyped) {
			*problems = append(*problems, fmt.Sprintf("%s: 长度不一致（期望 %d，实际 %d）", displayPath(path), len(wantTyped), len(gotTyped)))
		}
		limit := len(wantTyped)
		if len(gotTyped) < limit {
			limit = len(gotTyped)
		}
		for index := 0; index < limit; index++ {
			diffValue(fmt.Sprintf("%s[%d]", path, index), wantTyped[index], gotTyped[index], opts, problems)
		}
	case json.Number:
		gotNumber, ok := got.(json.Number)
		if !ok {
			*problems = append(*problems, fmt.Sprintf("%s: 类型不一致（数字 vs %T）", displayPath(path), got))
			return
		}
		wantFloat, errWant := wantTyped.Float64()
		gotFloat, errGot := gotNumber.Float64()
		if errWant != nil || errGot != nil {
			*problems = append(*problems, fmt.Sprintf("%s: 数字解析失败", displayPath(path)))
			return
		}
		if !numbersEqual(wantFloat, gotFloat, opts.FloatTolerance) {
			*problems = append(*problems, fmt.Sprintf("%s: 数字不相等（期望 %v，实际 %v，容差 %g）",
				displayPath(path), wantFloat, gotFloat, opts.FloatTolerance))
		}
	default:
		if fmt.Sprint(want) != fmt.Sprint(got) {
			*problems = append(*problems, fmt.Sprintf("%s: 期望 %v，实际 %v", displayPath(path), want, got))
		}
	}
}

func numbersEqual(a, b, tolerance float64) bool {
	diff := a - b
	if diff < 0 {
		diff = -diff
	}
	return diff <= tolerance
}
