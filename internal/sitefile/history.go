// Package sitefile 保存桌面单站工作区的本地事实和运行记录。
package sitefile

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Store 在注入的数据库中按完整属性追加运行，不持有网络客户端。
type Store struct{ db *sql.DB }

// Run 是一次提交的真实生命周期。nil 计数表示未采集，区别于实际观察到的零。
type Run struct {
	ID, Kind, Target, Status, Note         string
	StartedAt, FinishedAt                  time.Time
	Discovered, Requested, Checked, Failed *int
}

// Issue 是可定位到请求页的 SEO 规则证据，不含原始 HTTP 或模型响应。
type Issue struct {
	RuleID   string `json:"ruleId"`
	Title    string `json:"title,omitempty"`
	Detail   string `json:"detail,omitempty"`
	Category string `json:"category,omitempty"`
	Severity string `json:"severity,omitempty"`
}

// Page 分别保留发现、送检、抓取和 Google 索引证据。Crawled、Inspected 表示来源，
// Checked 才表示有成功的观测；HTTPStatus 为零表示未取得响应。
type Page struct {
	URL             string   `json:"-"`
	Discovered      bool     `json:"-"`
	Requested       bool     `json:"-"`
	Checked         bool     `json:"checked,omitempty"`
	Crawled         bool     `json:"crawled,omitempty"`
	Inspected       bool     `json:"inspected,omitempty"`
	Status          string   `json:"status,omitempty"`
	FinalURL        string   `json:"finalUrl,omitempty"`
	HTTPStatus      int      `json:"httpStatus,omitempty"`
	Title           string   `json:"title,omitempty"`
	TitlePresent    *bool    `json:"titlePresent,omitempty"`
	Canonical       string   `json:"canonical,omitempty"`
	CanonicalStatus string   `json:"canonicalStatus,omitempty"`
	Robots          string   `json:"robots,omitempty"`
	Issues          []string `json:"issues,omitempty"`
	Evidence        []Issue  `json:"evidence,omitempty"`
	Verdict         string   `json:"verdict,omitempty"`
	CoverageState   string   `json:"coverageState,omitempty"`
	RobotsTxtState  string   `json:"robotsTxtState,omitempty"`
	IndexingState   string   `json:"indexingState,omitempty"`
	PageFetchState  string   `json:"pageFetchState,omitempty"`
	LastCrawlTime   string   `json:"lastCrawlTime,omitempty"`
	GoogleCanonical string   `json:"googleCanonical,omitempty"`
	UserCanonical   string   `json:"userCanonical,omitempty"`
}

