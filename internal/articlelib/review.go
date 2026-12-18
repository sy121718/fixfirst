package articlelib

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
	"mygo-seo/internal/skills"
)

var (
	leakedTokenRe    = regexp.MustCompile(`\([CS]\d+\)`)
	fabricatedTestRe = regexp.MustCompile(`(?i)\b(we\s+tested|our\s+lab\s+tests?|in\s+our\s+hands-on\s+tests?|we\s+vaped|after\s+testing\s+for\s+\d+)\b`)
)

// SitePolicy 定义最终目标正文适用的审核范围。
type SitePolicy struct {
	SiteKey, BaseURL, Market, Industry, StyleGuide string
	// EvidenceMode 为 "hands_on_tested" 时才允许第一人称实测表述（如 we tested / our lab tests）。
	EvidenceMode     string
	BanProductImages bool
	Rules            skills.Rules
	// VerifyLink 必须使用已核验的页面角色、来源和新鲜度。
	VerifyLink func(context.Context, string) error
}

// ReviewOverride 记录独立审核员对监管原文误报的说明及官方来源。
type ReviewOverride struct {
	RuleID        string `json:"rule_id"`
	MatchedText   string `json:"matched_text"`
	Justification string `json:"auditor_justification"`
	SourceURL     string `json:"source_url"`
}

// EditorialReview 是独立审核的九项检查和人工裁决。
type EditorialReview struct {
	Reviewer, Verdict string
	Checks            map[string]string
	Overrides         []ReviewOverride
}

// ReviewChecks 返回审核记录必须覆盖的检查维度。
func ReviewChecks() []string {
	return []string{"搜索意图", "事实与来源", "结构与表达", "市场与地区用语", "法规与 YMYL", "内链与隔离", "商品与规格", "图片与版式", "原创性与重复内容"}
}

// GateResult 是最终正文的确定性检查结果。
type GateResult struct {
	Blockers, Warnings, Uncovered []string
	RuleHits                      []skills.RuleHit
	regulatoryQuotes              map[string]string
}

func policyDigest(p SitePolicy) string {
	payload, _ := json.Marshal(struct {
		Site, Base, Market, Industry, Guide string
		Ban                                 bool
		Reads                               []skills.TextRead
	}{p.SiteKey, p.BaseURL, p.Market, p.Industry, p.StyleGuide, p.BanProductImages, p.Rules.Reads()})
	return digest(string(payload))
}

