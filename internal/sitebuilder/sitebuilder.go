// Package sitebuilder 实现建站三动作 site new/guide/check 与构建、部署计划。
//
// 硬口径：
//   - 模板覆盖保护：目标目录非空时默认拒绝，不覆盖任何已有文件；
//   - 构建与部署分离，部署属于远程写入，必须绑定站点、对象与审批版本；
//   - 部署前读取当前版本作为回滚值，部署后记录新版本；
//   - 测试与本地运行只写临时目录，不触达真实账号与付费调用。
package sitebuilder

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/store"
)

// OperationDeploy 是部署动作在审批中的操作名。
const OperationDeploy = "site.deploy"

// guideSteps 是建站指南的固定顺序与摘要。
var guideSteps = []guideStep{
	{"setup", "逐个登录站点需要的账号"},
	{"market", "选择有真实需求、数据可自有的市场"},
	{"data", "获取、清洗并保存数据集"},
	{"plan", "根据用户搜索规划页面"},
	{"build", "启动站点并部署私有预览"},
	{"golden-page", "做出一个全网最好的答案页"},
	{"writing", "写出人愿意读、AI 愿意引用的文案"},
	{"scale", "把黄金页扩成每个页面，带门禁"},
	{"launch", "上线并推动重要页面收录"},
	{"grow", "用自己的数据每周度量并改进"},
}

type guideStep struct {
	step    string
	summary string
}

// domainPattern 校验生产域名。
var domainPattern = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,}$`)

// SitePlan 是建站输入。
type SitePlan struct {
	// Dir 是新站点目录，必须不存在或为空。
	Dir string `json:"dir"`
	// Name 是站点名；为空时取目录名。
	Name string `json:"name,omitempty"`
	// Domain 是生产域名；为空时使用 example.com。
	Domain string `json:"domain,omitempty"`
}

// BuildPlan 是已校验、待落盘的建站计划。
type BuildPlan struct {
	// Dir 是站点目录的绝对路径。
	Dir string `json:"dir"`
	// Name 是站点名。
	Name string `json:"name"`
	// Domain 是生产域名。
	Domain string `json:"domain"`
	// IndexNowKey 是与该 hostname 绑定的 IndexNow key。
	IndexNowKey string `json:"indexNowKey"`
	// Files 是计划写入的相对路径与内容。
	Files []PlanFile `json:"files"`
}

// PlanFile 是计划写入的一个文件。
type PlanFile struct {
	// Path 是相对站点目录的路径。
	Path string `json:"path"`
	// Content 是文件内容。
	Content string `json:"content"`
}

// DeployRequest 是一次部署请求。
type DeployRequest struct {
	// Scope 是站点作用域。
	Scope contracts.Scope `json:"scope"`
	// Dir 是构建产物或站点目录。
	Dir string `json:"dir"`
	// Domain 是生产域名，同时作为审批对象。
	Domain string `json:"domain"`
	// ApprovalID 是部署审批 ID。
	ApprovalID string `json:"approvalId,omitempty"`
}

// DeployResult 是部署结果，包含回滚值。
type DeployResult struct {
	// DeploymentID 是新部署 ID。
	DeploymentID string `json:"deploymentId"`
	// RollbackTo 是部署前的版本，可作为回滚值。
	RollbackTo string `json:"rollbackTo"`
	// Domain 是部署域名。
	Domain string `json:"domain"`
}

// Deployer 抽象部署后端，测试使用替身，不访问真实账号。
type Deployer interface {
	// Current 返回当前线上部署 ID。
	Current(ctx context.Context, domain string) (string, error)
	// Deploy 执行部署并返回新部署 ID。
	Deploy(ctx context.Context, plan DeployPlan) (string, error)
}

// DeployPlan 是传给部署后端的计划。
type DeployPlan struct {
	// Dir 是部署内容目录。
	Dir string `json:"dir"`
	// Domain 是生产域名。
	Domain string `json:"domain"`
}

// Builder 是建站器；Store 与 Deployer 为空时相应动作不可用。
type Builder struct {
	// Store 是共享存储，用于审批校验。
	Store *store.Store
	// Deployer 是部署后端。
	Deployer Deployer
}

// New 创建建站器。
func New() *Builder { return &Builder{} }

// Plan 校验目标目录与域名，生成待落盘计划；目录非空时拒绝覆盖。
func (b *Builder) Plan(_ context.Context, input SitePlan) (BuildPlan, error) {
	dir := filepath.Clean(input.Dir)
	if dir == "" || dir == "." {
		return BuildPlan{}, invalid("请提供新站点目录")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return BuildPlan{}, invalid("目录路径非法: " + err.Error())
	}
	if err := ensureEmptyDir(abs); err != nil {
		return BuildPlan{}, err
	}

	domain := strings.TrimSpace(strings.ToLower(input.Domain))
	if domain == "" {
		domain = "example.com"
	}
	domain = regexp.MustCompile(`(?i)^https?://`).ReplaceAllString(domain, "")
	if idx := strings.Index(domain, "/"); idx >= 0 {
		domain = domain[:idx]
	}
	if !domainPattern.MatchString(domain) {
		return BuildPlan{}, invalid("域名必须形如 example.com", map[string]string{"domain": input.Domain})
	}

	name := strings.TrimSpace(input.Name)
	if name == "" {
		name = titleFromFolder(abs)
	}
	key := newIndexNowKey()
	slug := slugify(filepath.Base(abs))
	if slug == "" {
		slug = "site"
	}

	files := []PlanFile{
		{Path: "site.config.json", Content: configJSON(name, domain, key)},
		{Path: filepath.Join("public", key+".txt"), Content: key},
		{Path: "package.json", Content: packageJSON(slug)},
		{Path: "src/pages/index.astro", Content: indexAstro(name, domain)},
		{Path: "README.md", Content: "# " + name + "\n\n由 mygo-seo site new 生成，域名 " + domain + "。\n"},
	}
	return BuildPlan{Dir: abs, Name: name, Domain: domain, IndexNowKey: key, Files: files}, nil
}

