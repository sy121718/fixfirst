package ui

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/seoteam"
	"mygo-seo/internal/sitefile"
)

// 链接、查询词和报告 ID 只保存在本机。团队收到的只有批准过的数字、日期和本次证据编号。
const locatorSchema = `CREATE TABLE IF NOT EXISTS site_ai_locators (
 workspace_id INTEGER NOT NULL, site_key TEXT NOT NULL, id TEXT NOT NULL, kind TEXT NOT NULL,
 target TEXT NOT NULL, days INTEGER NOT NULL, PRIMARY KEY(workspace_id,site_key,id))`

func currentOverviewGrant() string {
	cfg, err := localcfg.Open()
	if err != nil {
		return ""
	}
	t, err := cfg.LoadTokens()
	if err != nil {
		return ""
	}
	return searchGrantID(t)
}

func localEvidenceRef(ctx context.Context, db *sql.DB, scope seoteam.Scope, kind, target string, days int) (string, error) {
	if _, err := db.ExecContext(ctx, locatorSchema); err != nil {
		return "", err
	}
	h := sha256.Sum256([]byte(fmt.Sprintf("%d\x00%s\x00%s\x00%s\x00%d", scope.WorkspaceID, scope.SiteKey, kind, target, days)))
	id := "ref-" + hex.EncodeToString(h[:16])
	_, err := db.ExecContext(ctx, `INSERT INTO site_ai_locators(workspace_id,site_key,id,kind,target,days) VALUES(?,?,?,?,?,?) ON CONFLICT DO NOTHING`, scope.WorkspaceID, scope.SiteKey, id, kind, target, days)
	return id, err
}

func (s *Shell) openAIEvidence(site Site, e seoteam.Evidence) {
	if _, ok := s.aiSite(e.Scope); !ok || e.Scope != aiScope(site) {
		return
	}
	if e.Target == site.Key {
		s.showSiteEvidence(site, "site", "")
		return
	}
	if s.dep.OpenWorkspaceDB != nil && strings.HasPrefix(e.Target, "ref-") {
		db, err := s.dep.OpenWorkspaceDB()
		var kind, target string
		var days int
		if err == nil && db != nil {
			err = db.QueryRow(`SELECT kind,target,days FROM site_ai_locators WHERE workspace_id=? AND site_key=? AND id=?`, e.Scope.WorkspaceID, site.Key, e.Target).Scan(&kind, &target, &days)
			if err == nil {
				s.openSiteDetail(site)
				s.setDetailDays(days)
				s.showSiteEvidence(site, kind, target)
				return
			}
		}
	} else if e.Kind == "audit" && e.Target != "" {
		// 审计批次本身是本站的非秘密引用，由档案按完整属性复查归属。
		s.showSiteEvidence(site, "audit", e.Target)
		return
	}
	s.aiWork.notice = "没有可回看的本站定位记录。"
}

