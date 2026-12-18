package articlelib

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"sync"
)

// BatchItem 描述批量发布中的一个独立目标。
type BatchItem struct {
	TargetID   string
	ApprovalID string
	SiteKey    string
	Adapter    PublishAdapter
}

// BatchOutcome 记录批量发布中单个目标的最终结果，单站失败不影响其他目标。
type BatchOutcome struct {
	TargetID  string
	SiteKey   string
	Status    string
	RemoteID  string
	RemoteURL string
	Err       error
}

// BatchPublish 按站点分组并发执行批量发布，同一站点内严格串行，单目标失败不连带其他站点。
func (s *Store) BatchPublish(ctx context.Context, worker string, items []BatchItem) []BatchOutcome {
	outcomes := make([]BatchOutcome, len(items))
	type indexed struct {
		idx  int
		item BatchItem
	}
	bySite := map[string][]indexed{}
	var siteOrder []string
	for i, item := range items {
		key := strings.TrimSpace(item.SiteKey)
		if _, exists := bySite[key]; !exists {
			siteOrder = append(siteOrder, key)
		}
		bySite[key] = append(bySite[key], indexed{idx: i, item: item})
	}

	var wg sync.WaitGroup
	for _, site := range siteOrder {
		queue := bySite[site]
		wg.Go(func() {
			for _, entry := range queue {
				it := entry.item
				out := BatchOutcome{TargetID: it.TargetID, SiteKey: it.SiteKey}
				if it.Adapter == nil {
					out.Status = "failed"
					out.Err = errors.New("缺少发布适配器")
					outcomes[entry.idx] = out
					continue
				}
				pub := Publisher{Store: s, Adapter: it.Adapter}
				out.Err = pub.Execute(ctx, it.TargetID, it.ApprovalID, worker)
				_ = s.db.QueryRowContext(ctx, `SELECT status,remote_id,remote_url FROM publish_targets WHERE id=?`, it.TargetID).
					Scan(&out.Status, &out.RemoteID, &out.RemoteURL)
				outcomes[entry.idx] = out
			}
		})
	}
	wg.Wait()
	return outcomes
}

// PublishedLink 是已确认发布文章的远端链接回溯记录，供 SEO 评审与 GSC 表现关联。
type PublishedLink struct {
	TargetID     string
	ArticleID    string
	ArticleTitle string
	SiteKey      string
	ChannelID    string
	VariantID    string
	RemoteID     string
	RemoteURL    string
	RemoteStatus string
	PublishedAt  int64
}

