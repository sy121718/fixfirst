package native

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/reports"
)

func init() {
	AddFactory(func(deps Deps) []Workflow {
		return []Workflow{
			{Skill: "content-writer", Steps: []string{"skill.content-writer"}, Run: func(ctx context.Context, in Input) (contracts.Result, error) {
				return runContentWriter(ctx, deps, in)
			}},
			{Skill: "content-auditor", Steps: []string{"skill.content-auditor"}, Run: func(ctx context.Context, in Input) (contracts.Result, error) {
				return runContentAuditor(ctx, deps, in)
			}},
		}
	})
}

type contentState struct {
	SchemaVersion int    `json:"schemaVersion"`
	Status        string `json:"status"`
	Site          string `json:"site,omitempty"`
	Writer        string `json:"writer,omitempty"`
	Auditor       string `json:"auditor,omitempty"`
	UpdatedAt     string `json:"updatedAt,omitempty"`
}

type contentSource struct {
	ID         string `json:"id"`
	URL        string `json:"url"`
	Title      string `json:"title"`
	AccessedAt string `json:"accessedAt"`
}

type contentClaim struct {
	ID        string   `json:"id"`
	Text      string   `json:"text"`
	SourceIDs []string `json:"sourceIds"`
	Verified  bool     `json:"verified"`
}

type contentLink struct {
	URL    string `json:"url"`
	Anchor string `json:"anchor"`
	Kind   string `json:"kind,omitempty"`
}

type contentMeta struct {
	Title           string `json:"title"`
	MetaDescription string `json:"metaDescription"`
	Slug            string `json:"slug"`
	Canonical       string `json:"canonical,omitempty"`
}

type contentWP struct {
	Ready  bool   `json:"ready"`
	PostID string `json:"postId,omitempty"`
}

type contentAudit struct {
	Auditor   string            `json:"auditor"`
	Verdict   string            `json:"verdict"`
	CheckedAt string            `json:"checkedAt"`
	Checks    map[string]string `json:"checks,omitempty"`
	Notes     string            `json:"notes,omitempty"`
}

// contentRunV3 是 Schema v3 的 run.json 结构，与 /home/sky/project/seo/ content-writer/auditor v3 对齐。
type contentRunV3 struct {
	SchemaVersion  int               `json:"schemaVersion"`
	Status         string            `json:"status"`
	Site           string            `json:"site,omitempty"`
	ArticleFormat  string            `json:"articleFormat,omitempty"`
	EvidenceMode   string            `json:"evidenceMode,omitempty"`
	People         contentPeopleV3   `json:"people"`
	PolicySnapshot map[string]string `json:"policySnapshot,omitempty"`
	UpdatedAt      string            `json:"updatedAt,omitempty"`
}

type contentPeopleV3 struct {
	Writer          string `json:"writer,omitempty"`
	Auditor         string `json:"auditor,omitempty"`
	BriefApprover   string `json:"briefApprover,omitempty"`
	PublishApprover string `json:"publishApprover,omitempty"`
}

// publishManifestV3 是 Schema v3 的 publish-manifest.json 结构。
type publishManifestV3 struct {
	Title             string   `json:"title"`
	MetaDescription   string   `json:"metaDescription"`
	Slug              string   `json:"slug"`
	FocusKeyword      string   `json:"focusKeyword,omitempty"`
	SecondaryKeywords []string `json:"secondaryKeywords,omitempty"`
	Canonical         string   `json:"canonical,omitempty"`
	Ready             bool     `json:"ready,omitempty"`
	PostID            string   `json:"postId,omitempty"`
}

var (
	v3BodyH1Re       = regexp.MustCompile(`(?i)<h1\b`)
	v3LeakedTokenRe  = regexp.MustCompile(`\([CS]\d+\)`)
	v3ExtFontRe      = regexp.MustCompile(`(?i)(fonts\.googleapis\.com|@import\s+url)`)
	v3FabricatedRe   = regexp.MustCompile(`(?i)\b(we\s+tested|our\s+lab\s+tests?|in\s+our\s+hands-on\s+tests?|we\s+vaped|after\s+testing\s+for\s+\d+)\b`)
	v3ScannableTagRe = regexp.MustCompile(`(?i)(<(table|ul|ol|details|figure)\b|seo-summary-card|seo-split-grid|seo-product-card|seo-callout)`)
)

