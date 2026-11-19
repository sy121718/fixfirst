package integration_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/extensions"
	"mygo-seo/internal/indexing"
	"mygo-seo/internal/mcp"
	"mygo-seo/internal/policy"
	"mygo-seo/internal/sitebuilder"
)

// t07Data 解析 Result.Data 为通用映射，便于断言输出字段。
func t07Data(t *testing.T, result indexing.Result) map[string]any {
	t.Helper()
	var data map[string]any
	if len(result.Data) == 0 {
		t.Fatalf("结果缺少 Data")
	}
	if err := json.Unmarshal(result.Data, &data); err != nil {
		t.Fatalf("解析结果 Data 失败: %v（%s）", err, result.Data)
	}
	return data
}

// t07Submit 构造索引提交请求。
func t07Submit(scope contracts.Scope, action string, params any) indexing.Request {
	raw, err := json.Marshal(params)
	if err != nil {
		panic(err)
	}
	return indexing.Request{Scope: scope, Action: action, Params: raw}
}

// t07RewriteDoer 把所有请求转发到本地 httptest 服务，保持原始路径。
// 这样 IndexNow 与 key 文件校验可以在不联网的前提下走真实 HTTP 客户端。
type t07RewriteDoer struct {
	target string
	client *http.Client
}

func (d *t07RewriteDoer) Do(req *http.Request) (*http.Response, error) {
	base, err := url.Parse(d.target)
	if err != nil {
		return nil, err
	}
	next := req.Clone(req.Context())
	next.URL.Scheme = base.Scheme
	next.URL.Host = base.Host
	next.Host = ""
	return d.client.Do(next)
}

// t07FailIndexNowDoer 在第 attempts 次 IndexNow 写入时返回网络错误，模拟断线。
type t07FailIndexNowDoer struct {
	inner    *t07RewriteDoer
	attempts int32
}

func (d *t07FailIndexNowDoer) Do(req *http.Request) (*http.Response, error) {
	if req.Method == http.MethodPost && strings.Contains(req.URL.Path, "IndexNow") {
		if atomic.AddInt32(&d.attempts, 1) >= 1 {
			return nil, errors.New("连接被重置")
		}
	}
	return d.inner.Do(req)
}

// t07IndexServer 是 IndexNow、key 文件与 Index My Site 的本地替身。
type t07IndexServer struct {
	t        *testing.T
	server   *httptest.Server
	mu       sync.Mutex
	posted   int
	payload  map[string]any
	approved int
}

func newT07IndexServer(t *testing.T) *t07IndexServer {
	t.Helper()
	fake := &t07IndexServer{t: t}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		// 形如 /<key>.txt 的 IndexNow 验证文件。
		if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, ".txt") {
			key := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/"), ".txt")
			_, _ = io.WriteString(w, key)
			return
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("/IndexNow", func(w http.ResponseWriter, r *http.Request) {
		fake.mu.Lock()
		fake.posted++
		_ = json.NewDecoder(r.Body).Decode(&fake.payload)
		fake.mu.Unlock()
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "URLs received.")
	})
	mux.HandleFunc("/api/credits", func(w http.ResponseWriter, r *http.Request) {
		t07JSON(w, map[string]any{"balance": 42})
	})
	mux.HandleFunc("/api/indexing/jobs", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			t07JSON(w, map[string]any{"job": t07Job()})
			return
		}
		t07JSON(w, map[string]any{"jobs": []any{t07JobSummary()}})
	})
	mux.HandleFunc("/api/indexing/jobs/job-1", func(w http.ResponseWriter, r *http.Request) {
		t07JSON(w, map[string]any{"job": t07Job()})
	})
	mux.HandleFunc("/api/indexing/jobs/job-1/approve", func(w http.ResponseWriter, r *http.Request) {
		fake.mu.Lock()
		fake.approved++
		fake.mu.Unlock()
		t07JSON(w, map[string]any{"approved": 1, "skippedDuplicates": 0})
	})
	fake.server = httptest.NewServer(mux)
	t.Cleanup(fake.server.Close)
	return fake
}