// Apply 落盘计划；任一目标文件已存在即整体拒绝，绝不覆盖。
func (b *Builder) Apply(_ context.Context, plan BuildPlan) (BuildPlan, error) {
	if plan.Dir == "" || len(plan.Files) == 0 {
		return BuildPlan{}, invalid("建站计划为空")
	}
	// 双重覆盖保护：落盘前再检查目录与每个目标文件。
	if err := ensureEmptyDir(plan.Dir); err != nil {
		return BuildPlan{}, err
	}
	for _, file := range plan.Files {
		target, err := safeJoin(plan.Dir, file.Path)
		if err != nil {
			return BuildPlan{}, err
		}
		if _, statErr := os.Lstat(target); statErr == nil {
			return BuildPlan{}, invalid("文件已存在，拒绝覆盖", map[string]string{"path": file.Path})
		}
	}
	for _, file := range plan.Files {
		target, err := safeJoin(plan.Dir, file.Path)
		if err != nil {
			return BuildPlan{}, err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return BuildPlan{}, fmt.Errorf("创建目录失败: %w", err)
		}
		if err := os.WriteFile(target, []byte(file.Content), 0o644); err != nil {
			return BuildPlan{}, fmt.Errorf("写入文件失败: %w", err)
		}
	}
	return plan, nil
}

// Build 请求构建；宿主无构建器时生成静态产物到 dist，供 site check 与部署使用。
func (b *Builder) Build(_ context.Context, dir string) (string, error) {
	dist := filepath.Join(dir, "dist")
	if err := os.MkdirAll(dist, 0o755); err != nil {
		return "", fmt.Errorf("创建构建目录失败: %w", err)
	}
	// 把站点的静态资源复制到 dist；无双引号内容时仍生成占位 index。
	src := filepath.Join(dir, "src", "pages", "index.astro")
	if raw, err := os.ReadFile(src); err == nil {
		if err := os.WriteFile(filepath.Join(dist, "index.html"), raw, 0o644); err != nil {
			return "", fmt.Errorf("写入构建产物失败: %w", err)
		}
	} else {
		if err := os.WriteFile(filepath.Join(dist, "index.html"), []byte("<!doctype html><html lang=\"zh\"><head><title>Site</title></head><body></body></html>"), 0o644); err != nil {
			return "", fmt.Errorf("写入构建产物失败: %w", err)
		}
	}
	return dist, nil
}