// teamEvidence 只读本机归档/已缓存业务字段，绝不因预览而刷新 Google、抓取页面或查付费排名。
// site 在 UI 线程核准后以值传递进后台；不在协程里遍历可变的全局站点列表。
func (s *Shell) teamEvidence(ctx context.Context, site Site, days int, kind, target string) ([]seoteam.Evidence, error) {
	if s.dep.TeamEvidence != nil {
		return s.dep.TeamEvidence(ctx, site, days, kind, target)
	}
	scope := sitefile.Scope{WorkspaceID: site.WorkspaceID, SiteKey: site.Key}
	if scope.WorkspaceID <= 0 || scope.SiteKey == "" || (days != 7 && days != 28 && days != 90) {
		return nil, errors.New("必须选择明确的站点和日期范围")
	}
	if s.dep.OpenWorkspaceDB == nil {
		return nil, ErrDependencyMissing
	}
	db, err := s.dep.OpenWorkspaceDB()
	if err != nil || db == nil {
		return nil, errors.New("无法读取本机证据库")
	}
	history, err := s.siteRecords()
	if err != nil || history == nil {
		return nil, errors.New("无法读取本站历史记录")
	}
	var out []seoteam.Evidence
	add := func(source, locKind, loc string, metrics []string) error {
		if len(metrics) == 0 {
			return nil
		}
		ref, err := localEvidenceRef(ctx, db, aiScope(site), locKind, loc, days)
		if err != nil {
			return err
		}
		out = append(out, seoteam.Evidence{Scope: aiScope(site), ID: fmt.Sprintf("E%d", len(out)+1), Target: ref, Kind: source, Summary: strings.Join(metrics, ";")})
		return nil
	}
	addRun := func(r sitefile.Run) error {
		if r.FinishedAt.IsZero() {
			return nil
		}
		m := []string{}
		if r.Checked != nil {
			m = append(m, fmt.Sprintf("checked=%d", *r.Checked))
		}
		if r.Failed != nil {
			m = append(m, fmt.Sprintf("failed=%d", *r.Failed))
		}
		if r.Discovered != nil {
			m = append(m, fmt.Sprintf("pages=%d", *r.Discovered))
		}
		if len(m) == 0 {
			return nil
		}
		date := r.FinishedAt.UTC().Format(time.DateOnly)
		if r.Status != "succeeded" {
			m = append(m, "partial=1")
		}
		if r.Discovered != nil && r.Requested != nil && *r.Discovered > *r.Requested {
			m = append(m, fmt.Sprintf("omitted=%d", *r.Discovered-*r.Requested))
		}
		m = append(m, "start="+date, "end="+date)
		return add("audit", "audit", r.ID, m)
	}
	switch kind {
	case "site", "":
		// 旧首页缓存没有账号/工作区证明，不能把它直接交给模型。两个窗口分别保存实际日期。
		if s.dep.Cache != nil {
			o, _, found, err := s.dep.Cache.LoadOverview(site.Key, days)
			if err != nil {
				return nil, err
			}
			if found && o.Site.WorkspaceID == site.WorkspaceID && o.Site.Key == site.Key && o.Days == days && o.GrantID != "" && o.GrantID == currentOverviewGrant() {
				for i, row := range []struct {
					start, end             string
					clicks, impr, ctr, pos float64
				}{{o.Range.StartDate, o.Range.EndDate, o.Search.Clicks, o.Search.Impressions, o.Search.CTR, o.Search.Position}, {o.PrevRange.StartDate, o.PrevRange.EndDate, o.Previous.Clicks, o.Previous.Impressions, o.Previous.CTR, o.Previous.Position}} {
					if !validEvidenceWindow(row.start, row.end, days) || (i == 1 && o.Status != contracts.StatusComplete) || (row.clicks == 0 && row.impr == 0) {
						continue
					}
					m := []string{"start=" + row.start, "end=" + row.end}
					if o.Status != contracts.StatusComplete {
						m = append(m, "partial=1")
					}
					m = withMetric(m, "clicks", &row.clicks)
					m = withMetric(m, "impressions", &row.impr)
					if row.impr > 0 {
						m = withMetric(m, "ctr", &row.ctr)
						m = withMetric(m, "position", &row.pos)
					}
					if err := add("gsc", "site", "", m); err != nil {
						return nil, err
					}
				}
				if o.GA4.Connected && o.GA4.PropertyID != "" && site.GA4Property == o.GA4.PropertyID && validEvidenceWindow(o.Range.StartDate, o.Range.EndDate, days) && len(o.GA4.Daily) > 0 {
					m := []string{"start=" + o.Range.StartDate, "end=" + o.Range.EndDate}
					m = withMetric(m, "sessions", &o.GA4.Sessions)
					m = withMetric(m, "users", &o.GA4.Users)
					if err := add("ga4", "site", "", m); err != nil {
						return nil, err
					}
				}
			}
		}
		// 取最多三个已缓存的页面样本。页面名称仅存在本地定位表，模型用证据编号区分。
		if s.dep.DetailSearch != nil {
			snap, ok, err := s.dep.DetailSearch.Cached(ctx, site, days, "page", "", "")
			if err != nil {
				return nil, err
			}
			if ok && validEvidenceWindow(snap.Start, snap.End, days) {
				shown := 0
				for _, row := range snap.Rows {
					u, valid := scope.PageURL(row.Value)
					m := evidenceSearchMetrics(row)
					if !valid || len(m) == 0 {
						continue
					}
					m = append(m, "start="+snap.Start, "end="+snap.End)
					if snap.Partial {
						m = append(m, "partial=1")
					}
					if err := add("gsc", "page", u, m); err != nil {
						return nil, err
					}
					shown++
					if shown == 3 {
						break
					}
				}
			}
		}
		// 只发送最近完成的一次技术体检；用户仍能在历史中选择其他批次。
		runs, err := history.Runs(ctx, scope)
		if err != nil {
			return nil, err
		}
		for _, r := range runs {
			if (r.Kind == "audit-page" || r.Kind == "audit-urls") && !r.FinishedAt.IsZero() && r.FinishedAt.After(time.Now().AddDate(0, 0, -days)) {
				if err := addRun(r); err != nil {
					return nil, err
				}
				break
			}
		}
	case "page", "query":
		if kind == "page" {
			clean, ok := scope.PageURL(target)
			if !ok {
				return nil, errors.New("页面不属于该属性或包含不能归档的参数")
			}
			target = clean
		}
		if strings.TrimSpace(target) == "" || len(target) > 2048 {
			return nil, errors.New("没有可定位的对象")
		}
		if s.dep.DetailSearch != nil {
			snap, ok, err := s.dep.DetailSearch.Cached(ctx, site, days, kind, "", "")
			if err != nil {
				return nil, err
			}
			if ok && validEvidenceWindow(snap.Start, snap.End, days) {
				for _, row := range snap.Rows {
					if row.Value != target {
						continue
					}
					m := evidenceSearchMetrics(row)
					if len(m) > 0 {
						if snap.Partial {
							m = append(m, "partial=1")
						}
						m = append(m, "start="+snap.Start, "end="+snap.End)
						if err := add("gsc", kind, target, m); err != nil {
							return nil, err
						}
					}
					break
				}
			}
		}
		if kind == "page" {
			runs, err := history.PageHistory(ctx, scope, target)
			if err != nil {
				return nil, err
			}
			for _, r := range runs {
				if !isDetailAudit(r.Kind) || r.FinishedAt.IsZero() || r.FinishedAt.Before(time.Now().AddDate(0, 0, -days)) {
					continue
				}
				pages, err := history.Pages(ctx, scope, r.ID)
				if err != nil {
					return nil, err
				}
				for _, p := range pages {
					if p.URL == target && p.Checked && p.Crawled {
						date := r.FinishedAt.UTC().Format(time.DateOnly)
						m := []string{"checked=1", fmt.Sprintf("issues=%d", len(p.Issues)), "start=" + date, "end=" + date}
						if err := add("audit", "audit", r.ID, m); err != nil {
							return nil, err
						}
						return out, nil
					}
				}
			}
		}
	case "audit":
		runs, err := history.Runs(ctx, scope)
		if err != nil {
			return nil, err
		}
		for _, r := range runs {
			if r.ID == target && isDetailAudit(r.Kind) {
				if err := addRun(r); err != nil {
					return nil, err
				}
				break
			}
		}
	default:
		return nil, errors.New("不支持的分析对象")
	}
	return out, nil
}

func validEvidenceWindow(start, end string, days int) bool {
	a, err := time.Parse(time.DateOnly, start)
	if err != nil {
		return false
	}
	b, err := time.Parse(time.DateOnly, end)
	return err == nil && a.AddDate(0, 0, days-1).Equal(b)
}

func evidenceSearchMetrics(row sitefile.SearchRow) []string {
	m := withMetric(nil, "clicks", row.Clicks)
	m = withMetric(m, "impressions", row.Impressions)
	m = withMetric(m, "ctr", row.CTR)
	return withMetric(m, "position", row.Position)
}

func withMetric(m []string, name string, value *float64) []string {
	if value == nil || *value < 0 || math.IsNaN(*value) || math.IsInf(*value, 0) {
		return m
	}
	return append(m, name+"="+strconv.FormatFloat(*value, 'f', 4, 64))
}
