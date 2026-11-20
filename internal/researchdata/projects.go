package researchdata

import (
	"context"
	"crypto/rand"
	"database/sql"
	"fmt"
	"net"
	"strings"
	"time"
)

// ResearchSitePrefix 是本地研究项目在 site_key 中的固定前缀。
const ResearchSitePrefix = "research:"

// Project 是一个不依赖 GSC 的本地研究项目；域名是唯一身份。
type Project struct {
	ID          string
	WorkspaceID int64
	Domain      string
	SiteKey     string
	Label       string
	CreatedAt   time.Time
	LastUsedAt  time.Time
}

// ResearchSiteKey 返回研究项目在 research_runs/site_key 中的稳定键。
func ResearchSiteKey(domain string) string {
	return ResearchSitePrefix + normalizeHost(domain)
}

// ResearchDomain 从研究项目 site_key 还原域名；普通 GSC 属性返回空。
func ResearchDomain(siteKey string) string {
	siteKey = strings.TrimSpace(siteKey)
	domain, ok := strings.CutPrefix(siteKey, ResearchSitePrefix)
	if !ok {
		return ""
	}
	return normalizeHost(domain)
}

// IsResearchSiteKey 判断是否为本地研究项目。
func IsResearchSiteKey(siteKey string) bool {
	return ResearchDomain(siteKey) != ""
}

// NormalizeProjectDomain 规范化并校验研究项目域名；拒绝 IP、localhost 和带凭据地址。
func NormalizeProjectDomain(raw string) (string, error) {
	host, err := competitorDomain(raw)
	if err != nil {
		return "", fmt.Errorf("请输入有效的网站域名，例如 example.com")
	}
	if net.ParseIP(host) != nil || host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return "", fmt.Errorf("研究项目只接受公开域名，不接受 IP 或 localhost")
	}
	return host, nil
}

// CreateProject 创建或重新打开同域名的研究项目；不会删除既有研究数据。
func (s *Store) CreateProject(ctx context.Context, workspaceID int64, rawDomain, label string) (Project, error) {
	if workspaceID <= 0 {
		return Project{}, fmt.Errorf("研究项目缺少工作区")
	}
	domain, err := NormalizeProjectDomain(rawDomain)
	if err != nil {
		return Project{}, err
	}
	label = strings.TrimSpace(label)
	if label == "" {
		label = domain
	}
	now := time.Now().UTC()
	if _, err := s.db.ExecContext(ctx, `INSERT INTO research_projects
		(id,workspace_id,domain,site_key,label,created_at,last_used_at)
		VALUES(?,?,?,?,?,?,?)
		ON CONFLICT(workspace_id,domain) DO UPDATE SET last_used_at=excluded.last_used_at`,
		rand.Text(), workspaceID, domain, ResearchSiteKey(domain), label, now.UnixNano(), now.UnixNano()); err != nil {
		return Project{}, fmt.Errorf("创建研究项目失败: %w", err)
	}
	return s.Project(ctx, workspaceID, domain)
}

// Project 按域名读取研究项目。
func (s *Store) Project(ctx context.Context, workspaceID int64, rawDomain string) (Project, error) {
	domain, err := NormalizeProjectDomain(rawDomain)
	if err != nil {
		return Project{}, err
	}
	row := s.db.QueryRowContext(ctx, `SELECT id,workspace_id,domain,site_key,label,created_at,last_used_at
		FROM research_projects WHERE workspace_id=? AND domain=?`, workspaceID, domain)
	project, err := scanProject(row)
	if err == sql.ErrNoRows {
		return Project{}, fmt.Errorf("找不到此研究项目")
	}
	return project, err
}

// ProjectBySiteKey 按 study site_key 读取研究项目。
func (s *Store) ProjectBySiteKey(ctx context.Context, workspaceID int64, siteKey string) (Project, error) {
	domain := ResearchDomain(siteKey)
	if domain == "" {
		return Project{}, fmt.Errorf("不是研究项目")
	}
	return s.Project(ctx, workspaceID, domain)
}

// Projects 返回工作区的最近研究项目。
func (s *Store) Projects(ctx context.Context, workspaceID int64, limit int) ([]Project, error) {
	if workspaceID <= 0 {
		return nil, fmt.Errorf("研究项目缺少工作区")
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,workspace_id,domain,site_key,label,created_at,last_used_at
		FROM research_projects WHERE workspace_id=? ORDER BY last_used_at DESC, id DESC LIMIT ?`, workspaceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Project, 0)
	for rows.Next() {
		project, scanErr := scanProject(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, project)
	}
	return out, rows.Err()
}

// TouchProject 更新最近使用时间；项目不存在时返回错误。
func (s *Store) TouchProject(ctx context.Context, workspaceID int64, siteKey string) error {
	domain := ResearchDomain(siteKey)
	if domain == "" {
		return fmt.Errorf("不是研究项目")
	}
	result, err := s.db.ExecContext(ctx, `UPDATE research_projects SET last_used_at=? WHERE workspace_id=? AND domain=?`,
		time.Now().UTC().UnixNano(), workspaceID, domain)
	if err != nil {
		return err
	}
	if affected, _ := result.RowsAffected(); affected != 1 {
		return fmt.Errorf("找不到此研究项目")
	}
	return nil
}

func scanProject(row scanner) (Project, error) {
	var project Project
	var created, used int64
	if err := row.Scan(&project.ID, &project.WorkspaceID, &project.Domain, &project.SiteKey,
		&project.Label, &created, &used); err != nil {
		return Project{}, err
	}
	project.CreatedAt = time.Unix(0, created).UTC()
	project.LastUsedAt = time.Unix(0, used).UTC()
	return project, nil
}
