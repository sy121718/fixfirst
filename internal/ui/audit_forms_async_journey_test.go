package ui

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/dashboard"
)

// 即便测试提前失败，也及时放行假请求，不留下悬挂的后台协程。
func auditGate(t *testing.T) (<-chan struct{}, func()) {
	blocked := make(chan struct{})
	release := sync.OnceFunc(func() { close(blocked) })
	t.Cleanup(release)
	return blocked, release
}

func auditReceive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(3 * time.Second):
		t.Fatal("假请求没有在预期的步骤完成")
		var zero T
		return zero
	}
}

// 关闭读操作不取消网络请求，也不能让它把结果写进其他动作、站点或新开的同种表单。
func TestAuditLateReadsStayWithTheirActions(t *testing.T) {
	indexGate, releaseIndex := auditGate(t)
	sitemapGate, releaseSitemap := auditGate(t)
	s, tt := auditJourney(t, Deps{
		Overview: auditDemoIndex(func(ctx context.Context, _ dashboard.Site, _ string) (dashboard.URLInspection, error) {
			select {
			case <-indexGate:
				return dashboard.URLInspection{CoverageState: "旧 A 索引证据"}, nil
			case <-ctx.Done():
				return dashboard.URLInspection{}, ctx.Err()
			}
		}),
		Sitemap: auditDemoSitemap(func(ctx context.Context, origin, target string, _ int) (SitemapDiscovery, error) {
			if origin == "https://a.example" {
				select {
				case <-sitemapGate:
					return SitemapDiscovery{}, errors.New("旧 A 发现错误")
				case <-ctx.Done():
					return SitemapDiscovery{}, ctx.Err()
				}
			}
			return SitemapDiscovery{URLs: []string{origin + "/新B证据"}}, nil
		}),
	}, 1080)
	auditClick(t, tt, "查 URL")
	auditClick(t, tt, "Google 索引检查")
	indexDone := s.indexRead.done
	if !tt.HasText("关闭界面不会取消") {
		t.Fatal("没有说明后台请求仍在执行")
	}
	auditClick(t, tt, "关闭")
	auditClick(t, tt, "全站体检")
	auditClick(t, tt, "发现页面")
	sitemapDone := s.sitemapRead.done
	releaseIndex()
	auditReceive(t, indexDone)
	tt.Frame()
	if !tt.HasText("正在读取 Sitemap") || tt.HasText("旧 A 索引证据") {
		t.Fatal("索引响应影响了发现操作")
	}
	auditClick(t, tt, "关闭")
	auditClick(t, tt, "全站体检")
	if button, ok := tt.AccessByRole(ui.RoleButton, "发现页面"); !ok || !button.Disabled {
		t.Fatal("没有挡住同站仍在运行的重复发现")
	}
	if err := s.SelectSite(context.Background(), 2); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	auditClick(t, tt, "全站体检")
	auditClick(t, tt, "发现页面")
	awaitAuditText(t, tt, "新B证据")
	releaseSitemap()
	auditReceive(t, sitemapDone)
	tt.Frame()
	if !tt.HasText("新B证据") || tt.HasText("旧 A 发现错误") || tt.HasText("旧 A 索引证据") || tt.HasText("a.example/sitemap_index.xml") {
		t.Fatal("旧站迟到响应覆盖了新站的草稿、发现或错误")
	}
}

