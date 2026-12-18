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
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/ai"
	"mygo-seo/internal/airuntime"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/seoteam"
)

type fakeReportRunner struct {
	request contracts.Request
}

func (f *fakeReportRunner) RunReport(_ context.Context, req contracts.Request) (contracts.Result, error) {
	f.request = req
	return contracts.Result{Status: contracts.StatusComplete}, nil
}

func TestRoleReportToolsStayReadOnlyAndScopeBound(t *testing.T) {
	reports := &fakeReportRunner{}
	scope := contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 7, SiteID: 42}
	deps := roleToolDeps{Reports: reports, Scope: scope, SiteKey: "sc-domain:example.test", GA4Property: "properties/123", AllowReports: true}
	tools, err := buildRoleTools(nil, []string{toolListReports, toolRunReport}, deps)
	if err != nil || len(tools) != 2 {
		t.Fatalf("tools = %+v, %v", tools, err)
	}
	list, _ := findTool(tools, toolListReports)
	text, err := list.Run(context.Background(), json.RawMessage(`{}`))
	if err != nil || !strings.Contains(text, "quick-wins") || strings.Contains(text, "submit.") {
		t.Fatalf("报告列表 = %q, %v", text, err)
	}
	run, _ := findTool(tools, toolRunReport)
	if _, err := run.Run(context.Background(), json.RawMessage(`{"id":"submit.indexnow"}`)); err == nil {
		t.Fatal("非报告操作不应可执行")
	}
	if _, err := run.Run(context.Background(), json.RawMessage(`{"id":"quick-wins","params":{"days":28,"site":"https://evil.example","siteUrl":"https://evil.example","property":"properties/evil"}}`)); err != nil {
		t.Fatal(err)
	}
	if reports.request.Operation != "report.quick-wins" || reports.request.Scope != scope {
		t.Fatalf("报告请求 = %+v", reports.request)
	}
	var params map[string]any
	if json.Unmarshal(reports.request.Params, &params) != nil || params["site"] != "sc-domain:example.test" ||
		params["siteUrl"] != "sc-domain:example.test" || params["property"] != "sc-domain:example.test" || params["days"] != float64(28) {
		t.Fatalf("报告参数被模型覆盖或丢失: %s", reports.request.Params)
	}
	reviewTools, err := buildRoleTools(nil, []string{toolListReports, toolRunReport}, roleToolDeps{AllowReports: false})
	if err != nil || len(reviewTools) != 0 {
		t.Fatalf("复核员不应获得报告工具: %+v, %v", reviewTools, err)
	}
}

func TestCompressMessagesKeepsToolPairing(t *testing.T) {
	messages := []ai.ChatMessage{
		{Role: "system", Content: "规则"},
		{Role: "user", Content: "证据"},
		{Role: "assistant", ToolCalls: []ai.ChatToolCall{{ID: "c1", Name: "use_skill", Arguments: json.RawMessage(`{}`)}}},
		{Role: "tool", ToolCallID: "c1", Content: strings.Repeat("很长的工具结果", 2000)},
	}
	compressed, ok := airuntime.Compress(messages, nil, nil, 2000)
	if !ok || len(compressed) != 4 || compressed[3].ToolCallID != "c1" || len(compressed[3].Content) >= len(messages[3].Content) {
		t.Fatalf("压缩结果 = %+v ok=%t", compressed, ok)
	}
	if _, ok := airuntime.Compress(messages, nil, nil, 50); ok {
		t.Fatal("无法在预算内保留 system/user 与工具关联时应失败")
	}
}

