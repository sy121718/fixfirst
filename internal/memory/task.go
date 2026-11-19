package memory

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"mygo-seo/internal/automation"
)

// EntryFromTask 把已完成任务沉淀为记忆；只保留结论摘要，不保存原始数据行。
func EntryFromTask(task automation.Task) (Entry, bool) {
	if task.Status != automation.StatusComplete || task.Result == nil {
		return Entry{}, false
	}
	parts := []string{
		fmt.Sprintf("工作流：%s", task.WorkflowTitle),
		fmt.Sprintf("站点：%s", task.SiteLabel),
		fmt.Sprintf("报告状态：%s", task.Result.Status),
	}
	if summary := summarizeResult(task.Result.Data); summary != "" {
		parts = append(parts, summary)
	}
	for _, evidence := range task.Evidence {
		if evidence.Label == "报告数据" {
			continue
		}
		parts = append(parts, evidence.Label+"："+evidence.Detail)
	}
	return Entry{
		Kind:   "memory",
		Title:  "任务记忆 · " + task.Title + " · " + task.SiteLabel,
		Text:   strings.Join(parts, "\n"),
		Source: "task:" + task.ID,
	}, true
}

// summarizeResult 汇总报告顶层字段与行数，不落地原始查询/页面行。
func summarizeResult(data json.RawMessage) string {
	if len(data) == 0 {
		return ""
	}
	var body map[string]any
	if err := json.Unmarshal(data, &body); err != nil {
		return ""
	}
	keys := make([]string, 0, len(body))
	for key := range body {
		if key == "rows" || key == "sources" {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		switch value := body[key].(type) {
		case []any:
			parts = append(parts, fmt.Sprintf("%s：%d 条", key, len(value)))
		case nil:
			parts = append(parts, key+"：未采集")
		default:
			parts = append(parts, fmt.Sprintf("%s：%v", key, value))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "结果摘要：" + strings.Join(parts, "；")
}