// ListPublishedLinks 返回指定工作区（可选按站点过滤）已确认发布的远端链接。
func (s *Store) ListPublishedLinks(ctx context.Context, workspace int64, siteKey string) ([]PublishedLink, error) {
	if siteKey != "" {
		var err error
		siteKey, err = NormalizeSiteKey(siteKey)
		if err != nil {
			return nil, err
		}
	}
	rows, err := s.db.QueryContext(ctx, `SELECT t.id,t.article_id,a.title,t.site_key,t.channel_id,coalesce(t.variant_id,''),t.remote_id,t.remote_url,t.remote_status,coalesce(t.published_at,0)
		FROM publish_targets t JOIN articles a ON a.id=t.article_id
		WHERE a.workspace_id=? AND t.status='published' AND t.remote_url<>'' AND (?='' OR t.site_key=?)
		ORDER BY t.published_at DESC, t.id`, workspace, siteKey, siteKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PublishedLink
	for rows.Next() {
		var item PublishedLink
		if err := rows.Scan(&item.TargetID, &item.ArticleID, &item.ArticleTitle, &item.SiteKey, &item.ChannelID,
			&item.VariantID, &item.RemoteID, &item.RemoteURL, &item.RemoteStatus, &item.PublishedAt); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// FindByRemoteURL 根据远端公开 URL 反查本地文章与发布目标，供 SEO 评审回溯。
func (s *Store) FindByRemoteURL(ctx context.Context, workspace int64, remoteURL string) (PublishedLink, bool, error) {
	remoteURL = strings.TrimSpace(remoteURL)
	if remoteURL == "" {
		return PublishedLink{}, false, nil
	}
	var item PublishedLink
	err := s.db.QueryRowContext(ctx, `SELECT t.id,t.article_id,a.title,t.site_key,t.channel_id,coalesce(t.variant_id,''),t.remote_id,t.remote_url,t.remote_status,coalesce(t.published_at,0)
		FROM publish_targets t JOIN articles a ON a.id=t.article_id
		WHERE a.workspace_id=? AND t.status='published' AND t.remote_url=? LIMIT 1`, workspace, remoteURL).
		Scan(&item.TargetID, &item.ArticleID, &item.ArticleTitle, &item.SiteKey, &item.ChannelID,
			&item.VariantID, &item.RemoteID, &item.RemoteURL, &item.RemoteStatus, &item.PublishedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return PublishedLink{}, false, nil
	}
	if err != nil {
		return PublishedLink{}, false, err
	}
	return item, true, nil
}

// VariantSummary 是文章某站点的历史变体版本摘要，供界面 diff 与回看。
type VariantSummary struct {
	ID, SiteKey, Source, Model, Status, DiffJSON string
	Version                                      int
	CreatedAt                                    int64
}

// ListVariants 返回文章在指定站点（或全部站点）的变体版本列表（不删旧版本）。
func (s *Store) ListVariants(ctx context.Context, articleID, siteKey string) ([]VariantSummary, error) {
	if siteKey != "" {
		var err error
		siteKey, err = NormalizeSiteKey(siteKey)
		if err != nil {
			return nil, err
		}
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,site_key,version,source,coalesce(model,''),status,coalesce(diff_json,''),created_at
		FROM article_variants WHERE article_id=? AND (?='' OR site_key=?) ORDER BY site_key,version DESC`, articleID, siteKey, siteKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []VariantSummary
	for rows.Next() {
		var v VariantSummary
		if err := rows.Scan(&v.ID, &v.SiteKey, &v.Version, &v.Source, &v.Model, &v.Status, &v.DiffJSON, &v.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// ReviewSummary 是界面展示用的审核历史摘要。
type ReviewSummary struct {
	ID         int64
	VariantID  string
	Reviewer   string
	Verdict    string
	ChecksJSON string
	CreatedAt  int64
}

// ListReviews 返回文章的审核记录（按时间倒序）。
func (s *Store) ListReviews(ctx context.Context, articleID string) ([]ReviewSummary, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,coalesce(variant_id,''),reviewer,verdict,checks_json,created_at
		FROM article_reviews WHERE article_id=? ORDER BY id DESC`, articleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ReviewSummary
	for rows.Next() {
		var r ReviewSummary
		if err := rows.Scan(&r.ID, &r.VariantID, &r.Reviewer, &r.Verdict, &r.ChecksJSON, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ImageSlot 是正文中的待补图槽位锚点。
type ImageSlot struct {
	ID      string
	Subject string
	Caption string
	Raw     string
}

var (
	imageSlotRe = regexp.MustCompile(`<!--\s*IMAGE_SLOT:([^>]+?)-->`)
	slotAttrRe  = regexp.MustCompile(`(\w+)="([^"]*)"`)
)

// ExtractImageSlots 从正文中提取所有待补图 IMAGE_SLOT 锚点，供桌面端面板高亮展示。
func ExtractImageSlots(bodyHTML string) []ImageSlot {
	matches := imageSlotRe.FindAllStringSubmatch(bodyHTML, -1)
	if len(matches) == 0 {
		return nil
	}
	out := make([]ImageSlot, 0, len(matches))
	for _, m := range matches {
		slot := ImageSlot{Raw: m[0]}
		for _, kv := range slotAttrRe.FindAllStringSubmatch(m[1], -1) {
			switch kv[1] {
			case "id":
				slot.ID = kv[2]
			case "subject":
				slot.Subject = kv[2]
			case "caption":
				slot.Caption = kv[2]
			}
		}
		out = append(out, slot)
	}
	return out
}