// ContentValidation 是确定性内容门禁结果。
type ContentValidation struct {
	Verdict  string            `json:"verdict"`
	Errors   []string          `json:"errors"`
	Warnings []string          `json:"warnings"`
	Checks   map[string]string `json:"checks"`
}

var slugPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

func runContentWriter(ctx context.Context, deps Deps, in Input) (contracts.Result, error) {
	params, err := in.ParamsMap()
	if err != nil {
		return contracts.Result{}, err
	}
	runDir, err := contentRunDir(deps, params)
	if err != nil {
		return contracts.Result{}, err
	}
	action, _ := params.String("action")
	if action == "" {
		action = "validate"
	}
	switch action {
	case "init":
		if err := initContentRun(runDir, params); err != nil {
			return contracts.Result{}, &contracts.Error{Code: "content_init_failed", Message: err.Error()}
		}
		return JSON(contracts.StatusComplete, map[string]any{"runDir": runDir, "action": "init"}, nil)
	case "validate":
		report, err := validateContentRun(runDir)
		if err != nil {
			return contracts.Result{}, &contracts.Error{Code: "content_validate_failed", Message: err.Error()}
		}
		status := contracts.StatusComplete
		if report.Verdict != "pass" {
			status = contracts.StatusPartial
		}
		return JSON(status, report, report.Errors)
	default:
		return contracts.Result{}, &contracts.Error{Code: contracts.CodeInvalidParams, Message: "action 必须是 init 或 validate"}
	}
}

func runContentAuditor(_ context.Context, deps Deps, in Input) (contracts.Result, error) {
	params, err := in.ParamsMap()
	if err != nil {
		return contracts.Result{}, err
	}
	runDir, err := contentRunDir(deps, params)
	if err != nil {
		return contracts.Result{}, err
	}
	auditor, _ := params.String("auditor")
	if auditor == "" {
		return contracts.Result{}, &contracts.Error{Code: contracts.CodeApprovalRequired, Message: "缺少 auditor 身份"}
	}
	role, _ := params.String("role")
	if role != "" && role != "auditor" {
		return contracts.Result{}, &contracts.Error{Code: "writer_cannot_audit", Message: "只有独立 auditor 角色可以审核"}
	}
	if isV2ContentRun(runDir) {
		return runContentAuditorV2(runDir, auditor)
	}
	return runContentAuditorV3(runDir, auditor)
}

func isV2ContentRun(runDir string) bool {
	state, err := readContentJSON[contentState](filepath.Join(runDir, "state.json"))
	return err == nil && state.SchemaVersion == 2
}

func runContentAuditorV2(runDir, auditor string) (contracts.Result, error) {
	state, err := readContentJSON[contentState](filepath.Join(runDir, "state.json"))
	if err != nil {
		return contracts.Result{}, &contracts.Error{Code: "content_state_missing", Message: err.Error()}
	}
	if state.Writer != "" && state.Writer == auditor {
		return contracts.Result{}, &contracts.Error{Code: "writer_cannot_audit", Message: "writer 不能审核自己的内容"}
	}
	report, err := validateContentRunV2(runDir)
	if err != nil {
		return contracts.Result{}, &contracts.Error{Code: "content_audit_failed", Message: err.Error()}
	}
	if _, statErr := os.Stat(filepath.Join(runDir, "policy.md")); statErr != nil {
		report.Verdict = "blocked"
		report.Errors = append(report.Errors, "缺少站点策略快照 policy.md")
	}
	audit := contentAudit{Auditor: auditor, Verdict: report.Verdict, CheckedAt: time.Now().UTC().Format(time.RFC3339)}
	if err := writeContentJSON(filepath.Join(runDir, "audit.json"), audit); err != nil {
		return contracts.Result{}, &contracts.Error{Code: "io_error", Message: err.Error()}
	}
	state.Auditor = auditor
	state.Status = "audit"
	state.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	if err := writeContentJSON(filepath.Join(runDir, "state.json"), state); err != nil {
		return contracts.Result{}, &contracts.Error{Code: "io_error", Message: err.Error()}
	}
	status := contracts.StatusComplete
	if report.Verdict != "pass" {
		status = contracts.StatusPartial
	}
	return JSON(status, map[string]any{"runDir": runDir, "audit": audit, "validation": report}, report.Errors)
}