func t07JSON(w http.ResponseWriter, value any) {
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

func t07JobSummary() map[string]any {
	return map[string]any{
		"id":            "job-1",
		"name":          "测试任务",
		"createdAt":     1700000000000,
		"total":         1,
		"counts":        map[string]any{"needs_review": 1},
		"creditsPerUrl": 1,
		"options":       map[string]any{"fast": false, "bing": false},
	}
}

func t07Job() map[string]any {
	job := t07JobSummary()
	job["backgroundPending"] = 0
	job["urls"] = []any{map[string]any{
		"id":                "u1",
		"url":               "https://shop.example/a",
		"status":            "needs_review",
		"preflightWarnings": []string{"正文过少"},
		"mainWordCount":     120,
	}}
	job["guidance"] = map[string]any{"phase": "review", "message": "等待人工批准"}
	return job
}

// t07Submitter 构造接入测试库和本地替身服务的提交器。
func t07Submitter(t *testing.T, fake *t07IndexServer) *indexing.Submitter {
	t.Helper()
	sub := indexing.NewSubmitter(testStore)
	sub.Fetcher = &t07RewriteDoer{target: fake.server.URL, client: &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	sub.IndexNowEndpoint = fake.server.URL + "/IndexNow"
	sub.IMSBaseURL = fake.server.URL
	sub.IMSToken = "test-token"
	return sub
}

// TestSubmitActions6 验证六个提交动作、hostname 绑定、上报与收录状态分离。
func TestSubmitActions6(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "submit-six")
	scope := siteScope(ws, site)
	fake := newT07IndexServer(t)
	sub := t07Submitter(t, fake)
	ctx := context.Background()

	want := []string{
		"indexnow_key", "indexnow", "indexmysite",
		"indexmysite_status", "indexmysite_approve", "indexmysite_connect",
	}
	if len(indexing.Actions) != len(want) {
		t.Fatalf("提交动作数 = %d，期望 %d", len(indexing.Actions), len(want))
	}
	for i, action := range want {
		if indexing.Actions[i] != action {
			t.Fatalf("第 %d 个动作 = %s，期望 %s", i+1, indexing.Actions[i], action)
		}
	}

	// 1. indexnow_key：key 与 hostname 绑定。
	keyResult, err := sub.Submit(ctx, t07Submit(scope, "indexnow_key", map[string]any{"site": "shop.example"}))
	if err != nil {
		t.Fatalf("indexnow_key 失败: %v", err)
	}
	keyData := t07Data(t, keyResult)
	if keyData["host"] != "shop.example" || keyData["live"] != true {
		t.Fatalf("key 结果不符: %v", keyData)
	}
	key, _ := keyData["key"].(string)
	if len(key) != 32 {
		t.Fatalf("生成的 key 长度 = %d，期望 32", len(key))
	}
	again, err := sub.Submit(ctx, t07Submit(scope, "indexnow_key", map[string]any{"site": "shop.example"}))
	if err != nil {
		t.Fatalf("重复读取 key 失败: %v", err)
	}
	if got := t07Data(t, again)["key"]; got != key {
		t.Fatalf("同一 host 的 key 未复用: %v != %v", got, key)
	}

	// 2. indexnow：上报成功不等于已收录。
	submitted, err := sub.Submit(ctx, t07Submit(scope, "indexnow", map[string]any{
		"urls": []string{"https://shop.example/a"},
	}))
	if err != nil {
		t.Fatalf("indexnow 失败: %v", err)
	}
	submitData := t07Data(t, submitted)
	if submitData["submitted"] != float64(1) || submitData["indexed"] != float64(0) {
		t.Fatalf("上报与收录状态未分离: %v", submitData)
	}
	if submitData["indexed_state"] != "not_verified" {
		t.Fatalf("收录状态 = %v，期望 not_verified", submitData["indexed_state"])
	}
	fake.mu.Lock()
	payload := fake.payload
	fake.mu.Unlock()
	if payload["host"] != "shop.example" || payload["key"] != key {
		t.Fatalf("IndexNow 请求载荷不符: %v", payload)
	}

	// 3. indexmysite：先报价，确认后才发送，写前读余额、写后读任务。
	quote, err := sub.Submit(ctx, t07Submit(scope, "indexmysite", map[string]any{
		"urls": []string{"https://shop.example/a"},
	}))
	if err != nil {
		t.Fatalf("indexmysite 报价失败: %v", err)
	}
	quoteData := t07Data(t, quote)
	if quoteData["sent"] != false || quoteData["most_credits"] != float64(1) || quoteData["balance"] != float64(42) {
		t.Fatalf("报价结果不符: %v", quoteData)
	}
	confirmed, err := sub.Submit(ctx, t07Submit(scope, "indexmysite", map[string]any{
		"urls": []string{"https://shop.example/a"}, "confirm": true,
	}))
	if err != nil {
		t.Fatalf("indexmysite 确认失败: %v", err)
	}
	confirmData := t07Data(t, confirmed)
	if confirmData["sent"] != true || confirmData["balance_before"] != float64(42) {
		t.Fatalf("确认结果不符: %v", confirmData)
	}
	job, _ := confirmData["job"].(map[string]any)
	if job["id"] != "job-1" {
		t.Fatalf("写后读回的任务不符: %v", confirmData)
	}

	// 4. indexmysite_status：余额与任务状态。
	status, err := sub.Submit(ctx, t07Submit(scope, "indexmysite_status", map[string]any{}))
	if err != nil {
		t.Fatalf("indexmysite_status 失败: %v", err)
	}
	statusData := t07Data(t, status)
	if statusData["credits"].(map[string]any)["balance"] != float64(42) {
		t.Fatalf("状态余额不符: %v", statusData)
	}
	jobStatus, err := sub.Submit(ctx, t07Submit(scope, "indexmysite_status", map[string]any{"job_id": "job-1"}))
	if err != nil {
		t.Fatalf("indexmysite_status(job) 失败: %v", err)
	}
	if t07Data(t, jobStatus)["job"].(map[string]any)["id"] != "job-1" {
		t.Fatalf("任务状态读取失败")
	}

	// 5. indexmysite_approve：先报价再确认。
	approveQuote, err := sub.Submit(ctx, t07Submit(scope, "indexmysite_approve", map[string]any{
		"job_id": "job-1", "url_ids": []string{"u1"},
	}))
	if err != nil {
		t.Fatalf("approve 报价失败: %v", err)
	}
	if t07Data(t, approveQuote)["waiting"] != float64(1) {
		t.Fatalf("approve 报价不符: %v", t07Data(t, approveQuote))
	}
	approved, err := sub.Submit(ctx, t07Submit(scope, "indexmysite_approve", map[string]any{
		"job_id": "job-1", "url_ids": []string{"u1"}, "confirm": true,
	}))
	if err != nil {
		t.Fatalf("approve 确认失败: %v", err)
	}
	if t07Data(t, approved)["approved"] != float64(1) {
		t.Fatalf("approve 结果不符: %v", t07Data(t, approved))
	}
	fake.mu.Lock()
	approvedCount := fake.approved
	fake.mu.Unlock()
	if approvedCount != 1 {
		t.Fatalf("远端批准调用次数 = %d，期望 1", approvedCount)
	}

	// 6. indexmysite_connect：只返回授权地址，不发起网络调用。
	connected, err := sub.Submit(ctx, t07Submit(scope, "indexmysite_connect", map[string]any{
		"client_id": "client-1", "redirect_uri": "http://127.0.0.1/callback",
		"state": "state-1", "challenge": "challenge-1",
	}))
	if err != nil {
		t.Fatalf("indexmysite_connect 失败: %v", err)
	}
	authorize, _ := t07Data(t, connected)["authorize_url"].(string)
	if !strings.Contains(authorize, "/authorize") ||
		!strings.Contains(authorize, "client_id=client-1") {
		t.Fatalf("授权地址不符: %s", authorize)
	}
}

// TestSubmitUnknownOutcome 验证结果未知时只允许核对，不盲重试。
func TestSubmitUnknownOutcome(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "submit-unknown")
	scope := siteScope(ws, site)
	fake := newT07IndexServer(t)
	sub := t07Submitter(t, fake)
	doer := &t07FailIndexNowDoer{inner: sub.Fetcher.(*t07RewriteDoer)}
	sub.Fetcher = doer
	ctx := context.Background()

	if _, err := sub.Submit(ctx, t07Submit(scope, "indexnow_key", map[string]any{"site": "shop.example"})); err != nil {
		t.Fatalf("准备 key 失败: %v", err)
	}
	params := map[string]any{"urls": []string{"https://shop.example/a"}}
	first, err := sub.Submit(ctx, t07Submit(scope, "indexnow", params))
	if err != nil {
		t.Fatalf("首次写入失败: %v", err)
	}
	firstData := t07Data(t, first)
	if firstData["outcome"] != "unknown" || firstData["call_id"] == "" {
		t.Fatalf("网络错误应记录为 unknown: %v", firstData)
	}
	if first.Status != contracts.StatusPartial {
		t.Fatalf("未知结果状态 = %s，期望 partial", first.Status)
	}

	second, err := sub.Submit(ctx, t07Submit(scope, "indexnow", params))
	wantCode(t, err, contracts.CodeUnknownOutcome)
	if len(second.Data) != 0 {
		t.Fatalf("拒绝重试时不应返回写入数据: %s", second.Data)
	}
	if got := atomic.LoadInt32(&doer.attempts); got != 1 {
		t.Fatalf("IndexNow 写入尝试 = %d，期望 1（发生盲重试）", got)
	}

	callID, _ := firstData["call_id"].(string)
	outcome, err := testStore.ReconcileInScope(ctx, scope, callID)
	if err != nil {
		t.Fatalf("核对失败: %v", err)
	}
	if outcome.Status != "requires_readback" {
		t.Fatalf("unknown 调用核对状态 = %s，期望 requires_readback", outcome.Status)
	}
	wantCode(t, testStore.RetryToolCallInScope(ctx, scope, callID), contracts.CodeUnknownOutcome)
}

