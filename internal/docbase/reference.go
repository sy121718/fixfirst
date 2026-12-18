package docbase

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// SharedSiteKey 是工作区参考资料的保留站点键。
	SharedSiteKey = "_shared"
	// SharedKnowledgeBaseID 是 Tier 1 资料库的固定 ID。
	SharedKnowledgeBaseID = "kb-shared-tier1"
)

const referenceSchema = `CREATE TABLE IF NOT EXISTS knowledge_reference_metadata (
	document_id TEXT PRIMARY KEY REFERENCES knowledge_documents(id),
	content_sha256 TEXT NOT NULL,
	reference_id TEXT NOT NULL,
	market TEXT NOT NULL,
	fact_class TEXT NOT NULL,
	source_grade TEXT NOT NULL,
	last_verified TEXT NOT NULL,
	ttl_days INTEGER NOT NULL,
	expires_at TEXT NOT NULL,
	freshness TEXT NOT NULL,
	snapshot_sha256 TEXT NOT NULL,
	quarantined INTEGER NOT NULL DEFAULT 0
)`

var errSharedReadOnly = errors.New("共享参考库只允许通过共享导入器更新")

func reservedSite(site string) bool { return strings.EqualFold(strings.TrimSpace(site), SharedSiteKey) }

// ReferenceMetadata 是知识条目的来源和人工核验状态。
type ReferenceMetadata struct {
	ID             string `json:"kb_id"`
	Market         string `json:"market"`
	FactClass      string `json:"fact_class"`
	SourceGrade    string `json:"source_grade"`
	LastVerified   string `json:"last_verified_at"`
	TTLDays        int    `json:"ttl_days"`
	ExpiresAt      string `json:"expires_at"`
	Freshness      string `json:"freshness_status"`
	SnapshotSHA256 string `json:"snapshot_sha256"`
}

type referenceEntry struct {
	ReferenceMetadata
	Title       string `json:"title"`
	Path        string `json:"path"`
	Category    string `json:"category"`
	URL         string `json:"canonical_url"`
	Quarantined bool   `json:"quarantined"`
}