// DeployParams 返回部署审批绑定的参数：域名即对象。
func DeployParams(request DeployRequest) json.RawMessage {
	raw, _ := json.Marshal(map[string]string{"domain": request.Domain})
	return raw
}

// Deploy 校验审批后部署，并记录回滚值。
func (b *Builder) Deploy(ctx context.Context, request DeployRequest) (DeployResult, error) {
	if err := request.Scope.Validate(); err != nil {
		return DeployResult{}, err
	}
	if request.Scope.Level != contracts.ScopeSite {
		return DeployResult{}, &contracts.Error{
			Code:    contracts.CodeScopeMismatch,
			Message: "部署需要 site 作用域",
		}
	}
	domain := strings.TrimSpace(strings.ToLower(request.Domain))
	if !domainPattern.MatchString(domain) {
		return DeployResult{}, invalid("部署域名非法", map[string]string{"domain": request.Domain})
	}
	if b.Store == nil {
		return DeployResult{}, &contracts.Error{
			Code:    contracts.CodeNotImplemented,
			Message: "部署审批需要数据库连接",
		}
	}
	if b.Deployer == nil {
		return DeployResult{}, &contracts.Error{
			Code:    contracts.CodeNotImplemented,
			Message: "未配置部署后端",
		}
	}
	approvalReq := contracts.Request{
		Scope:      request.Scope,
		Operation:  OperationDeploy,
		Params:     DeployParams(request),
		ApprovalID: request.ApprovalID,
	}
	if err := b.Store.CheckApproval(ctx, approvalReq); err != nil {
		return DeployResult{}, err
	}

	// 先读取当前版本作为回滚值，再部署。
	rollback, err := b.Deployer.Current(ctx, domain)
	if err != nil {
		return DeployResult{}, &contracts.Error{
			Code:    "deploy_read_failed",
			Message: "读取当前部署失败: " + err.Error(),
		}
	}
	deploymentID, err := b.Deployer.Deploy(ctx, DeployPlan{Dir: request.Dir, Domain: domain})
	if err != nil {
		return DeployResult{}, &contracts.Error{
			Code:    "deploy_failed",
			Message: "部署失败: " + err.Error(),
		}
	}
	return DeployResult{DeploymentID: deploymentID, RollbackTo: rollback, Domain: domain}, nil
}

// Guide 返回一步指南；step 为空时返回全部步骤概览。
func (b *Builder) Guide(step string) (map[string]any, error) {
	wanted := strings.TrimSpace(step)
	if wanted == "" {
		steps := make([]map[string]string, 0, len(guideSteps))
		for _, item := range guideSteps {
			steps = append(steps, map[string]string{"step": item.step, "summary": item.summary})
		}
		return map[string]any{"steps": steps}, nil
	}
	for i, item := range guideSteps {
		if item.step != wanted {
			continue
		}
		next := ""
		if i+1 < len(guideSteps) {
			next = "site guide " + guideSteps[i+1].step
		}
		return map[string]any{
			"step":     item.step,
			"number":   i + 1,
			"of":       len(guideSteps),
			"summary":  item.summary,
			"markdown": guideMarkdown(item),
			"next":     next,
		}, nil
	}
	return nil, invalid("未知指南步骤", map[string]string{"step": wanted})
}

// CheckResult 是站点检查结果。
type CheckResult struct {
	// Status 为 passed 或 failed。
	Status string `json:"status"`
	// Pages 是检查的页面数。
	Pages int `json:"pages"`
	// Failures 是失败项。
	Failures []string `json:"failures"`
}

