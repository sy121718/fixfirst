package articlelib

import (
	"context"
	"strings"
)

// ListArticles 查询工作区文章并可限制为有当前站点目标的文章。
func (s *Store) ListArticles(ctx context.Context, workspace int64, site, query, status string) ([]Article, error) {
	if site != "" {
		var err error
		site, err = NormalizeSiteKey(site)
		if err != nil {
			return nil, err
		}
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,workspace_id,title,slug,excerpt,format,body_html,status,base_sha256,updated_at FROM articles a
 WHERE workspace_id=? AND (?='' OR status=?) AND (?='' OR instr(lower(title),lower(?))>0 OR instr(lower(body_html),lower(?))>0)
 AND (?='' OR EXISTS(SELECT 1 FROM publish_targets p WHERE p.article_id=a.id AND p.site_key=?))
 ORDER BY updated_at DESC,id`, workspace, status, status, query, query, query, site, site)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Article
	for rows.Next() {
		var a Article
		if err := rows.Scan(&a.ID, &a.WorkspaceID, &a.Title, &a.Slug, &a.Excerpt, &a.Format, &a.BodyHTML, &a.Status, &a.BaseSHA256, &a.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ListChannels 查询指定站点的渠道，选择发布目标时只返回启用渠道。
func (s *Store) ListChannels(ctx context.Context, site string, enabledOnly bool) ([]Channel, error) {
	site, err := NormalizeSiteKey(site)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,site_key,kind,name,config_json,credential_ref,enabled FROM publish_channels WHERE site_key=? AND (?=0 OR enabled=1) ORDER BY name,id`, site, enabledOnly)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Channel
	for rows.Next() {
		var c Channel
		if err := rows.Scan(&c.ID, &c.SiteKey, &c.Kind, &c.Name, &c.ConfigJSON, &c.CredentialRef, &c.Enabled); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Target 是文章下一个站点及渠道的独立发布状态。
type Target struct {
	ID, ArticleID, SiteKey, ChannelID, VariantID                     string
	Status, ApprovalID, RemoteID, RemoteURL, RemoteStatus, LastError string
}

// ListTargets 返回按站点排列的发布进度。
func (s *Store) ListTargets(ctx context.Context, articleID string) ([]Target, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,article_id,site_key,channel_id,coalesce(variant_id,''),status,coalesce(approval_id,''),remote_id,remote_url,remote_status,last_error
 FROM publish_targets WHERE article_id=? ORDER BY site_key,channel_id`, articleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Target
	for rows.Next() {
		var t Target
		if err := rows.Scan(&t.ID, &t.ArticleID, &t.SiteKey, &t.ChannelID, &t.VariantID, &t.Status, &t.ApprovalID, &t.RemoteID, &t.RemoteURL, &t.RemoteStatus, &t.LastError); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Formats 列出文章库支持的固定文章类型。
func Formats() []string {
	return strings.Fields("comparison buying_guide product_guide flavour_guide troubleshooting regulatory_guide technical_explainer")
}