// ImportSharedReferences 从 SEO 工作区的 knowledge/index.json 离线导入共享参考条目。
func (s *Store) ImportSharedReferences(ctx context.Context, workspaceRoot string) (ImportResult, error) {
	var result ImportResult
	root, err := os.OpenRoot(workspaceRoot)
	if err != nil {
		return result, err
	}
	defer root.Close()
	raw, err := root.ReadFile("knowledge/index.json")
	if err != nil {
		return result, err
	}
	var index struct {
		Entries []referenceEntry `json:"entries"`
	}
	if err := json.Unmarshal(raw, &index); err != nil {
		return result, err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO knowledge_bases(id,site_key,name,description,created_at,deleted_at)
		VALUES(?,?,'共享参考资料','Tier 1',?,0) ON CONFLICT(id) DO NOTHING`, SharedKnowledgeBaseID, SharedSiteKey, time.Now().UnixNano())
	if err != nil {
		return result, err
	}
	if err := s.validateKBID(ctx, SharedSiteKey, SharedKnowledgeBaseID); err != nil {
		return result, err
	}
	for _, entry := range index.Entries {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if entry.ID == "" || !fs.ValidPath(entry.Path) || !strings.HasPrefix(entry.Path, "knowledge/") {
			result.Errors = append(result.Errors, "共享资料缺少标识或路径不在 knowledge 目录")
			continue
		}
		body, err := root.ReadFile(entry.Path)
		if err != nil || !utf8.Valid(body) || len(body) > 4<<20 {
			result.Errors = append(result.Errors, entry.ID+"：资料不可读或超过大小限制")
			continue
		}
		if err := s.importReference(ctx, SharedSiteKey, SharedKnowledgeBaseID, entry, string(body)); err != nil {
			result.Errors = append(result.Errors, entry.ID+"："+err.Error())
			continue
		}
		result.Imported++
	}
	return result, nil
}

// ImportSiteReferences 保存本站三件套。未提供人工核验日期的条目仅供人工浏览。
func (s *Store) ImportSiteReferences(ctx context.Context, siteKey, knowledgeDir, market, verifiedAt string) (ImportResult, error) {
	var result ImportResult
	if reservedSite(siteKey) || strings.TrimSpace(siteKey) == "" {
		return result, errSharedReadOnly
	}
	root, err := os.OpenRoot(knowledgeDir)
	if err != nil {
		return result, err
	}
	defer root.Close()
	kb, err := s.EnsureKnowledgeBase(ctx, siteKey, "站点资料", "站点事实、商品清单和页面角色")
	if err != nil {
		return result, err
	}
	for _, item := range []struct {
		file, kind string
		ttl        int
	}{
		{"store-facts.yaml", "store_facts", 180}, {"catalog-clean.json", "catalog", 180}, {"page-role-ledger.json", "page_roles", 180},
	} {
		raw, err := root.ReadFile(item.file)
		if err != nil || !utf8.Valid(raw) || len(raw) > 4<<20 {
			result.Errors = append(result.Errors, item.file+"：资料不可读或超过大小限制")
			continue
		}
		entry := referenceEntry{Title: item.file, Path: item.file, Category: "content", ReferenceMetadata: ReferenceMetadata{
			ID: item.file, Market: market, FactClass: item.kind, SourceGrade: "site", LastVerified: verifiedAt, TTLDays: item.ttl, Freshness: "fresh",
		}}
		// 页面角色账本可能同时含可引用和隔离页。细粒度解析之前不向角色公开整份账本。
		entry.Quarantined = item.kind == "page_roles"
		if err := s.importReference(ctx, siteKey, kb.ID, entry, string(raw)); err != nil {
			result.Errors = append(result.Errors, item.file+"："+err.Error())
			continue
		}
		result.Imported++
	}
	return result, nil
}

func (s *Store) importReference(ctx context.Context, siteKey, kbID string, entry referenceEntry, body string) error {
	category := map[string]string{"brand_specs": "brand", "market_language": "language", "technical": "technical", "regulation": "regulation"}[entry.Category]
	if category == "" {
		category = entry.Category
	}
	doc, _, err := s.ingestByID(ctx, siteKey, kbID, DocumentInput{Title: entry.Title, Source: entry.ID, SourceURL: entry.URL, Category: category, Kind: strings.TrimPrefix(path.Ext(entry.Path), "."), Content: body}, false)
	if err != nil {
		return err
	}
	m := entry.ReferenceMetadata
	validated, parseErr := time.Parse(time.DateOnly, m.LastVerified)
	if parseErr == nil && m.TTLDays > 0 && m.TTLDays <= 3660 {
		expiry := validated.AddDate(0, 0, m.TTLDays).Format(time.DateOnly)
		if m.ExpiresAt == "" || expiry < m.ExpiresAt {
			m.ExpiresAt = expiry
		}
		if _, err := time.Parse(time.DateOnly, m.ExpiresAt); err != nil {
			m.ExpiresAt = ""
		}
	} else {
		m.ExpiresAt = ""
	}
	m.Market = strings.ToUpper(strings.TrimSpace(m.Market))
	_, err = s.db.ExecContext(ctx, `INSERT INTO knowledge_reference_metadata
		(document_id,content_sha256,reference_id,market,fact_class,source_grade,last_verified,ttl_days,expires_at,freshness,snapshot_sha256,quarantined)
		SELECT id,sha256,?,?,?,?,?,?,?,?,?,? FROM knowledge_documents WHERE id=? AND sha256=? AND deleted_at=0
		ON CONFLICT(document_id) DO UPDATE SET content_sha256=excluded.content_sha256,reference_id=excluded.reference_id,
		market=excluded.market,fact_class=excluded.fact_class,source_grade=excluded.source_grade,last_verified=excluded.last_verified,
		ttl_days=excluded.ttl_days,expires_at=excluded.expires_at,freshness=excluded.freshness,
		snapshot_sha256=excluded.snapshot_sha256,quarantined=excluded.quarantined`,
		m.ID, m.Market, m.FactClass, m.SourceGrade, m.LastVerified, m.TTLDays, m.ExpiresAt, m.Freshness, doc.SHA256, entry.Quarantined, doc.ID, doc.SHA256)
	return err
}

// ReferenceScope 对搜索和全文读取施加完全相同的站点、市场和新鲜度条件。
type ReferenceScope struct{ SiteKey, Market, FactClass string }

func (scope ReferenceScope) where() (string, []any, error) {
	if strings.TrimSpace(scope.SiteKey) == "" || reservedSite(scope.SiteKey) {
		return "", nil, fmt.Errorf("需绑定有效的当前站点")
	}
	today := time.Now().UTC().Format(time.DateOnly)
	return `(d.site_key=? OR (d.site_key=? AND d.kb_id=?))
		AND b.deleted_at=0 AND d.deleted_at=0 AND d.status='active'
		AND m.quarantined=0 AND m.reference_id<>'' AND m.fact_class<>'' AND m.source_grade<>''
		AND m.freshness IN ('fresh','expiring_soon') AND m.last_verified<>'' AND m.last_verified<=? AND m.expires_at>?
		AND (m.market='GLOBAL' OR m.market=?) AND (?='' OR m.fact_class=?)`, []any{
		scope.SiteKey, SharedSiteKey, SharedKnowledgeBaseID, today, today, strings.ToUpper(strings.TrimSpace(scope.Market)), scope.FactClass, scope.FactClass,
	}, nil
}

// SearchReferences 联合召回本站与共享库中的未过期事实，不发送远端请求。
func (s *Store) SearchReferences(ctx context.Context, scope ReferenceScope, query string, limit int) ([]Hit, error) {
	filter, args, err := scope.where()
	if err != nil {
		return nil, err
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	hits, err := s.runSearch(ctx, query, limit, false, filter, args...)
	for i := range hits {
		hits[i].Reference.setFreshness()
	}
	return hits, err
}

// ReferenceDocument 是通过站点和新鲜度校验的当前条目。
type ReferenceDocument struct {
	DocumentID, SiteKey, KBID, Title, URL, Body string
	Metadata                                    ReferenceMetadata
}

// GetReference 使用与搜索一致的范围校验后读取条目。
func (s *Store) GetReference(ctx context.Context, scope ReferenceScope, id string) (ReferenceDocument, error) {
	filter, args, err := scope.where()
	if err != nil {
		return ReferenceDocument{}, err
	}
	var out ReferenceDocument
	m := &out.Metadata
	err = s.db.QueryRowContext(ctx, `SELECT d.id,d.site_key,d.kb_id,d.title,d.source_url,v.content,m.reference_id,m.market,m.fact_class,
		m.source_grade,m.last_verified,m.ttl_days,m.expires_at,m.snapshot_sha256
		FROM knowledge_documents d JOIN knowledge_bases b ON b.id=d.kb_id AND b.site_key=d.site_key
		JOIN knowledge_versions v ON v.id=d.current_version_id
		JOIN knowledge_reference_metadata m ON m.document_id=d.id AND m.content_sha256=d.sha256
		WHERE `+filter+` AND (d.id=? OR m.reference_id=?) ORDER BY d.site_key=? DESC,d.id LIMIT 1`, append(args, id, id, scope.SiteKey)...).
		Scan(&out.DocumentID, &out.SiteKey, &out.KBID, &out.Title, &out.URL, &out.Body, &m.ID, &m.Market, &m.FactClass, &m.SourceGrade, &m.LastVerified, &m.TTLDays, &m.ExpiresAt, &m.SnapshotSHA256)
	if errors.Is(err, sql.ErrNoRows) {
		return ReferenceDocument{}, fmt.Errorf("条目不存在或不可用于当前站点")
	}
	m.setFreshness()
	return out, err
}

func (m *ReferenceMetadata) setFreshness() {
	now := time.Now().UTC()
	m.Freshness = "fresh"
	if m.ExpiresAt <= now.Format(time.DateOnly) {
		m.Freshness = "expired"
	} else if m.ExpiresAt <= now.AddDate(0, 0, 14).Format(time.DateOnly) {
		m.Freshness = "expiring_soon"
	}
}
