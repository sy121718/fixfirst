package ui

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mygo-seo/internal/ai"
	"mygo-seo/internal/seoteam"
)

func setupSkillRoot(t *testing.T) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "geo")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	content := "---\nname: geo\ndescription: 示例技能\n---\n# 示例\n只做只读检查。\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MYGO_SEO_SKILLS_ROOT", root)
}

func TestBuildRoleToolsOnlyAllowsSelectedSkills(t *testing.T) {
	setupSkillRoot(t)
	tools, err := buildRoleTools([]string{"geo"}, []string{toolUseSkill, toolListSkills}, nil)
	if err != nil || len(tools) != 2 {
		t.Fatalf("tools = %+v, %v", tools, err)
	}
	use, ok := findTool(tools, toolUseSkill)
	if !ok {
		t.Fatal("缺少 use_skill")
	}
	body, err := use.Run(json.RawMessage(`{"name":"geo"}`))
	if err != nil || !strings.Contains(body, "只做只读检查") {
		t.Fatalf("技能正文 = %q, %v", body, err)
	}
	if _, err := use.Run(json.RawMessage(`{"name":"not-selected"}`)); err == nil {
		t.Fatal("未选技能不应被加载")
	}
	list, _ := findTool(tools, toolListSkills)
	text, err := list.Run(json.RawMessage(`{}`))
	if err != nil || !strings.Contains(text, "geo") {
		t.Fatalf("技能列表 = %q, %v", text, err)
	}
	if _, err := buildRoleTools(nil, []string{toolUseSkill}, nil); err == nil {
		t.Fatal("没有技能时 use_skill 应被拒绝")
	}
	if _, err := buildRoleTools(nil, []string{"unknown"}, nil); err == nil {
		t.Fatal("未知工具应被拒绝")
	}

	evidenceTools, err := buildRoleTools(nil, []string{toolGetEvidence}, map[string]string{"E1": "gsc：clicks=18"})
	if err != nil {
		t.Fatal(err)
	}
	get, _ := findTool(evidenceTools, toolGetEvidence)
	text, err = get.Run(json.RawMessage(`{"id":"E1"}`))
	if err != nil || !strings.Contains(text, "clicks=18") {
		t.Fatalf("证据工具 = %q, %v", text, err)
	}
	if _, err := get.Run(json.RawMessage(`{"id":"E9"}`)); err == nil {
		t.Fatal("未授权证据应被拒绝")
	}
	if got := roleToolEvidence("search", []seoteam.Evidence{
		{ID: "E1", Kind: "gsc", Summary: "clicks=18"}, {ID: "E2", Kind: "audit", Summary: "issues=3"},
	}); len(got) != 1 || got["E1"] == "" {
		t.Fatalf("搜索角色证据 = %+v", got)
	}
	if got := roleToolEvidence("review", []seoteam.Evidence{{ID: "E1", Kind: "gsc", Summary: "x"}}); len(got) != 0 {
		t.Fatal("复核员不应通过工具扩大证据白名单")
	}
}

func TestChatWithRoleToolsLoopsAndLogs(t *testing.T) {
	setupSkillRoot(t)
	tools, err := buildRoleTools([]string{"geo"}, []string{toolUseSkill}, nil)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var payload struct {
			Tools []map[string]any `json:"tools"`
		}
		_ = json.NewDecoder(r.Body).Decode(&payload)
		if len(payload.Tools) != 1 {
			t.Errorf("工具数量 = %d", len(payload.Tools))
		}
		w.Header().Set("Content-Type", "application/json")
		if calls == 1 {
			_, _ = io.WriteString(w, `{"model":"m","choices":[{"message":{"content":"","tool_calls":[{"id":"c1","type":"function","function":{"name":"use_skill","arguments":"{\"name\":\"geo\"}"}}]}}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"model":"m","choices":[{"message":{"content":"{\"findings\":[]}"}}],"usage":{"prompt_tokens":10,"completion_tokens":2}}`)
	}))
	defer srv.Close()
	client, err := ai.New(ai.Config{Backend: ai.BackendOpenAI, BaseURL: srv.URL, APIKey: "sk", ChatModel: "m"})
	if err != nil {
		t.Fatal(err)
	}
	result, logs, err := chatWithRoleTools(context.Background(), client, "系统", "用户", tools)
	if err != nil || result.Text != `{"findings":[]}` {
		t.Fatalf("result = %+v, %v", result, err)
	}
	if len(logs) != 1 || logs[0].Name != toolUseSkill || logs[0].Error != "" || !strings.Contains(logs[0].Result, "只做只读检查") {
		t.Fatalf("logs = %+v", logs)
	}
	if calls != 2 {
		t.Fatalf("调用次数 = %d", calls)
	}
}

func TestChatWithRoleToolsRejectsUnlistedTool(t *testing.T) {
	setupSkillRoot(t)
	tools, err := buildRoleTools([]string{"geo"}, []string{toolUseSkill}, nil)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"","tool_calls":[{"id":"c1","type":"function","function":{"name":"shell","arguments":"{}"}}]}}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"{\"findings\":[]}"}}]}`)
	}))
	defer srv.Close()
	client, err := ai.New(ai.Config{Backend: ai.BackendOpenAI, BaseURL: srv.URL, APIKey: "sk", ChatModel: "m"})
	if err != nil {
		t.Fatal(err)
	}
	result, logs, err := chatWithRoleTools(context.Background(), client, "系统", "用户", tools)
	if err != nil || result.Text != `{"findings":[]}` {
		t.Fatalf("result = %+v, %v", result, err)
	}
	if len(logs) != 1 || logs[0].Error == "" || logs[0].Name != "shell" {
		t.Fatalf("未授权工具应被记录为失败且不执行: %+v", logs)
	}
}