// TestCrossHostKey 验证 key 与 hostname 绑定，跨 host 复用被拒绝。
func TestCrossHostKey(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "cross-host")
	scope := siteScope(ws, site)
	fake := newT07IndexServer(t)
	sub := t07Submitter(t, fake)
	ctx := context.Background()

	keyResult, err := sub.Submit(ctx, t07Submit(scope, "indexnow_key", map[string]any{"site": "a.example"}))
	if err != nil {
		t.Fatalf("为 a.example 生成 key 失败: %v", err)
	}
	key := t07Data(t, keyResult)["key"].(string)

	// 用 a.example 的 key 提交 b.example：key 只属于 a.example，必须拒绝。
	_, err = sub.Submit(ctx, t07Submit(scope, "indexnow", map[string]any{
		"urls": []string{"https://b.example/x"}, "key": key,
	}))
	wantCode(t, err, contracts.CodeInvalidParams)

	// 把 a.example 的 key 绑定到 b.example 同样拒绝：同一 key 不得跨 host 复用。
	_, err = sub.Submit(ctx, t07Submit(scope, "indexnow_key", map[string]any{
		"site": "b.example", "key": key,
	}))
	wantCode(t, err, contracts.CodeInvalidParams)

	// 同一 host 已绑定 key 后，用其它 key 覆盖同样拒绝。
	otherKey := "duplicate-key-1234567890"
	_, err = sub.Submit(ctx, t07Submit(scope, "indexnow_key", map[string]any{
		"site": "a.example", "key": otherKey,
	}))
	wantCode(t, err, contracts.CodeInvalidParams)

	// 从未绑定 key 的 host：拒绝。
	_, err = sub.Submit(ctx, t07Submit(scope, "indexnow", map[string]any{
		"urls": []string{"https://c.example/x"},
	}))
	wantCode(t, err, contracts.CodeInvalidParams)

	// 单次提交跨多个 host：拒绝。
	_, err = sub.Submit(ctx, t07Submit(scope, "indexnow", map[string]any{
		"urls": []string{"https://a.example/x", "https://b.example/x"},
	}))
	wantCode(t, err, contracts.CodeInvalidParams)

	fake.mu.Lock()
	postedAfterRejects := fake.posted
	fake.mu.Unlock()
	if postedAfterRejects != 0 {
		t.Fatalf("被拒绝的提交不应触达 IndexNow: %d", postedAfterRejects)
	}

	if _, err := sub.Submit(ctx, t07Submit(scope, "indexnow", map[string]any{
		"urls": []string{"https://a.example/x"},
	})); err != nil {
		t.Fatalf("a.example 使用自身 key 应成功: %v", err)
	}
}

