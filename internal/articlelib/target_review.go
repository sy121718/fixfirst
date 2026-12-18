package articlelib

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// TargetDraft 提供目标站内容、渠道字段和可选差异化正文。
type TargetDraft struct {
	Title, Slug, Excerpt, BodyHTML, Canonical string
	PrimaryCanonical                          string
	Source, Model                             string
	FeaturedMedia                             int64
	Yoast                                     map[string]string
	// ProductMap 按目标站真实 SKU 替换基文占位符。
	ProductMap map[string]string
}

// PreparedTarget 保存硬门和审批预览。ApprovalReady 只在独立审核匹配时为真。
type PreparedTarget struct {
	Snapshot                                                    ApprovalSnapshot
	Gate                                                        GateResult
	ApprovalReady                                               bool
	Diff, VariantID, SourceSHA256, RenderedSHA256, PolicySHA256 string
	Products                                                    []Product
}

var yoastKeys = map[string]bool{
	"_yoast_wpseo_title": true, "_yoast_wpseo_metadesc": true, "_yoast_wpseo_focuskw": true,
	"_yoast_wpseo_canonical": true, "_yoast_wpseo_opengraph-title": true,
	"_yoast_wpseo_opengraph-description": true, "_yoast_wpseo_opengraph-image": true,
}