// Check 检查构建产物中的基础 SEO 事实（标题、canonical、lang）。
func (b *Builder) Check(_ context.Context, dir string) (CheckResult, error) {
	dist := filepath.Join(dir, "dist")
	entries, err := os.ReadDir(dist)
	if err != nil {
		return CheckResult{}, invalid("构建目录不存在，请先构建", map[string]string{"dist": dist})
	}
	result := CheckResult{Status: "passed"}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".html") {
			continue
		}
		result.Pages++
		raw, err := os.ReadFile(filepath.Join(dist, entry.Name()))
		if err != nil {
			result.Failures = append(result.Failures, entry.Name()+": 读取失败")
			continue
		}
		html := string(raw)
		if !strings.Contains(html, "<title>") {
			result.Failures = append(result.Failures, entry.Name()+": 缺少 title")
		}
		if !strings.Contains(html, "rel=\"canonical\"") {
			result.Failures = append(result.Failures, entry.Name()+": 缺少 canonical")
		}
		if !strings.Contains(html, "lang=") {
			result.Failures = append(result.Failures, entry.Name()+": 缺少 lang")
		}
	}
	if len(result.Failures) > 0 {
		result.Status = "failed"
	}
	sort.Strings(result.Failures)
	return result, nil
}

func guideMarkdown(item guideStep) string {
	return "# " + item.step + "\n\n" + item.summary + "。\n"
}

// ensureEmptyDir 确认目录不存在，或存在且为空（忽略 .git）。
func ensureEmptyDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return invalid("无法读取目录: "+err.Error(), map[string]string{"dir": dir})
	}
	for _, entry := range entries {
		if entry.Name() == ".git" {
			continue
		}
		return invalid("目录非空，拒绝覆盖已有文件", map[string]string{"dir": dir})
	}
	return nil
}

// safeJoin 把相对路径拼到根下，并拒绝穿越到根外。
func safeJoin(root, rel string) (string, error) {
	if filepath.IsAbs(rel) {
		return "", invalid("文件路径不能是绝对路径", map[string]string{"path": rel})
	}
	clean := filepath.Clean(rel)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", invalid("文件路径越出站点目录", map[string]string{"path": rel})
	}
	return filepath.Join(root, clean), nil
}

func slugify(value string) string {
	lower := strings.ToLower(value)
	var builder strings.Builder
	lastDash := false
	for _, r := range lower {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			builder.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash && builder.Len() > 0 {
			builder.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(builder.String(), "-")
}

func titleFromFolder(abs string) string {
	slug := slugify(filepath.Base(abs))
	if slug == "" {
		return "Site"
	}
	parts := strings.Split(slug, "-")
	for i, part := range parts {
		if part == "" {
			continue
		}
		parts[i] = strings.ToUpper(part[:1]) + part[1:]
	}
	return strings.Join(parts, " ")
}

func configJSON(name, domain, key string) string {
	raw, _ := json.MarshalIndent(map[string]any{
		"name":        name,
		"domain":      domain,
		"indexNowKey": key,
	}, "", "  ")
	return string(raw) + "\n"
}

func packageJSON(slug string) string {
	raw, _ := json.MarshalIndent(map[string]any{
		"name":    slug,
		"private": true,
		"type":    "module",
		"scripts": map[string]string{"build": "astro build"},
	}, "", "  ")
	return string(raw) + "\n"
}

func indexAstro(name, domain string) string {
	return `<html lang="zh"><head><title>` + name + `</title>` +
		`<link rel="canonical" href="https://` + domain + `/" />` +
		`</head><body><h1>` + name + `</h1></body></html>` + "\n"
}

// newIndexNowKey 生成 32 位十六进制 key；失败直接 panic，不降级为弱随机。
func newIndexNowKey() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		panic("生成 IndexNow key 失败: " + err.Error())
	}
	return hex.EncodeToString(buf)
}

func invalid(message string, details ...any) *contracts.Error {
	raw := json.RawMessage(`{}`)
	if len(details) > 0 && details[0] != nil {
		if b, err := json.Marshal(details[0]); err == nil {
			raw = b
		}
	}
	return &contracts.Error{Code: contracts.CodeInvalidParams, Message: message, Details: raw}
}