// t07WritePackage 在测试目录写入一个 provider 包。
func t07WritePackage(t *testing.T, root, packageName, version, entry string) string {
	t.Helper()
	dir := filepath.Join(root, "node_modules", filepath.FromSlash(packageName))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("创建包目录失败: %v", err)
	}
	manifest := map[string]any{
		"name":    packageName,
		"version": version,
		"seo": map[string]any{
			"apiVersion": 1,
			"providers":  []string{entry},
		},
	}
	raw, _ := json.Marshal(manifest)
	if err := os.WriteFile(filepath.Join(dir, "package.json"), raw, 0o644); err != nil {
		t.Fatalf("写入 package.json 失败: %v", err)
	}
	if entry == "./index.js" {
		if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte("export default () => {}\n"), 0o644); err != nil {
			t.Fatalf("写入入口失败: %v", err)
		}
	}
	return dir
}

func t07Integrity(t *testing.T, packageJSON string) string {
	t.Helper()
	raw, err := os.ReadFile(packageJSON)
	if err != nil {
		t.Fatalf("读取 package.json 失败: %v", err)
	}
	sum := sha256.Sum256(raw)
	return "sha256-" + base64.StdEncoding.EncodeToString(sum[:])
}

// t07Runner 记录是否被调用，用于验证禁用扩展不执行 JS。
type t07Runner struct{ calls int }