func runContentAuditorV3(runDir, auditor string) (contracts.Result, error) {
	run, err := readContentJSON[contentRunV3](filepath.Join(runDir, "run.json"))
	if err != nil {
		return contracts.Result{}, &contracts.Error{Code: "content_state_missing", Message: err.Error()}
	}
	if run.People.Writer != "" && strings.EqualFold(run.People.Writer, auditor) {
		return contracts.Result{}, &contracts.Error{Code: "writer_cannot_audit", Message: "writer 不能审核自己的内容"}
	}
	report, err := validateContentRunV3(runDir)
	if err != nil {
		return contracts.Result{}, &contracts.Error{Code: "content_audit_failed", Message: err.Error()}
	}
	if len(run.PolicySnapshot) == 0 {
		report.Verdict = "blocked"
		report.Checks["policy_and_isolation"] = "fail"
		report.Errors = append(report.Errors, "policy_and_isolation: run.json 缺少内联 policySnapshot")
	}
	audit := contentAudit{
		Auditor:   auditor,
		Verdict:   report.Verdict,
		CheckedAt: time.Now().UTC().Format(time.RFC3339),
		Checks:    report.Checks,
	}
	if err := writeContentJSON(filepath.Join(runDir, "audit.json"), audit); err != nil {
		return contracts.Result{}, &contracts.Error{Code: "io_error", Message: err.Error()}
	}
	run.People.Auditor = auditor
	run.Status = "audit"
	run.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	if err := writeContentJSON(filepath.Join(runDir, "run.json"), run); err != nil {
		return contracts.Result{}, &contracts.Error{Code: "io_error", Message: err.Error()}
	}
	status := contracts.StatusComplete
	if report.Verdict != "pass" {
		status = contracts.StatusPartial
	}
	return JSON(status, map[string]any{"runDir": runDir, "audit": audit, "validation": report}, report.Errors)
}

func contentRunDir(deps Deps, params reports.Params) (string, error) {
	rawDir, err := params.RequiredString("runDir")
	if err != nil {
		return "", &contracts.Error{Code: contracts.CodeInvalidParams, Message: err.Error()}
	}
	var resolved string
	if deps.WorkDir != "" {
		resolved, err = ensureDailyDir(deps.WorkDir, rawDir)
		if err != nil {
			return "", &contracts.Error{Code: contracts.CodeInvalidParams, Message: err.Error()}
		}
	} else {
		clean := filepath.Clean(rawDir)
		if strings.Contains(clean, "..") {
			return "", &contracts.Error{Code: contracts.CodeInvalidParams, Message: "runDir 不允许路径穿越"}
		}
		resolved = clean
	}
	if info, statErr := os.Lstat(resolved); statErr == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", &contracts.Error{Code: contracts.CodeInvalidParams, Message: "runDir 不允许符号链接"}
	}
	return resolved, nil
}

func initContentRun(runDir string, params reports.Params) error {
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		return err
	}
	runPath := filepath.Join(runDir, "run.json")
	if _, err := os.Stat(runPath); err == nil {
		return nil // 幂等：已有 Schema v3 运行目录不覆盖
	}
	if _, err := os.Stat(filepath.Join(runDir, "state.json")); err == nil {
		return nil // 幂等：已有旧 v2 运行目录不覆盖
	}
	site, _ := params.String("site")
	writer, _ := params.String("writer")
	format, _ := params.String("articleFormat")
	evidenceMode, _ := params.String("evidenceMode")
	run := contentRunV3{
		SchemaVersion: 3,
		Status:        "init",
		Site:          site,
		ArticleFormat: format,
		EvidenceMode:  evidenceMode,
		People:        contentPeopleV3{Writer: writer},
		UpdatedAt:     time.Now().UTC().Format(time.RFC3339),
	}
	briefTemplate := `# Content Brief (Schema v3)

## 1. Search Intent & SERP Gap
- Primary Focus Keyword:
- Secondary / Long-Tail & Local Vernacular Keywords (3-6):
- Complex Buyer Question:
- Query Fan-out Sub-Questions (3-5):

## 2. Information Gain & Angle
- Decision-changing value beyond Top-5 SERP:

## 3. Verified Source & Claim Ledger
| ID | Claim | Source Tier | Reference (kb_id or URL) | Verified Date | Notes |
| --- | --- | --- | --- | --- | --- |

## 4. Outline & Internal Link Plan
- Map each H2/H3, table, and FAQ to Fan-out sub-question and target internal links:
`
	files := map[string]string{
		"brief.md":   briefTemplate,
		"draft.html": "",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(runDir, name), []byte(body), 0o644); err != nil {
			return err
		}
	}
	if err := writeContentJSON(filepath.Join(runDir, "publish-manifest.json"), publishManifestV3{}); err != nil {
		return err
	}
	return writeContentJSON(runPath, run)
}

