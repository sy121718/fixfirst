package integration_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"mygo-seo/internal/agent"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/reports"
	"mygo-seo/internal/skills"
)

// TestModelStreamCancel 验证流式模型在取消后停止读取并保留 context.Canceled 分类。
func TestModelStreamCancel(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"第一段"}}]}`+"\n\n")
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		<-r.Context().Done()
	}))
	defer server.Close()

	model := agent.NewOpenAIModel(agent.OpenAIConfig{
		Name:         "cancel-test",
		BaseURL:      server.URL,
		DefaultModel: "test-model",
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var textEvents int32
	err := model.Stream(ctx, agent.ModelRequest{
		Messages: []agent.Message{{Role: "user", Content: "你好"}},
	}, func(event agent.ModelEvent) error {
		if event.Kind == agent.EventTextDelta {
			atomic.AddInt32(&textEvents, 1)
			cancel()
		}
		return nil
	})
	if err == nil {
		t.Fatalf("取消后 Stream 应返回错误")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("错误必须保留 context.Canceled: %v", err)
	}
	if class := agent.ClassOf(err); class != agent.ClassCanceled {
		t.Fatalf("错误分类 = %s，期望 %s", class, agent.ClassCanceled)
	}
	if atomic.LoadInt32(&textEvents) == 0 {
		t.Fatalf("取消前应至少收到一个文本增量事件")
	}
}

// TestToolSchemaInvalid 验证非法工具参数 schema 在发请求前被拒绝。
func TestToolSchemaInvalid(t *testing.T) {
	model := agent.NewOpenAIModel(agent.OpenAIConfig{
		Name:         "schema-test",
		BaseURL:      "http://127.0.0.1:1",
		DefaultModel: "test-model",
	})
	err := model.Stream(context.Background(), agent.ModelRequest{
		Messages: []agent.Message{{Role: "user", Content: "hi"}},
		Tools: []agent.ToolSchema{{
			Name:       "bad_tool",
			Parameters: json.RawMessage(`{"type":"string"}`),
		}},
	}, func(agent.ModelEvent) error { return nil })
	wantCode(t, err, agent.CodeToolSchemaInvalid)
	if class := agent.ClassOf(err); class != agent.ClassInvalidRequest {
		t.Fatalf("错误分类 = %s，期望 %s", class, agent.ClassInvalidRequest)
	}
}

// TestWriterCannotAudit 验证 writer 不能写入自己的 audit verdict。
func TestWriterCannotAudit(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "t08-audit")
	scope := siteScope(ws, site)

	memory := agent.NewMemoryVerdictStore()
	reviewer, err := agent.NewReviewer(agent.Actor{Role: agent.RoleReviewer, ID: "reviewer-1"}, memory, nil)
	if err != nil {
		t.Fatalf("创建 reviewer 失败: %v", err)
	}
	wantCode(t, reviewer.Record(context.Background(), scope, agent.Verdict{
		ArtifactID: 1,
		Writer:     "writer-1",
		Reviewer:   "writer-1",
		Decision:   agent.VerdictPass,
	}), agent.CodeWriterCannotAudit)

	// 非 reviewer 角色不能承担验收。
	if _, err := agent.NewReviewer(agent.Actor{Role: agent.RoleWriter, ID: "writer-1"}, memory, nil); err == nil {
		t.Fatalf("writer 角色不应能创建 reviewer")
	} else {
		wantCode(t, err, agent.CodeReviewerRoleRequired)
	}

	// 独立 reviewer 可以记录，但不能代签给其他人。
	if err := reviewer.Record(context.Background(), scope, agent.Verdict{
		ArtifactID: 1,
		Writer:     "writer-1",
		Reviewer:   "reviewer-1",
		Decision:   agent.VerdictRevise,
		Findings:   []string{"需要补充证据"},
	}); err != nil {
		t.Fatalf("独立 reviewer 记录 verdict 失败: %v", err)
	}
	wantCode(t, reviewer.Record(context.Background(), scope, agent.Verdict{
		ArtifactID: 2,
		Writer:     "writer-1",
		Reviewer:   "reviewer-2",
		Decision:   agent.VerdictPass,
	}), agent.CodeVerdictInvalid)
}

// TestSkillPathEscape 验证符号链接越界与路径穿越被拒绝。
func TestSkillPathEscape(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(dir, "secret.txt")
	if err := os.WriteFile(outside, []byte("outside"), 0o600); err != nil {
		t.Fatalf("写入包外文件失败: %v", err)
	}
	pkgDir := filepath.Join(dir, "escape-skill")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatalf("创建包目录失败: %v", err)
	}
	t08WriteSKILL(t, pkgDir, "escape-skill", "")
	if err := os.Symlink(outside, filepath.Join(pkgDir, "leak.txt")); err != nil {
		t.Fatalf("创建越界符号链接失败: %v", err)
	}

	loader := skills.NewLoader()
	_, err := loader.Load(pkgDir)
	wantCode(t, err, skills.CodeSkillPathEscape)

	// 合法包加载成功且文件清单完整。
	legalDir := filepath.Join(dir, "legal-skill")
	if err := os.MkdirAll(legalDir, 0o755); err != nil {
		t.Fatalf("创建合法包失败: %v", err)
	}
	t08WriteSKILL(t, legalDir, "legal-skill", "1.2.3")
	if err := os.WriteFile(filepath.Join(legalDir, "notes.md"), []byte("内容"), 0o600); err != nil {
		t.Fatalf("写入包内文件失败: %v", err)
	}
	pkg, err := loader.Load(legalDir)
	if err != nil {
		t.Fatalf("加载合法包失败: %v", err)
	}
	if pkg.Name != "legal-skill" || pkg.Version != "1.2.3" {
		t.Fatalf("包元数据不符: %+v", pkg)
	}
	if len(pkg.Files) != 2 {
		t.Fatalf("包文件数 = %d，期望 2（SKILL.md + notes.md）", len(pkg.Files))
	}
}

// TestSkillHashChanged 验证包内容变化后 hash 与快照差异必须被检测。
func TestSkillHashChanged(t *testing.T) {
	dir := t.TempDir()
	pkgDir := filepath.Join(dir, "hash-skill")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatalf("创建包目录失败: %v", err)
	}
	t08WriteSKILL(t, pkgDir, "hash-skill", "1.0.0")
	payload := filepath.Join(pkgDir, "workflow.md")
	if err := os.WriteFile(payload, []byte("第一版"), 0o600); err != nil {
		t.Fatalf("写入文件失败: %v", err)
	}

	loader := skills.NewLoader()
	first, err := loader.Load(pkgDir)
	if err != nil {
		t.Fatalf("首次加载失败: %v", err)
	}
	snap1 := skills.TakeSnapshot(first)

	if err := os.WriteFile(payload, []byte("第二版，内容已变化"), 0o600); err != nil {
		t.Fatalf("修改文件失败: %v", err)
	}
	second, err := loader.Load(pkgDir)
	if err != nil {
		t.Fatalf("二次加载失败: %v", err)
	}
	snap2 := skills.TakeSnapshot(second)
	if first.Hash == second.Hash {
		t.Fatalf("文件变化后包 hash 未变化: %s", first.Hash)
	}
	diff := skills.DiffSnapshots(snap1, snap2)
	if !diff.Changed() {
		t.Fatalf("快照差异未检测到变化: %+v", diff)
	}
	if len(diff.ChangedFiles) != 1 || diff.ChangedFiles[0] != "workflow.md" {
		t.Fatalf("变化文件列表不符: %+v", diff.ChangedFiles)
	}
}

// t08FakeExecutor 是可注入的假工具执行器：第一次执行阻塞，便于测试暂停竞态。
type t08FakeExecutor struct {
	calls     atomic.Int32
	firstRun  chan struct{}
	release   chan struct{}
	firstOnce sync.Once
}

func newT08FakeExecutor() *t08FakeExecutor {
	return &t08FakeExecutor{firstRun: make(chan struct{}), release: make(chan struct{})}
}

func (e *t08FakeExecutor) Execute(_ context.Context, _ contracts.Scope, _ string, node agent.PlanNode) (contracts.Result, error) {
	n := e.calls.Add(1)
	if n == 1 {
		e.firstOnce.Do(func() { close(e.firstRun) })
		<-e.release
	}
	return contracts.Result{Status: contracts.StatusComplete, Text: node.ID}, nil
}

// TestPauseStopsToolStart 验证任务暂停后不再启动新工具。
func TestPauseStopsToolStart(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "t08-pause")
	scope := siteScope(ws, site)
	jobID := createJob(t, scope, "ready")
	ctx := context.Background()

	plan := agent.Plan{Nodes: []agent.PlanNode{
		{ID: "collect", Operation: "report.quick-wins", ReadOnly: true},
		{ID: "analyse", Operation: "report.second-page", ReadOnly: true, DependsOn: []string{"collect"}},
	}}
	executor := newT08FakeExecutor()
	worker := agent.NewWorker(agent.WorkerConfig{
		Store:     testStore,
		Scope:     scope,
		Executor:  executor,
		Name:      "t08-worker",
		Validator: &agent.PlanValidator{Registry: contracts.NewRegistry()},
	})
	if err := worker.BindPlan(ctx, jobID, plan); err != nil {
		t.Fatalf("绑定计划失败: %v", err)
	}

	errCh := make(chan error, 1)
	go func() { errCh <- worker.Run(ctx, jobID) }()

	select {
	case <-executor.firstRun:
	case <-time.After(5 * time.Second):
		t.Fatalf("第一个工具未在超时前启动")
	}
	if _, err := testAdmin.Exec(ctx, `UPDATE jobs SET state = 'paused' WHERE id = $1::uuid`, jobID); err != nil {
		t.Fatalf("暂停任务失败: %v", err)
	}
	close(executor.release)

	var runErr error
	select {
	case runErr = <-errCh:
	case <-time.After(5 * time.Second):
		t.Fatalf("暂停后 worker 未在超时内停止")
	}
	if callCount := executor.calls.Load(); callCount != 1 {
		t.Fatalf("暂停后仍启动了 %d 个工具，期望 1", callCount)
	}
	if !errors.Is(runErr, agent.ErrPaused) {
		t.Fatalf("worker 应返回 ErrPaused，得到 %v", runErr)
	}
}

// t08FailingModel 是总是失败的假模型，用于验证池耗尽分类。
type t08FailingModel struct {
	name  string
	err   error
	calls atomic.Int32
}

func (m *t08FailingModel) Name() string { return m.name }

func (m *t08FailingModel) Stream(_ context.Context, _ agent.ModelRequest, _ func(agent.ModelEvent) error) error {
	m.calls.Add(1)
	return m.err
}

// TestProviderUnavailable 验证全部模型配置失败时返回显式的 ProviderUnavailable 分类。
func TestProviderUnavailable(t *testing.T) {
	first := &t08FailingModel{
		name: "first",
		err:  &contracts.Error{Code: agent.CodeProviderUnavailable, Message: "上游 503"},
	}
	second := &t08FailingModel{
		name: "second",
		err:  &contracts.Error{Code: agent.CodeRateLimited, Message: "上游 429"},
	}
	health := agent.NewHealthRegistry()
	// 单次瞬时故障即熔断，便于断言健康状态；默认阈值为 3 次。
	health.SetPolicy(1, 0)
	pool := agent.NewPool([]agent.Profile{
		{ID: 1, Name: "first", Model: "m1", Provider: first},
		{ID: 2, Name: "second", Model: "m2", Provider: second},
	}, health)
	err := pool.Stream(context.Background(), agent.ModelRequest{
		Messages: []agent.Message{{Role: "user", Content: "hi"}},
	}, func(agent.ModelEvent) error { return nil })
	wantCode(t, err, agent.CodeProviderUnavailable)
	if class := agent.ClassOf(err); class != agent.ClassProviderUnavailable {
		t.Fatalf("错误分类 = %s，期望 %s", class, agent.ClassProviderUnavailable)
	}
	if first.calls.Load() != 1 || second.calls.Load() != 1 {
		t.Fatalf("故障转移未遍历全部配置: first=%d second=%d",
			first.calls.Load(), second.calls.Load())
	}
	if !health.IsOpen(1) || !health.IsOpen(2) {
		t.Fatalf("失败配置未进入熔断冷却: %+v", health.Snapshot())
	}
}

// t08ManifestEntry 是 native-rewrite-manifest.json 中单个旧脚本的映射项。
type t08ManifestEntry struct {
	Path           string   `json:"path"`
	SHA256         string   `json:"sha256"`
	Responsibility string   `json:"responsibility"`
	Status         string   `json:"status"`
	OperationIDs   []string `json:"operationIds"`
	Fixture        struct {
		Status string `json:"status"`
		Path   string `json:"path"`
	} `json:"differentialFixture"`
}

// t08ManifestPackage 是清单中的一个 Skill 包。
type t08ManifestPackage struct {
	Name          string             `json:"name"`
	Status        string             `json:"status"`
	LegacyScripts []t08ManifestEntry `json:"legacyScripts"`
}

// t08Manifest 是 native-rewrite-manifest.json 的结构。
type t08Manifest struct {
	Schema   string               `json:"schema"`
	Packages []t08ManifestPackage `json:"packages"`
}

// TestNativeRewriteCoverage 校验 19 个 Skill 包的旧脚本覆盖矩阵：文件、hash、
// 原生 operation ID 均真实存在，且未用缺夹具的状态伪装通过。
func TestNativeRewriteCoverage(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("计算仓库根失败: %v", err)
	}
	manifestPath := filepath.Join(root, "docs", "reference", "native-rewrite-manifest.json")
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("读取 native-rewrite-manifest.json 失败: %v", err)
	}
	var manifest t08Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("解析 native-rewrite-manifest.json 失败: %v", err)
	}
	if manifest.Schema != "mygo-seo/native-rewrite-manifest.v1" {
		t.Fatalf("清单 schema = %q", manifest.Schema)
	}
	if len(manifest.Packages) != 19 {
		t.Fatalf("清单包数 = %d，期望 19", len(manifest.Packages))
	}

	registry := contracts.NewRegistry()
	frozen := registry.Counts()["skillPackages"]
	if frozen != 19 {
		t.Fatalf("冻结契约 Skill 包数 = %d，期望 19", frozen)
	}
	seen := make(map[string]bool, len(manifest.Packages))
	var bindings []skills.Binding
	bound := make(map[string]bool)
	for _, pkg := range manifest.Packages {
		if seen[pkg.Name] {
			t.Fatalf("清单包重复: %s", pkg.Name)
		}
		seen[pkg.Name] = true
		spec, ok := registry.Lookup("skill." + pkg.Name)
		if !ok || spec.Surface != contracts.SurfaceSkill {
			t.Fatalf("Skill 包未在冻结契约注册: %s", pkg.Name)
		}
		for _, script := range pkg.LegacyScripts {
			if script.Path == "" || script.SHA256 == "" {
				t.Fatalf("包 %s 的脚本项缺少路径或 hash: %+v", pkg.Name, script)
			}
			switch script.Status {
			case "planned", "implemented", "contract_pass", "live_pass", "retired":
			default:
				t.Fatalf("未知的脚本状态 %q（%s）", script.Status, script.Path)
			}
			if script.Status == "retired" {
				continue
			}
			if len(script.OperationIDs) == 0 {
				t.Fatalf("脚本缺少原生 operation ID 映射: %s", script.Path)
			}
			for _, op := range script.OperationIDs {
				if _, ok := registry.Lookup(op); !ok {
					t.Fatalf("映射到未注册的原生 operation ID %q（%s）", op, script.Path)
				}
				// 同包多个旧脚本可复用同一原生操作；绑定表按 (包, 操作) 去重。
				key := pkg.Name + "\x00" + op
				if !bound[key] {
					bound[key] = true
					bindings = append(bindings, skills.Binding{
						Package:     pkg.Name,
						OperationID: op,
						Purpose:     script.Responsibility,
					})
				}
			}
			if script.Status == "contract_pass" || script.Status == "live_pass" {
				if script.Fixture.Status != "present" || script.Fixture.Path == "" {
					t.Fatalf("状态 %s 缺少差分夹具证据: %s", script.Status, script.Path)
				}
				if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(script.Fixture.Path))); err != nil {
					t.Fatalf("差分夹具不存在: %s", script.Fixture.Path)
				}
			}
		}
	}

	// 绑定表必须全部指向已注册原生操作，且拒绝旧脚本/上游 CLI 绑定。
	binder := &skills.Binder{Registry: registry}
	table, err := binder.Validate(bindings)
	if err != nil {
		t.Fatalf("绑定表校验失败: %v", err)
	}
	if len(table.Bindings()) != len(bindings) {
		t.Fatalf("绑定表条数 %d 与输入 %d 不一致", len(table.Bindings()), len(bindings))
	}
	for _, bad := range []string{"scripts/audit_run.py", "python3 audit_run.py", "seo reports run", "cli.shell.exec"} {
		if _, err := binder.Validate([]skills.Binding{{Package: "content-auditor", OperationID: bad}}); err == nil {
			t.Fatalf("旧脚本/CLI 绑定未被拒绝: %s", bad)
		}
	}

	// 磁盘上的旧脚本必须与清单逐项一致（新增脚本不得漏记）。
	scriptsRoot := os.Getenv("MYGO_SEO_SKILLS_ROOT")
	if scriptsRoot == "" {
		scriptsRoot = filepath.Join(root, "..", "..", "seo", ".agents", "skills")
	}
	if _, err := os.Stat(scriptsRoot); err != nil {
		t.Skipf("Skills 规范源不可用（%s），跳过磁盘比对: %v", scriptsRoot, err)
	}
	onDisk := t08ListLegacyScripts(t, scriptsRoot)
	recorded := make(map[string]string)
	for _, pkg := range manifest.Packages {
		for _, script := range pkg.LegacyScripts {
			recorded[filepath.ToSlash(script.Path)] = script.SHA256
		}
	}
	for rel, sum := range onDisk {
		want, ok := recorded[rel]
		if !ok {
			t.Fatalf("旧脚本未登记到清单: %s", rel)
		}
		if want != sum {
			t.Fatalf("旧脚本 hash 漂移: %s（清单 %s，磁盘 %s）", rel, want, sum)
		}
	}
	if len(onDisk) != len(recorded) {
		t.Fatalf("清单脚本数 %d 与磁盘 %d 不一致", len(recorded), len(onDisk))
	}
}

// TestNativeWorkflowWithoutLegacyRuntime 在移除 Python 与上游 SEO CLI 的环境运行
// 原生日检与导出旅程；任何旧运行时调用都会被进程捕获替身记录并导致失败。
func TestNativeWorkflowWithoutLegacyRuntime(t *testing.T) {
	marker := t08InstallLegacyGuard(t)
	deps := reports.DataDeps{
		GSC: func(context.Context, contracts.Scope, reports.GSCQuery) (reports.GSCData, error) {
			return reports.GSCData{
				Status:    contracts.StatusComplete,
				StartDate: "2026-10-01",
				EndDate:   "2026-10-28",
				Source:    "test",
				Rows: []reports.GSCRow{
					{
						Query: "example query", Page: "https://example.com/a",
						Clicks: 1, Impressions: 100, CTR: 0.01, Position: 5,
						HasClicks: true, HasImpr: true, HasCTR: true, HasPosition: true,
					},
				},
			}, nil
		},
		IndexSnapshot: func(context.Context, contracts.Scope, string) (reports.IndexSnapshot, error) {
			return reports.IndexSnapshot{
				Available:  true,
				Indexed:    1,
				NotIndexed: 0,
				Total:      1,
				Reasons:    map[string]int{},
				ReportDate: "2026-11-18",
				ObservedAt: time.Now(),
				Source:     "gsc-page-indexing",
				Scope:      "site",
				Evidence:   "snapshot",
			}, nil
		},
		SitemapURLs: func(context.Context, contracts.Scope, string) ([]string, error) {
			return []string{"https://example.com/a"}, nil
		},
	}
	service := reports.NewService(deps)
	scope := contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2}
	params := json.RawMessage(`{"site":"example.com"}`)

	daily, err := service.RunReport(context.Background(), scope, "quick-wins", params)
	if err != nil || daily.Status == contracts.StatusFailed || len(daily.Data) == 0 {
		t.Fatalf("原生日检报告失败: %+v (%v)", daily, err)
	}
	index, err := service.RunReport(context.Background(), scope, "index-coverage", params)
	if err != nil || index.Status == contracts.StatusFailed {
		t.Fatalf("原生索引报告失败: %+v (%v)", index, err)
	}
	section, err := service.RunMain(context.Background(), scope,
		json.RawMessage(`{"site":"example.com","section":"quick-wins"}`))
	if err != nil || section.Status == contracts.StatusFailed {
		t.Fatalf("原生主报告 section 失败: %+v (%v)", section, err)
	}

	exported := filepath.Join(t.TempDir(), "daily.json")
	if err := os.WriteFile(exported, daily.Data, 0o600); err != nil {
		t.Fatalf("原生导出失败: %v", err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatalf("原生旅程尝试执行旧 Python/上游 CLI，已由进程替身记录")
	}
}

// TestNoLegacyExecutionFallback 验证缺依赖时显式降级，而不是回退到旧脚本/上游 CLI。
func TestNoLegacyExecutionFallback(t *testing.T) {
	marker := t08InstallLegacyGuard(t)
	service := reports.NewService(reports.DataDeps{})
	scope := contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 2}
	result, err := service.RunReport(context.Background(), scope, "quick-wins",
		json.RawMessage(`{"site":"example.com"}`))
	if err != nil {
		t.Fatalf("缺依赖应返回 dependency_missing 结果而不是错误: %v", err)
	}
	if result.Status != contracts.StatusDependencyMissing || len(result.Data) != 0 {
		t.Fatalf("缺依赖时不得伪造数据: %+v", result)
	}
	main, err := service.RunMain(context.Background(), scope,
		json.RawMessage(`{"site":"example.com","section":"quick-wins"}`))
	if err != nil || main.Status != contracts.StatusDependencyMissing {
		t.Fatalf("主报告缺依赖时也未显式降级: %+v (%v)", main, err)
	}

	registry := contracts.NewRegistry()
	if _, ok := registry.Lookup("cli.shell.exec"); ok {
		t.Fatalf("旧 shell 执行入口不得注册")
	}
	binder := &skills.Binder{Registry: registry}
	if _, err := binder.Validate([]skills.Binding{{
		Package: "content-auditor", OperationID: "python3 audit_run.py",
	}}); err == nil {
		t.Fatalf("旧脚本绑定未被拒绝")
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatalf("缺依赖路径静默回退到旧运行时")
	}
}

// TestPlanDAGValidation 验证 Planner 拒绝环、缺依赖与未授权操作，并输出拓扑序。
func TestPlanDAGValidation(t *testing.T) {
	validator := &agent.PlanValidator{Registry: contracts.NewRegistry()}
	planner, err := agent.NewPlanner(agent.Actor{Role: agent.RolePlanner, ID: "planner-1"}, validator, nil)
	if err != nil {
		t.Fatalf("创建 planner 失败: %v", err)
	}
	plan, err := planner.Plan(context.Background(), agent.Goal{Text: "只读日检"})
	if err != nil {
		t.Fatalf("规则计划未通过校验: %v", err)
	}
	if len(plan.Nodes) != 3 {
		t.Fatalf("计划节点数 = %d，期望 3", len(plan.Nodes))
	}

	cases := map[string]struct {
		plan agent.Plan
		code string
	}{
		"环": {agent.Plan{Nodes: []agent.PlanNode{
			{ID: "a", Operation: "report.quick-wins", DependsOn: []string{"b"}},
			{ID: "b", Operation: "report.second-page", DependsOn: []string{"a"}},
		}}, agent.CodePlanCycle},
		"缺依赖": {agent.Plan{Nodes: []agent.PlanNode{
			{ID: "a", Operation: "report.quick-wins", DependsOn: []string{"missing"}},
		}}, agent.CodePlanMissingDependency},
		"未授权节点": {agent.Plan{Nodes: []agent.PlanNode{
			{ID: "a", Operation: "cli.process.exec"},
		}}, agent.CodePlanUnauthorized},
	}
	for name, tc := range cases {
		_, err := validator.Validate(tc.plan)
		if err == nil {
			t.Fatalf("%s: 期望校验失败", name)
		}
		wantCode(t, err, tc.code)
	}
}

// t08WriteSKILL 写入最小合法 SKILL.md 前置元数据。
func t08WriteSKILL(t *testing.T, dir, name, version string) {
	t.Helper()
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("name: " + name + "\n")
	if version != "" {
		b.WriteString("version: " + version + "\n")
	}
	b.WriteString("description: 测试用 Skill 包\n")
	b.WriteString("---\n\n# " + name + "\n")
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(b.String()), 0o600); err != nil {
		t.Fatalf("写入 SKILL.md 失败: %v", err)
	}
}

// t08ListLegacyScripts 返回 Skills 根目录下所有旧脚本的相对路径与 SHA-256。
func t08ListLegacyScripts(t *testing.T, root string) map[string]string {
	t.Helper()
	out := make(map[string]string)
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if entry.Name() == "__pycache__" || entry.Name() == "runtime" {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		switch ext {
		case ".py", ".sh", ".js", ".mjs", ".cjs", ".ts":
		default:
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(body)
		out[filepath.ToSlash(rel)] = hex.EncodeToString(sum[:])
		return nil
	})
	if err != nil {
		t.Fatalf("扫描旧脚本失败: %v", err)
	}
	return out
}

// t08InstallLegacyGuard 安装进程启动捕获替身：伪造 python3/node/npx/seo 命令，
// 一旦被调用就写入标记文件。返回标记文件路径，供后续断言读取。
func t08InstallLegacyGuard(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	marker := filepath.Join(dir, "legacy-called")
	for _, name := range []string{"python", "python3", "node", "npx", "seo"} {
		path := filepath.Join(dir, name)
		script := "#!/bin/sh\necho \"" + name + " $@\" >> " + marker + "\nexit 127\n"
		if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
			t.Fatalf("安装进程捕获替身失败: %v", err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return marker
}