// 切换 Sitemap 后，不复用旧清单。准备失败按原地址/限额重试；回目录不取消也不抢占下一张表单。
func TestAuditChangedSitemapAndBackgroundReport(t *testing.T) {
	const original = "https://a.example/sitemap_index.xml"
	const changed = "https://a.example/changed.xml"
	var changedCalls atomic.Int32
	gate, release := auditGate(t)
	sent := make(chan contracts.Request, 1)
	finished := make(chan (<-chan struct{}), 1)
	_, tt := auditJourney(t, Deps{
		Sitemap: auditDemoSitemap(func(_ context.Context, origin, url string, cap int) (SitemapDiscovery, error) {
			switch {
			case origin != "https://a.example" || cap != 20000:
				return SitemapDiscovery{}, errors.New("错误的发现范围")
			case url == original:
				return SitemapDiscovery{URLs: []string{origin + "/old-list"}}, nil
			case url == changed && changedCalls.Add(1) == 1:
				return SitemapDiscovery{}, errors.New("演示准备失败")
			case url == changed:
				return SitemapDiscovery{URLs: []string{origin + "/new-list", origin + "/over-limit"}}, nil
			default:
				return SitemapDiscovery{}, errors.New("错误的 Sitemap URL")
			}
		}),
		Reports: auditDemoReports(func(ctx context.Context, req contracts.Request) (contracts.Result, error) {
			sent <- req
			finished <- ctx.Done()
			select {
			case <-gate:
				return contracts.Result{Status: contracts.StatusComplete, Data: json.RawMessage(`{"result":"演示后台抓取证据"}`)}, nil
			case <-ctx.Done():
				return contracts.Result{}, ctx.Err()
			}
		}),
	}, 1100)
	auditClick(t, tt, "全站体检")
	auditClick(t, tt, "发现页面")
	awaitAuditText(t, tt, "/old-list")
	auditType(t, tt, "Sitemap URL", changed)
	auditType(t, tt, "最多体检页数", "1")
	if tt.HasText("/old-list") {
		t.Fatal("新 Sitemap 仍显示旧地址的清单")
	}
	auditClick(t, tt, "开始体检")
	awaitAuditText(t, tt, "重试")
	if !tt.HasText(changed) || !tt.HasText("最多体检 1 页") || len(sent) != 0 {
		t.Fatal("准备失败后丢失原始参数或仍然抓取")
	}
	auditClick(t, tt, "重试")
	req := auditReceive(t, sent)
	if req.Scope.SiteID != 1 || !strings.Contains(string(req.Params), "/new-list") || strings.Contains(string(req.Params), "/old-list") || strings.Contains(string(req.Params), "/over-limit") || changedCalls.Load() != 2 {
		t.Fatalf("重试没有使用提交时的地址/限额：%s", req.Params)
	}
	auditClick(t, tt, "返回报告列表")
	if !tt.HasText("后台正在执行") {
		t.Fatal("返回后没有保留后台状态")
	}
	auditClick(t, tt, "查 URL")
	if b, ok := tt.AccessByRole(ui.RoleButton, "页面抓取体检"); !ok || !b.Disabled {
		t.Fatal("运行中允许重复提交报告")
	}
	release()
	auditReceive(t, auditReceive(t, finished))
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleDialog, "查 URL · 演示 A"); !ok || tt.HasText("演示后台抓取证据") {
		t.Fatal("已收起的报告迟到后抢占了 URL 操作")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	auditClick(t, tt, "查看结果")
	awaitAuditText(t, tt, "演示后台抓取证据")
}

// 站点刷新替换当前属性后，A 的已提交体检仍用 A 的清单执行，但不能覆盖 B 的报告。
func TestAuditLateFullReportAfterSiteRefresh(t *testing.T) {
	gate, release := auditGate(t)
	var aFinished = make(chan (<-chan struct{}), 1)
	var seen = make(chan contracts.Request, 2)
	s, tt := auditJourney(t, Deps{
		Sitemap: auditDemoSitemap(func(_ context.Context, origin, _ string, _ int) (SitemapDiscovery, error) {
			<-gate
			return SitemapDiscovery{URLs: []string{origin + "/A清单"}}, nil
		}),
		Reports: auditDemoReports(func(ctx context.Context, req contracts.Request) (contracts.Result, error) {
			seen <- req
			if req.Scope.SiteID == 1 {
				aFinished <- ctx.Done()
				return contracts.Result{}, errors.New("旧 A 报告失败")
			}
			return contracts.Result{Status: contracts.StatusComplete, Data: json.RawMessage(`{"evidence":"B单页证据"}`)}, nil
		}),
	}, 1100)
	auditClick(t, tt, "全站体检")
	auditClick(t, tt, "开始体检")
	if err := s.applySites(context.Background(), []Site{s.sites[1]}, StatusReady, nil); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	auditClick(t, tt, "查 URL")
	auditClick(t, tt, "页面抓取体检")
	awaitAuditText(t, tt, "B单页证据")
	release()
	auditReceive(t, auditReceive(t, aFinished))
	tt.Frame()
	first, second := auditReceive(t, seen), auditReceive(t, seen)
	if first.Scope.SiteID != 2 || second.Scope.SiteID != 1 || !strings.Contains(string(second.Params), "A清单") || !tt.HasText("B单页证据") || tt.HasText("旧 A 报告失败") || tt.HasText("A清单") {
		t.Fatal("切站后误用新站运行旧报告，或旧报告污染当前结果")
	}
}