func (r *t07Runner) Run(context.Context, string, string, ...string) ([]byte, []byte, error) {
	r.calls++
	return []byte(`{}`), nil, nil
}

// TestExtensionIntegrity 验证精确版本、清单 hash、integrity 与禁用降级。
func TestExtensionIntegrity(t *testing.T) {
	root := t.TempDir()
	dir := t07WritePackage(t, root, "@acme/thing", "1.2.3", "./index.js")
	integrity := t07Integrity(t, filepath.Join(dir, "package.json"))

	good := extensions.Record{
		ID: "acme-thing", Package: "@acme/thing", Version: "1.2.3",
		Integrity: integrity, Enabled: true,
	}
	if _, err := extensions.VerifyPackage(root, good); err != nil {
		t.Fatalf("合法包校验失败: %v", err)
	}

	badIntegrity := good
	badIntegrity.Integrity = "sha256-AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	_, err := extensions.VerifyPackage(root, badIntegrity)
	wantCode(t, err, contracts.CodeInvalidParams)

	badVersion := good
	badVersion.Version = "1.2.4"
	_, err = extensions.VerifyPackage(root, badVersion)
	wantCode(t, err, contracts.CodeInvalidParams)

	badID := good
	badID.ID = "../escape"
	_, err = extensions.VerifyPackage(root, badID)
	wantCode(t, err, contracts.CodeInvalidParams)

	runner := &t07Runner{}
	host := &extensions.Host{
		PackagesDir: root,
		Records:     []extensions.Record{{ID: good.ID, Package: good.Package, Version: good.Version, Integrity: good.Integrity, Enabled: false}},
		NodePath:    "node",
		WorkerPath:  filepath.Join(root, "worker.mjs"),
		Runner:      runner,
	}
	_, err = host.Run(context.Background(), good.ID, "sample", json.RawMessage(`{}`))
	wantCode(t, err, extensions.CodeDisabled)
	if runner.calls != 0 {
		t.Fatalf("禁用扩展不应启动 worker，实际调用 %d 次", runner.calls)
	}
}