// PrepareTarget 重跑目标站硬门，并创建或复用与最终正文相符的站点版本。
// 此处不会触发发布。review 为空时只接受当前可复用的审核记录。
func (s *Store) PrepareTarget(ctx context.Context, workspace int64, targetID, action, writer string, d TargetDraft, p SitePolicy, source ProductSource, review *EditorialReview) (PreparedTarget, error) {
	var out PreparedTarget
	type inputs struct {
		Article
		site, channelID, kind, config, remoteID, remoteStatus string
	}
	var a inputs
	err := s.db.QueryRowContext(ctx, `SELECT a.id,a.workspace_id,a.title,a.slug,a.excerpt,a.body_html,a.base_sha256,a.updated_at,
		t.site_key,t.channel_id,c.kind,c.config_json,t.remote_id,t.remote_status FROM publish_targets t
		JOIN articles a ON a.id=t.article_id JOIN publish_channels c ON c.id=t.channel_id
		WHERE t.id=? AND a.workspace_id=? AND c.enabled=1 AND a.status='approved'
		AND t.status NOT IN ('publishing','unknown','published')
		AND (SELECT verdict='pass' AND draft_sha256=a.base_sha256 AND rendered_sha256=a.rendered_sha256
			FROM article_reviews WHERE article_id=a.id AND variant_id IS NULL ORDER BY id DESC LIMIT 1)`, targetID, workspace).
		Scan(&a.ID, &a.WorkspaceID, &a.Title, &a.Slug, &a.Excerpt, &a.BodyHTML, &a.BaseSHA256, &a.UpdatedAt, &a.site, &a.channelID, &a.kind, &a.config, &a.remoteID, &a.remoteStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return out, errors.New("目标不可编辑，或基础文章尚未通过当前版本审核")
	}
	if err != nil {
		return out, err
	}
	if (action != "draft" && action != "publish") || (action == "publish" && (a.remoteID == "" || a.remoteStatus != "draft")) {
		return out, errors.New("正式发布必须先确认远端草稿")
	}
	if a.site != p.SiteKey {
		return out, errors.New("目标站策略不匹配")
	}
	if d.Title == "" {
		d.Title = a.Title
	}
	if d.Slug == "" {
		d.Slug = a.Slug
	}
	if d.Excerpt == "" {
		d.Excerpt = a.Excerpt
	}
	if d.BodyHTML == "" {
		d.BodyHTML = a.BodyHTML
	}
	if d.Source == "" {
		d.Source = "manual"
	}
	if d.Source != "manual" && d.Source != "ai" {
		return out, errors.New("变体来源无效")
	}
	if d.Source == "ai" && strings.TrimSpace(d.Model) == "" {
		return out, errors.New("缺少变体生成模型")
	}
	if strings.TrimSpace(d.Title) == "" {
		return out, errors.New("文章标题不能为空")
	}
	for _, part := range []string{d.Slug} {
		if part != "" && strings.ContainsAny(part, " /?#&\\\r\n\t") {
			return out, errors.New("slug 含无效字符")
		}
	}
	rewritten := productPlaceholder.ReplaceAllStringFunc(d.BodyHTML, func(text string) string {
		match := productPlaceholder.FindStringSubmatch(text)
		if sku := d.ProductMap[match[1]]; sku != "" {
			return "{{product-card:" + sku + ":" + match[2] + "}}"
		}
		return text
	})
	rendered, err := RenderProducts(ctx, rewritten, p.BaseURL, source, !p.BanProductImages)
	if err != nil {
		return out, err
	}
	g, err := hardGate(ctx, p, rewritten, rendered.HTML)
	if err != nil {
		return out, err
	}
	if p.BanProductImages && rendered.HTML != rewritten {
		g.Warnings = append(g.Warnings, "商品卡已按目标市场限制省略商品图")
	}
	g.Warnings = append(g.Warnings, rendered.Warnings...)
	if d.Canonical == "" {
		d.Canonical = d.Yoast["_yoast_wpseo_canonical"]
	}
	// 同文多站默认沿用主站；单站或已显式指定主站时可生成本站 canonical。
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT count(DISTINCT site_key) FROM publish_targets WHERE article_id=?`, a.ID).Scan(&count); err != nil {
		return out, err
	}
	if count > 1 && d.BodyHTML == a.BodyHTML {
		g.Warnings = append(g.Warnings, "多个站点复用同一正文，存在重复内容风险")
		if d.Canonical == "" {
			if d.PrimaryCanonical == "" {
				return out, errors.New("同文多站须指定主站 canonical，或明确填写覆盖值")
			}
			d.Canonical = d.PrimaryCanonical
		}
	}
	if d.Canonical == "" && d.Slug != "" {
		if base, baseErr := siteURL(p.BaseURL); baseErr == nil {
			d.Canonical = base.JoinPath(d.Slug).String()
		}
	}
	if d.Canonical != "" {
		if _, err := siteURL(d.Canonical); err != nil {
			return out, errors.New("canonical 须为有效 HTTPS URL")
		}
	}
	meta := map[string]string{}
	for key, value := range d.Yoast {
		if !yoastKeys[key] {
			return out, errors.New("未识别的 Yoast 字段")
		}
		meta[key] = value
	}
	if d.Canonical != "" {
		meta["_yoast_wpseo_canonical"] = d.Canonical
	}
	if a.kind == "wordpress" {
		var c WordPressConfig
		if json.Unmarshal([]byte(a.config), &c) != nil {
			return out, errors.New("WordPress 配置无效")
		}
		if !c.YoastWritable && len(meta) > 0 {
			g.Warnings = append(g.Warnings, "Yoast REST 字段未开放，须在 WordPress 人工补填")
			meta = nil
		}
	}
	request, err := json.Marshal(publicationFields{Title: d.Title, Slug: d.Slug, Excerpt: d.Excerpt, Content: rendered.HTML, FeaturedMedia: d.FeaturedMedia, Meta: meta, Canonical: d.Canonical})
	if err != nil {
		return out, err
	}
	out.Snapshot = ApprovalSnapshot{ArticleUpdatedAt: a.UpdatedAt, ArticleID: a.ID, SiteKey: a.site, ChannelID: a.channelID,
		ChannelConfigSHA256: digest(a.config), ChannelConfig: json.RawMessage(a.config), Action: action, RemoteID: a.remoteID, Request: request}
	out.Gate = g
	out.SourceSHA256 = digest(rewritten)
	out.RenderedSHA256 = rendered.SHA256
	out.PolicySHA256 = policyDigest(p)
	out.Products = rendered.Products
	if rewritten != a.BodyHTML {
		out.Diff = fmt.Sprintf("正文由 %d 字节调整为 %d 字节（%s → %s）", len(a.BodyHTML), len(rewritten), a.BaseSHA256[:8], out.SourceSHA256[:8])
	} else {
		out.Diff = "沿用基文源码，已按目标站重新渲染"
	}
	if review != nil {
		if err := evaluateReview(writer, g, *review); err != nil {
			return out, err
		}
	}
	return s.savePreparation(ctx, targetID, writer, rewritten, d, out, review)
}

type publicationFields struct {
	Title         string            `json:"title"`
	Slug          string            `json:"slug"`
	Excerpt       string            `json:"excerpt"`
	Content       string            `json:"content"`
	FeaturedMedia int64             `json:"featured_media"`
	Meta          map[string]string `json:"meta,omitempty"`
	Canonical     string            `json:"canonical,omitempty"`
}

func (s *Store) savePreparation(ctx context.Context, targetID, writer, body string, d TargetDraft, out PreparedTarget, review *EditorialReview) (PreparedTarget, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	a := out.Snapshot
	payload, err := json.Marshal(a)
	if err != nil {
		return out, err
	}
	payloadHash := digest(string(payload))
	now := time.Now().UnixMilli()

	// 先收写锁并确认目标、内容版本和渠道仍与校验时一致。
	var currentApproval, previousHash string
	if err := tx.QueryRowContext(ctx, `UPDATE publish_targets SET updated_at=?
		WHERE id=? AND remote_id=? AND status NOT IN ('publishing','unknown','published')
		AND EXISTS(SELECT 1 FROM articles WHERE id=publish_targets.article_id AND updated_at=? AND status='approved')
		AND EXISTS(SELECT 1 FROM publish_channels WHERE id=publish_targets.channel_id AND enabled=1 AND config_json=?)
		RETURNING coalesce(approval_id,''),coalesce((SELECT payload_sha256 FROM publish_preparations WHERE target_id=publish_targets.id),'')`,
		now, targetID, a.RemoteID, a.ArticleUpdatedAt, string(a.ChannelConfig)).Scan(&currentApproval, &previousHash); err != nil {
		return out, err
	}

	var variantStatus string
	err = tx.QueryRowContext(ctx, `SELECT id,status FROM article_variants WHERE article_id=? AND site_key=?
		AND variant_sha256=? AND rendered_sha256=? AND base_sha256=(SELECT base_sha256 FROM articles WHERE id=?)
		AND status IN ('draft','approved') ORDER BY version DESC LIMIT 1`, a.ArticleID, a.SiteKey, out.SourceSHA256, out.RenderedSHA256, a.ArticleID).Scan(&out.VariantID, &variantStatus)
	if errors.Is(err, sql.ErrNoRows) {
		out.VariantID = newID("av_")
		if _, err := tx.ExecContext(ctx, `INSERT INTO article_variants(id,article_id,site_key,version,body_html,variant_sha256,rendered_sha256,source,model,base_sha256,diff_json,created_at,status)
			SELECT ?,?,?,coalesce((SELECT max(version) FROM article_variants WHERE article_id=? AND site_key=?),0)+1,?,?,?,?,?,base_sha256,json_object('summary',?),?,'draft'
			FROM articles WHERE id=?`, out.VariantID, a.ArticleID, a.SiteKey, a.ArticleID, a.SiteKey, body, out.SourceSHA256, out.RenderedSHA256, d.Source, d.Model, out.Diff, now, a.ArticleID); err != nil {
			return out, err
		}
		variantStatus = "draft"
	} else if err != nil {
		return out, err
	}

	if review != nil {
		if err := insertReview(ctx, tx, a.ArticleID, out.VariantID, out.SourceSHA256, out.RenderedSHA256, out.PolicySHA256, out.Gate, *review); err != nil {
			return out, err
		}
	}
	var reviewID sql.NullInt64
	var verdict, sourceHash, renderedHash, policyHash string
	err = tx.QueryRowContext(ctx, `SELECT id,verdict,draft_sha256,rendered_sha256,review_policy_sha256
		FROM article_reviews WHERE article_id=? AND (variant_id=? OR variant_id IS NULL)
		ORDER BY (variant_id IS NOT NULL) DESC,id DESC LIMIT 1`, a.ArticleID, out.VariantID).Scan(&reviewID, &verdict, &sourceHash, &renderedHash, &policyHash)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	out.ApprovalReady = reviewID.Valid && verdict == "pass" && sourceHash == out.SourceSHA256 && renderedHash == out.RenderedSHA256 &&
		policyHash == out.PolicySHA256 && len(out.Gate.Blockers) == 0
	if out.ApprovalReady && variantStatus != "approved" {
		if _, err := tx.ExecContext(ctx, `UPDATE article_variants SET status='approved',approved_at=? WHERE id=?`, now, out.VariantID); err != nil {
			return out, err
		}
	}
	// 目标正文快照与快照审批同一事务更新。仅允许变更尚未领取的审批。
	if (previousHash != payloadHash || !out.ApprovalReady || review != nil) && currentApproval != "" {
		if _, err := tx.ExecContext(ctx, `UPDATE publish_targets SET `+invalidateApprovalSQL+` WHERE id=? AND status='approved'`, now, targetID); err != nil {
			return out, err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE publish_targets SET variant_id=?,status=CASE
		WHEN status IN ('approved','draft_confirmed') THEN status ELSE 'needs_review' END WHERE id=?`, out.VariantID, targetID); err != nil {
		return out, err
	}
	products, err := json.Marshal(out.Products)
	if err != nil {
		return out, err
	}
	gate, err := json.Marshal(out.Gate)
	if err != nil {
		return out, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO publish_preparations(target_id,payload_json,payload_sha256,ready,variant_id,review_id,policy_sha256,gate_json,products_json,writer)
		VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(target_id) DO UPDATE SET
		payload_json=excluded.payload_json,payload_sha256=excluded.payload_sha256,ready=excluded.ready,variant_id=excluded.variant_id,
		review_id=excluded.review_id,policy_sha256=excluded.policy_sha256,gate_json=excluded.gate_json,products_json=excluded.products_json,writer=excluded.writer`,
		targetID, string(payload), payloadHash, out.ApprovalReady, out.VariantID, reviewID, out.PolicySHA256, string(gate), string(products), writer); err != nil {
		return out, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM article_products WHERE article_id=? AND variant_id=?`, a.ArticleID, out.VariantID); err != nil {
		return out, err
	}
	for _, item := range out.Products {
		raw, err := json.Marshal(item)
		if err != nil {
			return out, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO article_products(article_id,variant_id,site_key,product_id,sku,product_content_hash,snapshot_json,verified_at)
		VALUES(?,?,?,?,?,?,?,?)`, a.ArticleID, out.VariantID, a.SiteKey, item.ID, item.SKU, item.ContentHash(), string(raw), item.FetchedAt.UnixMilli()); err != nil {
			return out, err
		}
	}
	return out, tx.Commit()
}

// PreparedApproval 读取待审请求，不回传凭据。
func (s *Store) PreparedApproval(ctx context.Context, id string) (PreparedTarget, error) {
	var out PreparedTarget
	var payload, gate, products string
	err := s.db.QueryRowContext(ctx, `SELECT payload_json,gate_json,products_json,ready,variant_id FROM publish_preparations WHERE target_id=?`, id).
		Scan(&payload, &gate, &products, &out.ApprovalReady, &out.VariantID)
	if err != nil {
		return out, err
	}
	for _, pair := range []struct {
		raw  string
		dest any
	}{{payload, &out.Snapshot}, {gate, &out.Gate}, {products, &out.Products}} {
		if err := json.Unmarshal([]byte(pair.raw), pair.dest); err != nil {
			return PreparedTarget{}, err
		}
	}
	return out, nil
}
