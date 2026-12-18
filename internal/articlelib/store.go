// Package articlelib 管理工作区文章、发布目标和生成运行的本地状态。
package articlelib

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/url"
	"strings"
	"time"
)

// ErrConflict 表示版本或状态已变化，或者另一个执行者已领取。
var ErrConflict = errors.New("文章库状态已变化或已领取")

// Store 使用工作区的 SQLite 连接池。
type Store struct{ db *sql.DB }

// NewStore 将文章库绑定到已经迁移的本地连接池。
func NewStore(db *sql.DB) *Store { return &Store{db: db} }

// NormalizeSiteKey 规范化 GSC 属性，保留 URL 前缀属性中的路径边界。
func NormalizeSiteKey(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	invalid := errors.New("站点必须是有效的 GSC 属性，不能使用保留站点键")
	if domain, ok := strings.CutPrefix(raw, "sc-domain:"); ok {
		domain = strings.ToLower(strings.TrimSuffix(domain, "."))
		if domain == "" {
			return "", invalid
		}
		for _, label := range strings.Split(domain, ".") {
			if label == "" || label[0] == '-' || label[len(label)-1] == '-' || strings.ContainsFunc(label, func(r rune) bool {
				return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-')
			}) {
				return "", invalid
			}
		}
		return "sc-domain:" + domain, nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || strings.EqualFold(u.Hostname(), "_shared") || u.User != nil || u.ForceQuery || u.RawQuery != "" || strings.Contains(raw, "#") {
		return "", invalid
	}
	u.Host = strings.ToLower(u.Host)
	if u.Path == "" {
		u.Path = "/"
	}
	return u.String(), nil
}

// Article 是与站点无关的基础文章。
type Article struct {
	ID, Title, Slug, Excerpt, Format, BodyHTML, Status, BaseSHA256 string
	WorkspaceID, UpdatedAt                                         int64
}

// CreateArticle 在指定工作区保存草稿，不要求站点连接。
func (s *Store) CreateArticle(ctx context.Context, a Article) (Article, error) {
	a.ID = newID("a_")
	a.BaseSHA256 = digest(a.BodyHTML)
	a.Status = "draft"
	a.UpdatedAt = time.Now().UnixMilli()
	_, err := s.db.ExecContext(ctx, `INSERT INTO articles (id,workspace_id,title,slug,excerpt,format,body_html,status,base_sha256,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?)`, a.ID, a.WorkspaceID, a.Title, a.Slug, a.Excerpt, a.Format, a.BodyHTML, a.Status, a.BaseSHA256, a.UpdatedAt, a.UpdatedAt)
	if err != nil {
		return Article{}, err
	}
	return a, nil
}

// GetArticle 读取指定工作区的文章。
func (s *Store) GetArticle(ctx context.Context, workspaceID int64, id string) (Article, error) {
	var a Article
	err := s.db.QueryRowContext(ctx, `SELECT id,workspace_id,title,slug,excerpt,format,body_html,status,base_sha256,updated_at FROM articles WHERE workspace_id=? AND id=?`, workspaceID, id).Scan(&a.ID, &a.WorkspaceID, &a.Title, &a.Slug, &a.Excerpt, &a.Format, &a.BodyHTML, &a.Status, &a.BaseSHA256, &a.UpdatedAt)
	return a, err
}

// EditArticle 保存编辑，并在同一事务内作废未领取审批及旧变体。
func (s *Store) EditArticle(ctx context.Context, a Article) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().UnixMilli()
	err = changed(tx.ExecContext(ctx, `UPDATE articles SET title=?,slug=?,excerpt=?,format=?,body_html=?,base_sha256=?,rendered_sha256='',status='draft',updated_at=MAX(?,updated_at+1) WHERE workspace_id=? AND id=? AND status<>'archived' AND base_sha256=? AND updated_at=? AND (title<>? OR slug<>? OR excerpt<>? OR format<>? OR body_html<>?)`, a.Title, a.Slug, a.Excerpt, a.Format, a.BodyHTML, digest(a.BodyHTML), now, a.WorkspaceID, a.ID, a.BaseSHA256, a.UpdatedAt, a.Title, a.Slug, a.Excerpt, a.Format, a.BodyHTML))
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE article_variants SET status='stale' WHERE article_id=? AND status='approved'`, a.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE publish_targets SET `+invalidateApprovalSQL+` WHERE article_id=? AND status='approved'`, now, a.ID); err != nil {
		return err
	}
	return tx.Commit()
}

func changed(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrConflict
	}
	return nil
}

func digest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func newID(prefix string) string {
	return prefix + rand.Text()
}