// TestExtensionEscape 验证路径穿越与符号链接越界被拒绝。
func TestExtensionEscape(t *testing.T) {
	// 入口使用 ../ 穿越。
	root := t.TempDir()
	dir := t07WritePackage(t, root, "thing", "1.0.0", "../../evil.js")
	rec := extensions.Record{
		ID: "thing", Package: "thing", Version: "1.0.0",
		Integrity: t07Integrity(t, filepath.Join(dir, "package.json")), Enabled: true,
	}
	_, err := extensions.VerifyPackage(root, rec)
	wantCode(t, err, contracts.CodeInvalidParams)

	// 绝对路径入口。
	root = t.TempDir()
	dir = t07WritePackage(t, root, "thing", "1.0.0", "/etc/passwd")
	rec.Integrity = t07Integrity(t, filepath.Join(dir, "package.json"))
	_, err = extensions.VerifyPackage(root, rec)
	wantCode(t, err, contracts.CodeInvalidParams)

	// 包目录本身是指向外部目录的符号链接。
	root = t.TempDir()
	outside := t.TempDir()
	outsidePkg := t07WritePackage(t, outside, "thing", "1.0.0", "./index.js")
	if err := os.MkdirAll(filepath.Join(root, "node_modules"), 0o755); err != nil {
		t.Fatalf("创建 node_modules 失败: %v", err)
	}
	if err := os.Symlink(outsidePkg, filepath.Join(root, "node_modules", "thing")); err != nil {
		t.Skipf("当前文件系统不支持符号链接: %v", err)
	}
	rec.Integrity = t07Integrity(t, filepath.Join(outsidePkg, "package.json"))
	_, err = extensions.VerifyPackage(root, rec)
	wantCode(t, err, contracts.CodeInvalidParams)

	// 入口文件符号链接指向包外。
	root = t.TempDir()
	dir = t07WritePackage(t, root, "thing", "1.0.0", "./index.js")
	secret := filepath.Join(t.TempDir(), "secret.js")
	if err := os.WriteFile(secret, []byte("secret"), 0o644); err != nil {
		t.Fatalf("写入外部文件失败: %v", err)
	}
	if err := os.Remove(filepath.Join(dir, "index.js")); err != nil {
		t.Fatalf("删除入口失败: %v", err)
	}
	if err := os.Symlink(secret, filepath.Join(dir, "index.js")); err != nil {
		t.Skipf("当前文件系统不支持符号链接: %v", err)
	}
	rec.Integrity = t07Integrity(t, filepath.Join(dir, "package.json"))
	_, err = extensions.VerifyPackage(root, rec)
	wantCode(t, err, contracts.CodeInvalidParams)
}

// TestBuildOverwrite 验证模板覆盖保护：已存在文件默认拒绝。
func TestBuildOverwrite(t *testing.T) {
	ctx := context.Background()
	builder := sitebuilder.New()

	// 非空目录直接拒绝，原文件保持不变。
	dir := filepath.Join(t.TempDir(), "site")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	keep := filepath.Join(dir, "keep.txt")
	if err := os.WriteFile(keep, []byte("original"), 0o644); err != nil {
		t.Fatalf("写入保护文件失败: %v", err)
	}
	_, err := builder.Plan(ctx, sitebuilder.SitePlan{Dir: dir, Name: "Demo", Domain: "example.com"})
	wantCode(t, err, contracts.CodeInvalidParams)
	if body, _ := os.ReadFile(keep); string(body) != "original" {
		t.Fatalf("被拒绝的建站改了已有文件: %q", body)
	}

	// 全新目录可以生成，并写入与 hostname 绑定的 IndexNow key 文件。
	fresh := filepath.Join(t.TempDir(), "fresh")
	plan, err := builder.Plan(ctx, sitebuilder.SitePlan{Dir: fresh, Name: "Demo", Domain: "example.com"})
	if err != nil {
		t.Fatalf("规划失败: %v", err)
	}
	if _, err := builder.Apply(ctx, plan); err != nil {
		t.Fatalf("应用计划失败: %v", err)
	}
	configPath := filepath.Join(fresh, "site.config.json")
	rawConfig, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("读取 site.config.json 失败: %v", err)
	}
	var config map[string]any
	if err := json.Unmarshal(rawConfig, &config); err != nil {
		t.Fatalf("解析 site.config.json 失败: %v", err)
	}
	if config["indexNowKey"] != plan.IndexNowKey || config["domain"] != "example.com" {
		t.Fatalf("站点配置不符: %v", config)
	}
	keyFile := filepath.Join(fresh, "public", plan.IndexNowKey+".txt")
	if body, err := os.ReadFile(keyFile); err != nil || string(body) != plan.IndexNowKey {
		t.Fatalf("key 文件不符: %q (%v)", body, err)
	}

	// 第二次应用（即使计划相同）必须拒绝覆盖。
	if _, err := builder.Apply(ctx, plan); err != nil {
		// 允许实现拒绝在建站目录已存在时；但核心要求是文件不被覆盖。
		if body, _ := os.ReadFile(configPath); string(body) != string(rawConfig) {
			t.Fatalf("重复应用覆盖了已有配置")
		}
	} else {
		t.Fatalf("重复应用应对已存在文件报错")
	}
}