func hardGate(ctx context.Context, p SitePolicy, source, rendered string) (GateResult, error) {
	g := GateResult{Uncovered: []string{"完整 Lean v3 脚本、AI 表达词典、图片真实性由独立审核与人工确认"}, regulatoryQuotes: map[string]string{}}
	if len(p.Rules.Reads()) == 0 || p.Industry == "" || p.Market == "" {
		return g, errors.New("目标站策略及审核规则未配置")
	}
	base, err := siteURL(p.BaseURL)
	if err != nil {
		return g, err
	}
	if !policyMatchesSite(p.SiteKey, base) {
		return g, errors.New("目标站策略与来源地址不匹配")
	}
	if strings.TrimSpace(source) == "" || len(rendered) > 512<<10 {
		return g, errors.New("正文为空或超过审核上限")
	}
	root, err := html.Parse(strings.NewReader(rendered))
	if err != nil {
		return g, err
	}
	lastHeading, paragraphs, unbrokenParagraphs := 1, 0, 0
	var content strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			content.WriteString(n.Data)
			return
		}
		if n.Type == html.CommentNode && strings.Contains(n.Data, "IMAGE_SLOT:") {
			g.Blockers = append(g.Blockers, "存在尚未补图的 IMAGE_SLOT")
		}
		if n.Type == html.ElementNode {
			if slices.Contains([]string{"p", "div", "li", "section", "blockquote", "tr", "h1", "h2", "h3", "h4", "h5", "h6"}, n.Data) {
				content.WriteByte('\n')
			}
			if n.Data == "p" {
				paragraphs++
				unbrokenParagraphs++
				if len(strings.Fields(nodeText(n))) > 120 {
					g.Warnings = append(g.Warnings, "段落超过 120 词")
				}
				if paragraphs == 4 {
					g.Warnings = append(g.Warnings, "存在至少四个连续段落")
				}
				if unbrokenParagraphs == 7 {
					g.Warnings = append(g.Warnings, "存在至少七个跨标题连续段落，缺少表格/列表/卡片等视觉组件")
				}
			} else if n.Data != "a" && n.Data != "span" && n.Data != "strong" && n.Data != "em" && n.Data != "code" && n.Data != "b" && n.Data != "i" {
				paragraphs = 0
				if slices.Contains([]string{"table", "ul", "ol", "details", "figure", "blockquote"}, n.Data) ||
					(n.Data == "div" && (strings.Contains(attr(n, "class"), "seo-summary-card") ||
						strings.Contains(attr(n, "class"), "seo-split-grid") ||
						strings.Contains(attr(n, "class"), "seo-product-card") ||
						strings.Contains(attr(n, "class"), "seo-callout"))) {
					unbrokenParagraphs = 0
				}
			}
			if len(n.Data) == 2 && n.Data[0] == 'h' && n.Data[1] >= '1' && n.Data[1] <= '6' {
				level := int(n.Data[1] - '0')
				if level == 1 || level > lastHeading+1 {
					g.Blockers = append(g.Blockers, "正文含 H1 或标题层级跳级")
				}
				lastHeading = level
			}
			for _, a := range n.Attr {
				lowerVal := strings.ToLower(a.Val)
				if strings.HasPrefix(a.Key, "on") ||
					(a.Key == "style" && (strings.Contains(lowerVal, "@import") || strings.Contains(lowerVal, "url(") || strings.Contains(lowerVal, "fonts.googleapis.com"))) {
					g.Blockers = append(g.Blockers, "正文含可执行属性或外部样式/字体加载")
				}
			}
			switch n.Data {
			case "script", "style", "link", "iframe", "object", "embed", "form", "base", "meta", "svg", "math", "video", "audio", "source", "picture", "input", "button":
				g.Blockers = append(g.Blockers, "正文包含不允许的元素 "+n.Data)
			case "img":
				w, _ := strconv.Atoi(attr(n, "width"))
				h, _ := strconv.Atoi(attr(n, "height"))
				if w < 1 || h < 1 || strings.TrimSpace(attr(n, "alt")) == "" || attr(n, "loading") != "lazy" || attr(n, "srcset") != "" || !sameProductSite(base, attr(n, "src")) {
					g.Blockers = append(g.Blockers, "图片须来自目标站媒体并带尺寸、alt 和懒加载")
				}
			case "a":
				link := attr(n, "href")
				if strings.HasPrefix(link, "#") || link == "" {
					break
				}
				u, parseErr := url.Parse(link)
				if parseErr != nil || u.User != nil || (u.IsAbs() && u.Scheme != "https") {
					g.Blockers = append(g.Blockers, "正文含无效链接")
					break
				}
				u = base.ResolveReference(u)
				if p.VerifyLink == nil || p.VerifyLink(ctx, u.String()) != nil {
					g.Blockers = append(g.Blockers, "链接缺少当前站点核验记录")
				}
			case "blockquote":
				if officialSource(attr(n, "cite")) {
					g.regulatoryQuotes[attr(n, "cite")] = nodeText(n)
				}
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(root)
	if p.BanProductImages && strings.Contains(source, "seo-product-card") {
		g.Blockers = append(g.Blockers, "商品卡须使用目标站商品渲染器")
	}
	plainText := content.String()
	if leakedTokenRe.MatchString(plainText) {
		g.Blockers = append(g.Blockers, "正文残留内部引用标记（如 (C1)/(S1)）")
	}
	if !strings.EqualFold(strings.TrimSpace(p.EvidenceMode), "hands_on_tested") && fabricatedTestRe.MatchString(plainText) {
		g.Blockers = append(g.Blockers, "非实测模式禁止使用第一人称实测表述（如 we tested / our lab tests）")
	}
	g.RuleHits, err = p.Rules.Check(plainText)
	return g, err
}

func officialSource(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, suffix := range []string{".gov", ".gov.au", ".govt.nz", ".gov.ae"} {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
}

func policyMatchesSite(site string, base *url.URL) bool {
	if domain, ok := strings.CutPrefix(site, "sc-domain:"); ok {
		h := strings.ToLower(base.Hostname())
		return h == domain || strings.HasSuffix(h, "."+domain)
	}
	property, err := url.Parse(site)
	return err == nil && strings.EqualFold(property.Host, base.Host) && property.Scheme == base.Scheme && strings.HasPrefix(strings.TrimSuffix(base.EscapedPath(), "/")+"/", strings.TrimSuffix(property.EscapedPath(), "/")+"/")
}

func attr(n *html.Node, k string) string {
	for _, a := range n.Attr {
		if a.Key == k {
			return a.Val
		}
	}
	return ""
}

func nodeText(n *html.Node) string {
	var out strings.Builder
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.TextNode {
			out.WriteString(node.Data)
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(n)
	return out.String()
}

func evaluateReview(writer string, g GateResult, r EditorialReview) error {
	writer, reviewer := strings.TrimSpace(writer), strings.TrimSpace(r.Reviewer)
	if writer == "" || reviewer == "" || strings.EqualFold(writer, reviewer) {
		return errors.New("审核员必须独立于作者")
	}
	if r.Verdict != "pass" && r.Verdict != "revise" && r.Verdict != "reject" && r.Verdict != "blocked" {
		return errors.New("审核结论无效")
	}
	for _, check := range ReviewChecks() {
		if strings.TrimSpace(r.Checks[check]) == "" {
			return fmt.Errorf("缺少审核项「%s」", check)
		}
	}
	if r.Verdict != "pass" {
		return nil
	}
	if len(g.Blockers) > 0 {
		return errors.New(strings.Join(g.Blockers, "；"))
	}
	for _, hit := range g.RuleHits {
		exempt := false
		for _, o := range r.Overrides {
			// YMYL 不能用红线覆写，须由独立审核显式记录核验依据。
			if !hit.YMYL && o.RuleID == hit.RuleID && o.MatchedText == hit.Text &&
				len([]rune(strings.TrimSpace(o.Justification))) >= 15 &&
				strings.Contains(g.regulatoryQuotes[o.SourceURL], hit.Text) {
				exempt = true
				break
			}
		}
		if hit.YMYL {
			if len([]rune(strings.TrimSpace(r.Checks["法规与 YMYL"]))) >= 15 {
				continue
			}
			return fmt.Errorf("须人工补充 YMYL 核验依据：%s", hit.RuleID)
		}
		if !exempt {
			return fmt.Errorf("未通过目标站红线：%s", hit.RuleID)
		}
	}
	return nil
}

// ReviewBase 将基础正文和渲染结果绑定至当前文章版本。
func (s *Store) ReviewBase(ctx context.Context, a Article, p SitePolicy, products ProductSource, writer string, r EditorialReview) error {
	rendered, err := RenderProducts(ctx, a.BodyHTML, p.BaseURL, products, !p.BanProductImages)
	if err != nil {
		return err
	}
	g, err := hardGate(ctx, p, a.BodyHTML, rendered.HTML)
	if err != nil {
		return err
	}
	if err := evaluateReview(writer, g, r); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	status := "reviewing"
	if r.Verdict == "pass" {
		status = "approved"
	}
	now := time.Now().UnixMilli()
	if err := changed(tx.ExecContext(ctx, `UPDATE articles SET status=?,rendered_sha256=?,updated_at=MAX(?,updated_at+1)
	WHERE id=? AND workspace_id=? AND updated_at=? AND base_sha256=? AND body_html=? AND status<>'archived'`, status, rendered.SHA256, now, a.ID, a.WorkspaceID, a.UpdatedAt, a.BaseSHA256, a.BodyHTML)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE publish_targets SET `+invalidateApprovalSQL+` WHERE article_id=? AND status='approved'`, now, a.ID); err != nil {
		return err
	}
	if err := insertReview(ctx, tx, a.ID, nil, a.BaseSHA256, rendered.SHA256, policyDigest(p), g, r); err != nil {
		return err
	}
	return tx.Commit()
}

func insertReview(ctx context.Context, tx *sql.Tx, article string, variant any, source, rendered, policy string, g GateResult, r EditorialReview) error {
	payload, err := json.Marshal(struct {
		Checks    map[string]string `json:"checks"`
		Overrides []ReviewOverride  `json:"redline_overrides"`
		Gate      GateResult        `json:"hard_gate"`
	}{r.Checks, r.Overrides, g})
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO article_reviews(article_id,variant_id,draft_sha256,rendered_sha256,review_policy_sha256,reviewer,verdict,checks_json,created_at)
	VALUES(?,?,?,?,?,?,?,?,?)`, article, variant, source, rendered, policy, r.Reviewer, r.Verdict, string(payload), time.Now().UnixMilli())
	return err
}