func TestRoleMCPToolsGateWritesAndPaidResearch(t *testing.T) {
	reports := &fakeReportRunner{}
	scope := contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 7, SiteID: 42}
	tools, err := buildRoleTools(nil, []string{toolListMCP, toolRunMCP}, roleToolDeps{Reports: reports, Scope: scope, SiteKey: "sc-domain:example.test", GA4Property: "properties/123", AllowReports: true})
	if err != nil || len(tools) != 2 {
		t.Fatalf("tools = %+v, %v", tools, err)
	}
	list, _ := findTool(tools, toolListMCP)
	text, err := list.Run(context.Background(), json.RawMessage(`{}`))
	if err != nil || !strings.Contains(text, "seo_site_sparkline") || !strings.Contains(text, "seo_submit（需人工审批后执行") {
		t.Fatalf("MCP 列表 = %q, %v", text, err)
	}
	run, _ := findTool(tools, toolRunMCP)
	if _, err := run.Run(context.Background(), json.RawMessage(`{"name":"seo_site_sparkline","params":{"days":14,"site":"https://evil.example","siteUrl":"https://evil.example","property":"properties/evil"}}`)); err != nil {
		t.Fatal(err)
	}
	var readParams map[string]any
	if reports.request.Operation != "mcp.seo_site_sparkline" || reports.request.Scope != scope ||
		json.Unmarshal(reports.request.Params, &readParams) != nil || readParams["site"] != "sc-domain:example.test" ||
		readParams["siteUrl"] != "sc-domain:example.test" || readParams["property"] != "sc-domain:example.test" ||
		readParams["days"] != float64(14) {
		t.Fatalf("MCP 读取请求未锁定站点: %+v %s", reports.request, reports.request.Params)
	}
	if _, err := run.Run(context.Background(), json.RawMessage(`{"name":"seo_submit","params":{"action":"indexnow"}}`)); err == nil {
		t.Fatal("没有审批通道时写操作不能执行")
	}

	var approvedTool, approvedParams string
	approvedReports := &fakeReportRunner{}
	approved, err := buildRoleTools(nil, []string{toolRunMCP}, roleToolDeps{
		Reports: approvedReports, Scope: scope, SiteKey: "sc-domain:example.test", AllowReports: true,
		RequestApproval: func(_ context.Context, tool, params string) (bool, error) {
			approvedTool, approvedParams = tool, params
			return true, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	approvedRun, _ := findTool(approved, toolRunMCP)
	if _, err := approvedRun.Run(context.Background(), json.RawMessage(`{"name":"seo_submit","params":{"action":"indexnow","confirm":false}}`)); err != nil {
		t.Fatal(err)
	}
	if approvedTool != "seo_submit" || !strings.Contains(approvedParams, `"action":"indexnow"`) {
		t.Fatalf("审批内容 = %q %q", approvedTool, approvedParams)
	}
	if approvedReports.request.Operation != "mcp.seo_submit" || !strings.Contains(string(approvedReports.request.Params), `"confirm":true`) {
		t.Fatalf("批准后应按原参数执行: %+v %s", approvedReports.request, approvedReports.request.Params)
	}

	deniedReports := &fakeReportRunner{}
	denied, _ := buildRoleTools(nil, []string{toolRunMCP}, roleToolDeps{
		Reports: deniedReports, Scope: scope, SiteKey: "sc-domain:example.test", AllowReports: true,
		RequestApproval: func(context.Context, string, string) (bool, error) { return false, nil },
	})
	deniedRun, _ := findTool(denied, toolRunMCP)
	text, err = deniedRun.Run(context.Background(), json.RawMessage(`{"name":"seo_research","params":{}}`))
	if err != nil || !strings.Contains(text, "用户拒绝") || deniedReports.request.Operation != "" {
		t.Fatalf("拒绝后不应执行: %q %v %+v", text, err, deniedReports.request)
	}
}

func TestPinSiteParamsForGA4(t *testing.T) {
	params := map[string]json.RawMessage{
		"site":     json.RawMessage(`"https://evil.example"`),
		"siteUrl":  json.RawMessage(`"https://evil.example"`),
		"property": json.RawMessage(`"properties/evil"`),
		"kind":     json.RawMessage(`"ga4"`),
	}
	pinSiteParams(params, "sc-domain:example.test", "properties/123")
	var site, property string
	_ = json.Unmarshal(params["site"], &site)
	_ = json.Unmarshal(params["property"], &property)
	if site != "sc-domain:example.test" || property != "properties/123" {
		t.Fatalf("GA4 站点参数 = %s / %s", params["site"], params["property"])
	}
}

func TestClipToolTextKeepsUTF8(t *testing.T) {
	text := "中文中文中文"
	got := airuntime.ClipText(text, 4)
	if !utf8.ValidString(got) || got != "中…" {
		t.Fatalf("clipToolText = %q", got)
	}
	if got := airuntime.ClipText("abc", 10); got != "abc" {
		t.Fatalf("短文本不应截断: %q", got)
	}
}

func TestToolApprovalBrokerWaitsAndResolves(t *testing.T) {
	var broker toolApprovalBroker
	result := make(chan bool, 1)
	go func() {
		ok, err := broker.request(context.Background(), "搜索分析员", "sc-domain:example.test", "seo_submit", `{"action":"indexnow"}`)
		if err != nil {
			result <- false
			return
		}
		result <- ok
	}()
	deadline := time.Now().Add(2 * time.Second)
	for {
		waits := broker.list()
		if len(waits) == 1 {
			if waits[0].Tool != "seo_submit" || waits[0].Role != "搜索分析员" || !broker.resolve(waits[0].ID, true) {
				t.Fatalf("审批登记 = %+v", waits)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("审批未登记")
		}
		time.Sleep(time.Millisecond)
	}
	if ok := <-result; !ok {
		t.Fatal("批准后应返回 true")
	}
	if len(broker.list()) != 0 {
		t.Fatal("已处理的审批不应残留")
	}
}

func TestToolApprovalCardApproves(t *testing.T) {
	s := NewShell(Deps{})
	result := make(chan bool, 1)
	go func() {
		ok, _ := s.toolApprovals.request(context.Background(), "搜索分析员", "sc-domain:example.test", "seo_submit", `{"action":"indexnow"}`)
		result <- ok
	}()
	deadline := time.Now().Add(2 * time.Second)
	for len(s.toolApprovals.list()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("审批未登记")
		}
		time.Sleep(time.Millisecond)
	}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Children(func() { s.renderToolApprovals(c, c.Theme()) })
	}, 900, 600)
	tt.Frame()
	if !tt.HasText("seo_submit") || !tt.HasText("搜索分析员") || !tt.HasText(`{"action":"indexnow"}`) {
		t.Fatalf("审批卡缺少内容: %q", tt.Texts())
	}
	if err := tt.Click("批准并执行"); err != nil {
		t.Fatal(err)
	}
	if ok := <-result; !ok {
		t.Fatal("界面批准后应放行")
	}
	tt.Frame()
	if len(s.toolApprovals.list()) != 0 || tt.HasText("批准并执行") {
		t.Fatal("处理后审批卡应消失")
	}
}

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
	tools, err := buildRoleTools([]string{"geo"}, []string{toolUseSkill, toolListSkills}, roleToolDeps{})
	if err != nil || len(tools) != 2 {
		t.Fatalf("tools = %+v, %v", tools, err)
	}
	use, ok := findTool(tools, toolUseSkill)
	if !ok {
		t.Fatal("缺少 use_skill")
	}
	body, err := use.Run(context.Background(), json.RawMessage(`{"name":"geo"}`))
	if err != nil || !strings.Contains(body, "只做只读检查") {
		t.Fatalf("技能正文 = %q, %v", body, err)
	}
	if _, err := use.Run(context.Background(), json.RawMessage(`{"name":"not-selected"}`)); err == nil {
		t.Fatal("未选技能不应被加载")
	}
	list, _ := findTool(tools, toolListSkills)
	text, err := list.Run(context.Background(), json.RawMessage(`{}`))
	if err != nil || !strings.Contains(text, "geo") {
		t.Fatalf("技能列表 = %q, %v", text, err)
	}
	if _, err := buildRoleTools(nil, []string{toolUseSkill}, roleToolDeps{}); err == nil {
		t.Fatal("没有技能时 use_skill 应被拒绝")
	}
	if _, err := buildRoleTools(nil, []string{"unknown"}, roleToolDeps{}); err == nil {
		t.Fatal("未知工具应被拒绝")
	}

	evidenceTools, err := buildRoleTools(nil, []string{toolGetEvidence}, roleToolDeps{Evidence: map[string]string{"E1": "gsc：clicks=18"}})
	if err != nil {
		t.Fatal(err)
	}
	get, _ := findTool(evidenceTools, toolGetEvidence)
	text, err = get.Run(context.Background(), json.RawMessage(`{"id":"E1"}`))
	if err != nil || !strings.Contains(text, "clicks=18") {
		t.Fatalf("证据工具 = %q, %v", text, err)
	}
	if _, err := get.Run(context.Background(), json.RawMessage(`{"id":"E9"}`)); err == nil {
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
	tools, err := buildRoleTools([]string{"geo"}, []string{toolUseSkill}, roleToolDeps{})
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
	result, logs, err := chatWithRoleTools(context.Background(), client, "系统", "用户", tools, 0)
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
	tools, err := buildRoleTools([]string{"geo"}, []string{toolUseSkill}, roleToolDeps{})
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
	result, logs, err := chatWithRoleTools(context.Background(), client, "系统", "用户", tools, 0)
	if err != nil || result.Text != `{"findings":[]}` {
		t.Fatalf("result = %+v, %v", result, err)
	}
	if len(logs) != 1 || logs[0].Error == "" || logs[0].Name != "shell" {
		t.Fatalf("未授权工具应被记录为失败且不执行: %+v", logs)
	}
}