func validateContentRun(runDir string) (ContentValidation, error) {
	if isV2ContentRun(runDir) {
		return validateContentRunV2(runDir)
	}
	return validateContentRunV3(runDir)
}

func validateContentRunV3(runDir string) (ContentValidation, error) {
	report := ContentValidation{Verdict: "pass", Checks: map[string]string{}}
	fail := func(kind, message string) {
		report.Errors = append(report.Errors, kind+": "+message)
		report.Checks[kind] = "fail"
	}
	warn := func(kind, message string) {
		report.Warnings = append(report.Warnings, kind+": "+message)
		if report.Checks[kind] == "" {
			report.Checks[kind] = "warn"
		}
	}

	run, err := readContentJSON[contentRunV3](filepath.Join(runDir, "run.json"))
	if err != nil {
		return report, err
	}
	if run.SchemaVersion != 3 {
		fail("policy_and_isolation", "run.json schemaVersion 必须为 3")
	} else {
		report.Checks["policy_and_isolation"] = "pass"
	}
	switch run.Status {
	case "init", "brief", "draft", "revise", "audit", "approved", "published", "blocked":
	default:
		fail("policy_and_isolation", "未知状态 "+run.Status)
	}
	if run.Status == "blocked" {
		report.Verdict = "blocked"
	}

	briefRaw, err := os.ReadFile(filepath.Join(runDir, "brief.md"))
	brief := string(briefRaw)
	if err != nil || strings.TrimSpace(brief) == "" {
		fail("intent_and_structure", "brief.md 为空")
	} else {
		missingSec := []string{}
		for _, marker := range []string{"## 1.", "## 2.", "## 3.", "## 4."} {
			if !strings.Contains(brief, marker) {
				missingSec = append(missingSec, marker)
			}
		}
		if len(missingSec) > 0 {
			fail("intent_and_structure", "brief.md 缺少必需章节: "+strings.Join(missingSec, ", "))
		} else {
			report.Checks["intent_and_structure"] = "pass"
		}
		if !strings.Contains(brief, "| ID |") {
			fail("factual_and_kb_traceability", "brief.md 第 3 节缺少 Claim Ledger 表格")
		} else {
			report.Checks["factual_and_kb_traceability"] = "pass"
		}
	}

	draftRaw, _ := os.ReadFile(filepath.Join(runDir, "draft.html"))
	draft := string(draftRaw)
	if run.Status != "init" && run.Status != "brief" && strings.TrimSpace(draft) == "" {
		fail("intent_and_structure", "draft.html 为空")
	} else if strings.TrimSpace(draft) != "" {
		if v3BodyH1Re.MatchString(draft) {
			fail("intent_and_structure", "draft.html 正文禁止包含 <h1>")
		}
		if v3LeakedTokenRe.MatchString(draft) {
			fail("factual_and_kb_traceability", "draft.html 残留内部引用标记（如 (C1)/(S1)）")
		}
		if v3ExtFontRe.MatchString(draft) {
			fail("visual_and_meta_readiness", "draft.html 禁止加载外部字体或 @import")
		}
		if !strings.EqualFold(strings.TrimSpace(run.EvidenceMode), "hands_on_tested") && v3FabricatedRe.MatchString(draft) {
			fail("naturalness_and_eeat", "非实测模式禁止使用第一人称实测表述（we tested / our lab tests）")
		} else if report.Checks["naturalness_and_eeat"] == "" {
			report.Checks["naturalness_and_eeat"] = "pass"
		}
		if !v3ScannableTagRe.MatchString(draft) {
			warn("intent_and_structure", "draft.html 缺少可扫读视觉组件（.seo-summary-card / table / ul / details）")
		}
	}

	manifest, err := readContentJSON[publishManifestV3](filepath.Join(runDir, "publish-manifest.json"))
	if err != nil {
		fail("visual_and_meta_readiness", err.Error())
	} else {
		titleLen := utf8.RuneCountInString(strings.TrimSpace(manifest.Title))
		metaLen := utf8.RuneCountInString(strings.TrimSpace(manifest.MetaDescription))
		if titleLen < 10 || titleLen > 70 {
			fail("visual_and_meta_readiness", fmt.Sprintf("title 长度 %d，期望 10–70", titleLen))
		}
		if metaLen < 50 || metaLen > 180 {
			fail("visual_and_meta_readiness", fmt.Sprintf("metaDescription 长度 %d，期望 50–180", metaLen))
		}
		if !slugPattern.MatchString(manifest.Slug) {
			fail("visual_and_meta_readiness", "slug 必须是 kebab-case")
		}
		if strings.TrimSpace(manifest.FocusKeyword) == "" {
			warn("intent_and_structure", "publish-manifest.json 建议填写 focusKeyword")
		}
		if report.Checks["visual_and_meta_readiness"] == "" {
			report.Checks["visual_and_meta_readiness"] = "pass"
		}
	}

	if run.Status == "approved" || run.Status == "published" {
		if len(run.PolicySnapshot) == 0 {
			report.Verdict = "blocked"
			fail("policy_and_isolation", "批准/发布前 run.json 必须包含内联 policySnapshot")
		}
		audit, auditErr := readContentJSON[contentAudit](filepath.Join(runDir, "audit.json"))
		if auditErr != nil {
			fail("audit", "批准/发布前必须有独立审核结果")
		} else {
			if audit.Verdict != "pass" {
				fail("audit", "审核未通过: "+audit.Verdict)
			}
			if audit.Auditor == "" || strings.EqualFold(audit.Auditor, run.People.Writer) {
				fail("audit", "审核必须由独立 auditor 完成")
			}
			if audit.CheckedAt == "" {
				fail("audit", "审核缺少时间")
			}
		}
	}
	if run.Status == "published" && (!manifest.Ready || manifest.PostID == "") {
		fail("visual_and_meta_readiness", "发布前 publish-manifest.json 必须具备 ready=true 与 postId")
	}

	if len(report.Errors) > 0 && report.Verdict != "blocked" {
		report.Verdict = "revise"
		for _, item := range report.Errors {
			if strings.HasPrefix(item, "policy_and_isolation:") || strings.HasPrefix(item, "audit:") {
				report.Verdict = "reject"
			}
		}
	}
	return report, nil
}