// Open 幂等创建档案表；数据库的生命周期仍由调用方管理。
func Open(db *sql.DB) (*Store, error) {
	if db == nil {
		return nil, errors.New("历史数据库未接入")
	}
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS site_history_runs (
		workspace_id INTEGER NOT NULL, site_key TEXT NOT NULL, id TEXT NOT NULL, kind TEXT NOT NULL, target TEXT NOT NULL,
		status TEXT NOT NULL, note TEXT NOT NULL DEFAULT '', started_at INTEGER NOT NULL, finished_at INTEGER,
		discovered INTEGER, requested INTEGER, checked INTEGER, failed INTEGER,
		PRIMARY KEY (workspace_id, site_key, id));
		CREATE INDEX IF NOT EXISTS site_history_runs_time ON site_history_runs(workspace_id, site_key, started_at DESC, id DESC);
		CREATE TABLE IF NOT EXISTS site_history_pages (
		workspace_id INTEGER NOT NULL, site_key TEXT NOT NULL, run_id TEXT NOT NULL, url TEXT NOT NULL,
		discovered INTEGER NOT NULL, requested INTEGER NOT NULL, facts TEXT NOT NULL,
		PRIMARY KEY(workspace_id, site_key, run_id, url),
		FOREIGN KEY (workspace_id, site_key, run_id) REFERENCES site_history_runs(workspace_id, site_key, id));
		CREATE INDEX IF NOT EXISTS site_history_url ON site_history_pages(workspace_id,site_key,url,run_id);`)
	if err != nil {
		return nil, err
	}
	return &Store{db: db}, nil
}

// Begin 在外部请求前记录不可复用的运行编号及站点快照。
func (s *Store) Begin(ctx context.Context, scope Scope, kind, target string) (Run, error) {
	if !scope.valid() || kind == "" {
		return Run{}, errors.New("运行缺少工作区、完整属性或类型")
	}
	if target == "" || target == scope.SiteKey {
		target = scope.SiteKey
	} else {
		var ok bool
		if target, ok = scope.PageURL(target); !ok {
			return Run{}, errors.New("目标 URL 不属于当前属性或含凭据")
		}
	}
	r := Run{ID: rand.Text(), Kind: kind, Target: target, Status: "running", StartedAt: time.Now().UTC()}
	_, err := s.db.ExecContext(ctx, `INSERT INTO site_history_runs(workspace_id,site_key,id,kind,target,status,started_at) VALUES(?,?,?,?,?,?,?)`, scope.WorkspaceID, scope.SiteKey, r.ID, r.Kind, r.Target, r.Status, r.StartedAt.UnixNano())
	if err != nil {
		return Run{}, err
	}
	return r, nil
}

// Record 在同一短事务内保存发现/送检清单或最终证据及状态；终态不可覆盖。
func (s *Store) Record(ctx context.Context, scope Scope, run Run, pages []Page) error {
	if !scope.valid() || run.ID == "" {
		return errors.New("缺少历史归属或运行编号")
	}
	var finished any
	switch run.Status {
	case "running":
	case "succeeded", "partial", "failed":
		if run.FinishedAt.IsZero() {
			run.FinishedAt = time.Now()
		}
		finished = run.FinishedAt.UnixNano()
	default:
		return fmt.Errorf("运行状态无效：%q", run.Status)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE site_history_runs SET status=?,note=?,finished_at=?,discovered=COALESCE(?,discovered),requested=COALESCE(?,requested),checked=COALESCE(?,checked),failed=COALESCE(?,failed) WHERE workspace_id=? AND site_key=? AND id=? AND status='running'`, run.Status, run.Note, finished, run.Discovered, run.Requested, run.Checked, run.Failed, scope.WorkspaceID, scope.SiteKey, run.ID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return errors.New("找不到此属性下仍在进行的运行")
	}
	if len(pages) > 0 {
		put, err := tx.PrepareContext(ctx, `INSERT INTO site_history_pages(workspace_id,site_key,run_id,url,discovered,requested,facts) VALUES(?,?,?,?,?,?,?) ON CONFLICT(workspace_id,site_key,run_id,url) DO UPDATE SET discovered=max(discovered,excluded.discovered),requested=max(requested,excluded.requested),facts=CASE WHEN excluded.facts='' THEN facts ELSE excluded.facts END`)
		if err != nil {
			return err
		}
		defer put.Close()
		for _, page := range pages {
			url, ok := scope.PageURL(page.URL)
			if !ok {
				return errors.New("页面证据不属于本次运行的属性或含凭据")
			}
			facts := ""
			if page.Crawled || page.Inspected || page.Checked || page.Status != "" {
				// 跳转、canonical 可能跨属性，是原页面的证据而非另一个已知页。
				_, page.FinalURL = historyURL(page.FinalURL)
				_, page.Canonical = historyURL(page.Canonical)
				_, page.GoogleCanonical = historyURL(page.GoogleCanonical)
				_, page.UserCanonical = historyURL(page.UserCanonical)
				page.Title = safeEvidenceText(page.Title)
				page.Evidence = append([]Issue(nil), page.Evidence...)
				for i := range page.Evidence {
					page.Evidence[i].Detail = safeEvidenceText(page.Evidence[i].Detail)
				}
				b, err := json.Marshal(page)
				if err != nil {
					return err
				}
				facts = string(b)
			}
			if _, err := put.ExecContext(ctx, scope.WorkspaceID, scope.SiteKey, run.ID, url, page.Discovered, page.Requested, facts); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

const runFields = `r.id,r.kind,r.target,r.status,r.note,r.started_at,r.finished_at,r.discovered,r.requested,r.checked,r.failed`

func (s *Store) readRuns(ctx context.Context, scope Scope, query string, args ...any) ([]Run, error) {
	if !scope.valid() {
		return nil, errors.New("缺少工作区或完整站点属性")
	}
	rows, err := s.db.QueryContext(ctx, query, append([]any{scope.WorkspaceID, scope.SiteKey}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []Run
	for rows.Next() {
		var r Run
		var start int64
		var finish sql.NullInt64
		if err = rows.Scan(&r.ID, &r.Kind, &r.Target, &r.Status, &r.Note, &start, &finish, &r.Discovered, &r.Requested, &r.Checked, &r.Failed); err != nil {
			return nil, err
		}
		r.StartedAt = time.Unix(0, start).UTC()
		if finish.Valid {
			r.FinishedAt = time.Unix(0, finish.Int64).UTC()
		}
		result = append(result, r)
	}
	return result, rows.Err()
}

// Runs 读取本站已记录的运行，最近提交在前。
func (s *Store) Runs(ctx context.Context, scope Scope) ([]Run, error) {
	return s.RunsPage(ctx, scope, 0, -1)
}

// RunsPage 分页读取本站运行，limit=-1 表示取尽已记录的部分。
func (s *Store) RunsPage(ctx context.Context, scope Scope, offset, limit int) ([]Run, error) {
	return s.readRuns(ctx, scope, `SELECT `+runFields+` FROM site_history_runs r WHERE r.workspace_id=? AND r.site_key=? ORDER BY r.started_at DESC,r.id DESC LIMIT ? OFFSET ?`, limit, offset)
}

// RunsSince 只读取指定时刻之后的本站运行，按时间倒序。
// 档案首屏按日期窗口调用它，避免取尽全部历史；时间列已有索引覆盖。
func (s *Store) RunsSince(ctx context.Context, scope Scope, since time.Time, limit int) ([]Run, error) {
	if limit <= 0 {
		return nil, errors.New("运行记录条数必须大于零")
	}
	return s.readRuns(ctx, scope, `SELECT `+runFields+` FROM site_history_runs r WHERE r.workspace_id=? AND r.site_key=? AND r.started_at>=? ORDER BY r.started_at DESC,r.id DESC LIMIT ?`, since.UnixNano(), limit)
}

// PageHistory 以原请求 URL 下钻；最终地址与 canonical 不作为页面主键。
func (s *Store) PageHistory(ctx context.Context, scope Scope, url string) ([]Run, error) {
	url, ok := scope.PageURL(url)
	if !ok {
		return nil, errors.New("页面不在当前属性内")
	}
	return s.readRuns(ctx, scope, `SELECT `+runFields+` FROM site_history_pages p JOIN site_history_runs r ON r.workspace_id=p.workspace_id AND r.site_key=p.site_key AND r.id=p.run_id WHERE p.workspace_id=? AND p.site_key=? AND p.url=? ORDER BY r.started_at DESC, r.id DESC`, url)
}

// Pages 读取一次运行；空 runID 返回本站所有唯一页面及最近有效的分来源事实。
func (s *Store) Pages(ctx context.Context, scope Scope, runID string) ([]Page, error) {
	return s.PagesPage(ctx, scope, runID, 0, -1)
}

// PagesPage 在数据库先选定目标 URL 页码，再合并这些 URL 的各次证据，不截断运行。
func (s *Store) PagesPage(ctx context.Context, scope Scope, runID string, offset, limit int) ([]Page, error) {
	if !scope.valid() {
		return nil, errors.New("缺少工作区或完整站点属性")
	}
	where := `workspace_id=? AND site_key=?`
	args := []any{scope.WorkspaceID, scope.SiteKey}
	if runID != "" {
		where += ` AND run_id=?`
		args = append(args, runID)
	}
	query := `WITH urls AS (SELECT DISTINCT url FROM site_history_pages WHERE ` + where + ` ORDER BY url LIMIT ? OFFSET ?)
		SELECT p.url,p.discovered,p.requested,p.facts,r.kind FROM site_history_pages p JOIN urls ON urls.url=p.url JOIN site_history_runs r ON r.workspace_id=p.workspace_id AND r.site_key=p.site_key AND r.id=p.run_id WHERE p.workspace_id=? AND p.site_key=?`
	args = append(args, limit, offset, scope.WorkspaceID, scope.SiteKey)
	if runID != "" {
		query += ` AND p.run_id=?`
		args = append(args, runID)
	}
	rows, err := s.db.QueryContext(ctx, query+` ORDER BY p.url,r.started_at DESC,r.id DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Page
	var current Page
	var crawl, index Page
	flush := func() {
		if current.URL == "" {
			return
		}
		p := crawl
		p.URL, p.Discovered, p.Requested, p.Checked = current.URL, current.Discovered, current.Requested, current.Checked
		p.Crawled = crawl.Crawled || current.Crawled
		p.Inspected = index.Inspected || current.Inspected
		p.Verdict, p.CoverageState, p.RobotsTxtState, p.IndexingState = index.Verdict, index.CoverageState, index.RobotsTxtState, index.IndexingState
		p.PageFetchState, p.LastCrawlTime, p.GoogleCanonical, p.UserCanonical = index.PageFetchState, index.LastCrawlTime, index.GoogleCanonical, index.UserCanonical
		if p.Status == "" {
			p.Status = index.Status
		}
		out = append(out, p)
	}
	for rows.Next() {
		var url, facts, kind string
		var discovered, requested bool
		if err := rows.Scan(&url, &discovered, &requested, &facts, &kind); err != nil {
			return nil, err
		}
		if url != current.URL {
			flush()
			current, crawl, index = Page{URL: url}, Page{}, Page{}
		}
		current.Discovered = current.Discovered || discovered
		current.Requested = current.Requested || requested
		// 送检也是来源；未收到响应时仍是 Requested，不会因此变成 Checked。
		if requested {
			switch kind {
			case "audit-page", "audit-urls":
				current.Crawled = true
			case "url-inspection":
				current.Inspected = true
			}
		}
		if facts != "" {
			var p Page
			if err := json.Unmarshal([]byte(facts), &p); err != nil {
				return nil, err
			}
			current.Checked = current.Checked || p.Checked
			// 同一来源优先最近有效事实；只有失败证据时也保留，绝不伪造成功。
			if p.Crawled && (!crawl.Crawled || (!crawl.Checked && p.Checked)) {
				crawl = p
			}
			if p.Inspected && (!index.Inspected || (!index.Checked && p.Checked)) {
				index = p
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	flush()
	return out, nil
}