// t07FakeDeployer 是部署替身，不访问真实账号。
type t07FakeDeployer struct {
	current string
	calls   int
}

func (d *t07FakeDeployer) Current(context.Context, string) (string, error) { return d.current, nil }

func (d *t07FakeDeployer) Deploy(_ context.Context, plan sitebuilder.DeployPlan) (string, error) {
	d.calls++
	return "deploy-new", nil
}

// TestDeployApproval 验证部署审批绑定与回滚值记录。
func TestDeployApproval(t *testing.T) {
	resetDB(t)
	ws, site := seedSite(t, "deploy")
	scope := siteScope(ws, site)
	ctx := context.Background()

	builder := sitebuilder.New()
	builder.Store = testStore
	fake := &t07FakeDeployer{current: "deploy-old"}
	builder.Deployer = fake

	dir := filepath.Join(t.TempDir(), "site")
	plan, err := builder.Plan(ctx, sitebuilder.SitePlan{Dir: dir, Name: "Demo", Domain: "example.com"})
	if err != nil {
		t.Fatalf("规划失败: %v", err)
	}
	if _, err := builder.Apply(ctx, plan); err != nil {
		t.Fatalf("应用计划失败: %v", err)
	}
	if _, err := builder.Build(ctx, dir); err != nil {
		t.Fatalf("构建失败: %v", err)
	}

	request := sitebuilder.DeployRequest{Scope: scope, Dir: dir, Domain: "example.com"}
	_, err = builder.Deploy(ctx, request)
	wantCode(t, err, contracts.CodeApprovalRequired)
	if fake.calls != 0 {
		t.Fatalf("未审批时不应调用部署器")
	}

	params := sitebuilder.DeployParams(request)
	hash, err := policy.HashParams(params)
	if err != nil {
		t.Fatalf("计算审批哈希失败: %v", err)
	}
	var approvalID string
	if err := testAdmin.QueryRow(ctx, `
		INSERT INTO approvals(workspace_id, site_id, operation, target, params_hash, status, expires_at)
		VALUES ($1, $2, 'site.deploy', 'example.com', $3, 'approved', now() + interval '1 hour')
		RETURNING id::text
	`, ws, site, hash).Scan(&approvalID); err != nil {
		t.Fatalf("插入审批失败: %v", err)
	}

	// 审批绑定其他参数（域名）时必须拒绝。
	request.Domain = "other.example"
	request.ApprovalID = approvalID
	_, err = builder.Deploy(ctx, request)
	wantCode(t, err, contracts.CodeApprovalMismatch)

	request.Domain = "example.com"
	result, err := builder.Deploy(ctx, request)
	if err != nil {
		t.Fatalf("已审批部署失败: %v", err)
	}
	if result.RollbackTo != "deploy-old" || result.DeploymentID != "deploy-new" {
		t.Fatalf("部署与回滚值不符: %+v", result)
	}
	if fake.calls != 1 {
		t.Fatalf("部署器调用次数 = %d，期望 1", fake.calls)
	}

	// 出站 MCP 客户端只暴露显式注册动作：未注册动作在发出前被拒绝。
	client := mcp.NewOutboundClient(contracts.NewRegistry(), nil)
	_, err = client.Call(ctx, contracts.Request{Operation: "provider.freeform.action"})
	wantCode(t, err, contracts.CodeUnknownOperation)
	_, err = client.Call(ctx, contracts.Request{Operation: "submit"} /* 顶层分组不可执行 */)
	wantCode(t, err, contracts.CodeUnknownOperation)
	_, err = client.Call(ctx, contracts.Request{Operation: "site new"})
	wantCode(t, err, contracts.CodeUnknownOperation)
	// 已注册动作通过白名单后交给传输层；无传输时明确 not_implemented。
	_, err = client.Call(ctx, contracts.Request{Operation: "submit.indexnow"})
	wantCode(t, err, contracts.CodeNotImplemented)
}