func validateContentRunV2(runDir string) (ContentValidation, error) {
	report := ContentValidation{Verdict: "pass", Checks: map[string]string{}}
	fail := func(kind, message string) {
		report.Errors = append(report.Errors, kind+": "+message)
		report.Checks[kind] = "fail"
	}
	warn := func(kind, message string) {
		report.Warnings = append(report.Warnings, kind+": "+message)
		if report.Checks[kind] == "" {
			report.Checks[kind] = "warn"
		}
	}

	state, err := readContentJSON[contentState](filepath.Join(runDir, "state.json"))
	if err != nil {
		return report, err
	}
	report.Checks["state"] = "pass"
	if state.SchemaVersion != 2 {
		fail("state", "schemaVersion 必须为 2")
	}
	switch state.Status {
	case "init", "research", "brief", "draft", "revise", "audit", "approved", "published", "blocked":
	default:
		fail("state", "未知状态 "+state.Status)
	}
	if state.Status == "blocked" {
		report.Verdict = "blocked"
	}

	research, _ := os.ReadFile(filepath.Join(runDir, "research.md"))
	if strings.TrimSpace(string(research)) == "" {
		fail("research", "research.md 为空")
	} else {
		report.Checks["research"] = "pass"
	}
	brief, _ := os.ReadFile(filepath.Join(runDir, "brief.md"))
	if strings.TrimSpace(string(brief)) == "" {
		fail("brief", "brief.md 为空")
	} else {
		report.Checks["brief"] = "pass"
	}

	sources, err := readContentJSON[[]contentSource](filepath.Join(runDir, "sources.json"))
	if err != nil {
		fail("sources", err.Error())
	} else if len(sources) == 0 {
		fail("sources", "至少需要一条来源")
	} else {
		ids := make(map[string]bool, len(sources))
		for _, source := range sources {
			if source.ID == "" || source.URL == "" || source.Title == "" {
				fail("sources", "来源缺少 id/url/title")
				continue
			}
			if ids[source.ID] {
				fail("sources", "来源 id 重复: "+source.ID)
			}
			ids[source.ID] = true
			if !strings.HasPrefix(source.URL, "http://") && !strings.HasPrefix(source.URL, "https://") {
				fail("sources", "来源 URL 必须是绝对地址: "+source.URL)
			}
		}
		report.Checks["sources"] = "pass"
	}

	claims, err := readContentJSON[[]contentClaim](filepath.Join(runDir, "claims.json"))
	if err != nil {
		fail("claims", err.Error())
	} else if len(claims) == 0 {
		warn("claims", "尚未登记声明")
	} else {
		for _, claim := range claims {
			if claim.ID == "" || claim.Text == "" {
				fail("claims", "声明缺少 id/text")
				continue
			}
			if len(claim.SourceIDs) == 0 {
				fail("claims", "声明缺少来源: "+claim.ID)
			}
			if !claim.Verified {
				fail("claims", "声明未验证: "+claim.ID)
			}
		}
		report.Checks["claims"] = "pass"
	}

	draft, _ := os.ReadFile(filepath.Join(runDir, "draft.md"))
	if state.Status != "init" && strings.TrimSpace(string(draft)) == "" {
		fail("draft", "draft.md 为空")
	} else {
		report.Checks["draft"] = "pass"
	}

	links, err := readContentJSON[[]contentLink](filepath.Join(runDir, "links.json"))
	if err != nil {
		fail("links", err.Error())
	} else {
		for _, link := range links {
			if link.URL == "" || link.Anchor == "" {
				fail("links", "链接缺少 url/anchor")
			}
		}
		report.Checks["links"] = "pass"
	}

	meta, err := readContentJSON[contentMeta](filepath.Join(runDir, "metadata.json"))
	if err != nil {
		fail("metadata", err.Error())
	} else {
		titleLen := utf8.RuneCountInString(strings.TrimSpace(meta.Title))
		metaLen := utf8.RuneCountInString(strings.TrimSpace(meta.MetaDescription))
		if titleLen < 10 || titleLen > 70 {
			fail("metadata", fmt.Sprintf("title 长度 %d，期望 10–70", titleLen))
		}
		if metaLen < 50 || metaLen > 180 {
			fail("metadata", fmt.Sprintf("metaDescription 长度 %d，期望 50–180", metaLen))
		}
		if !slugPattern.MatchString(meta.Slug) {
			fail("metadata", "slug 必须是 kebab-case")
		}
		if report.Checks["metadata"] == "" {
			report.Checks["metadata"] = "pass"
		}
	}

	if state.Status == "approved" || state.Status == "published" {
		audit, auditErr := readContentJSON[contentAudit](filepath.Join(runDir, "audit.json"))
		if auditErr != nil {
			fail("audit", "批准/发布前必须有独立审核结果")
		} else {
			if audit.Verdict != "pass" {
				fail("audit", "审核未通过: "+audit.Verdict)
			}
			if audit.Auditor == "" || audit.Auditor == state.Writer {
				fail("audit", "审核必须由独立 auditor 完成")
			}
			if audit.CheckedAt == "" {
				fail("audit", "审核缺少时间")
			}
		}
		if _, statErr := os.Stat(filepath.Join(runDir, "policy.md")); statErr != nil {
			report.Verdict = "blocked"
			fail("policy", "缺少站点策略快照")
		}
	}
	if state.Status == "published" {
		wp, wpErr := readContentJSON[contentWP](filepath.Join(runDir, "wp.json"))
		if wpErr != nil || !wp.Ready || wp.PostID == "" {
			fail("wp", "发布前必须有 WP 就绪清单与 postId")
		}
	}

	if len(report.Errors) > 0 {
		if report.Verdict != "blocked" {
			report.Verdict = "revise"
			for _, item := range report.Errors {
				if strings.HasPrefix(item, "state:") || strings.HasPrefix(item, "audit:") {
					report.Verdict = "reject"
				}
			}
		}
	}
	return report, nil
}

func readContentJSON[T any](path string) (T, error) {
	var value T
	data, err := os.ReadFile(path)
	if err != nil {
		return value, err
	}
	if err := json.Unmarshal(data, &value); err != nil {
		return value, fmt.Errorf("解析 %s 失败: %w", filepath.Base(path), err)
	}
	return value, nil
}

func writeContentJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}
