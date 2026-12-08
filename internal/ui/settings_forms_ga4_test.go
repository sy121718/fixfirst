package ui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/dashboard"
)

// ga4FormSource 只记录绑定动作；候选读取由测试逐次应答，不接触 Google。
type ga4FormSource struct {
	SiteSource
	dashboard.Runner
	requests chan struct{}
	results  chan ga4FormResult
	binds    [][2]string
	bindErr  error
}

type ga4FormResult struct {
	options []dashboard.PropertyOption
	err     error
}

func (f *ga4FormSource) ListGA4Properties(ctx context.Context) ([]dashboard.PropertyOption, error) {
	f.requests <- struct{}{}
	select {
	case result := <-f.results:
		return result.options, result.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (f *ga4FormSource) BindGA4(site, property string) error {
	f.binds = append(f.binds, [2]string{site, property})
	return f.bindErr
}

func setupGA4Form(t *testing.T, property string) (*Shell, *ga4FormSource) {
	t.Helper()
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	f := &ga4FormSource{requests: make(chan struct{}, 4), results: make(chan ga4FormResult, 4)}
	t.Cleanup(func() { close(f.results) })
	s := NewShell(Deps{Sites: f, Overview: f})
	s.sites = []Site{{ID: 1, Key: "test-a", Label: "测试站点 A", GA4Property: property}, {ID: 2, Key: "test-b", Label: "测试站点 B"}}
	s.currentSite, s.sitesStatus = &s.sites[0], StatusReady
	return s, f
}

func TestSettingsGA4OverviewChoosesByID(t *testing.T) {
	s, f := setupGA4Form(t, "")
	o := dashboard.Overview{GA4: dashboard.GA4Overview{Properties: []dashboard.PropertyOption{{Name: "同名", ID: "properties/101"}, {Name: "同名", ID: "properties/202"}}}}
	tt := settingsTester(s, func(c *ui.Context, s *Shell, theme *ui.Theme) { renderGA4Section(c, s, theme, o) })
	if tt.HasText("绑定所选属性") {
		t.Fatal("未打开时不应显示绑定表单")
	}
	choose := func() {
		clickSettingsControl(t, tt, "管理 GA4 绑定")
		requireSettingsButton(t, tt, "绑定所选属性", true)
		clickSettingsControl(t, tt, "请选择属性")
		clickSettingsControl(t, tt, "同名 · properties/202")
		tt.Frame()
		requireSettingsButton(t, tt, "绑定所选属性", false)
	}
	choose()
	clickSettingsControl(t, tt, "取消")
	clickSettingsControl(t, tt, "放弃修改")
	if len(f.binds) != 0 {
		t.Fatal("选择或取消不应触发绑定")
	}
	choose()
	clickSettingsControl(t, tt, "绑定所选属性")
	if len(f.requests) != 0 || len(f.binds) != 1 || f.binds[0] != [2]string{"test-a", "properties/202"} || s.currentSite.GA4Property != "properties/202" {
		t.Fatalf("应复用概览候选并以 ID 绑定到当前站点，实际 %+v", f.binds)
	}
}

func TestSettingsGA4SaveFailureKeepsSelectionForRetry(t *testing.T) {
	for _, tc := range []struct{ action, want string }{{"绑定所选属性", "properties/new"}, {"解除当前绑定", ""}} {
		t.Run(tc.action, func(t *testing.T) {
			s, f := setupGA4Form(t, "properties/old")
			f.bindErr = errors.New("private-error-token")
			properties := []dashboard.PropertyOption{{Name: "原属性", ID: "properties/old"}, {Name: "新属性", ID: "properties/new"}}
			tt := settingsTester(s, func(c *ui.Context, s *Shell, theme *ui.Theme) {
				s.renderGA4Binding(c, theme, *s.currentSite, properties)
			})
			clickSettingsControl(t, tt, "管理 GA4 绑定")
			clickSettingsControl(t, tt, "原属性 · properties/old")
			clickSettingsControl(t, tt, "新属性 · properties/new")
			clickSettingsControl(t, tt, tc.action)
			tt.Frame()
			texts := strings.Join(tt.Texts(), "\n")
			if !s.actionOpen("ga4-binding") || !strings.Contains(texts, "绑定更改未保存") || strings.Contains(texts, f.bindErr.Error()) {
				t.Fatal("保存失败后应保留弹窗并展示不含敏感信息的提示")
			}
			if s.currentSite.GA4Property != "properties/old" || s.ga4Choice != "新属性 · properties/new" {
				t.Fatal("保存失败不应改动原绑定或丢失选择")
			}
			f.bindErr = nil
			clickSettingsControl(t, tt, tc.action)
			want := [2]string{"test-a", tc.want}
			if len(f.binds) != 2 || f.binds[0] != want || f.binds[1] != want || s.currentSite.GA4Property != tc.want || s.actionOpen("ga4-binding") {
				t.Fatal("重试应提交同一目标，成功后才更新站点并关闭弹窗")
			}
		})
	}
}

func TestSettingsGA4UnbindDoesNotNeedCandidates(t *testing.T) {
	for _, panel := range []string{"站点", "账号与授权", "数据源"} {
		t.Run(panel, func(t *testing.T) {
			s, f := setupGA4Form(t, "properties/301")
			settings := Settings{GA4Bindings: map[string]string{"test-a": "properties/301", "test-b": dashboard.BindingNone}}
			render := func(c *ui.Context, s *Shell, theme *ui.Theme) {
				switch panel {
				case "站点":
					renderSiteWorkspace(c, s)
				case "账号与授权":
					renderSettingsAccount(c, s, theme, settings)
				case "数据源":
					renderSettingsSources(c, s, theme, settings)
				}
			}
			if panel != "站点" {
				s.currentSite.GA4Property = ""
			} // 已保存的绑定比尚未刷新的站点列表更新。
			tt := settingsTester(s, render)
			if len(f.requests) != 0 || tt.HasText(dashboard.BindingNone) {
				t.Fatal("默认页面不应主动读取候选或展示解绑哨兵")
			}
			clickSettingsControl(t, tt, "管理 GA4 绑定")
			select {
			case <-f.requests:
			case <-time.After(time.Second):
				t.Fatal("打开弹窗后未读取候选")
			}
			if !tt.HasText("测试站点 A") || !tt.HasText("properties/301") {
				t.Fatal("绑定弹窗缺少目标站点/当前属性")
			}
			if panel != "站点" {
				f.results <- ga4FormResult{err: errors.New("权限不足")}
				waitSettingsText(t, tt, "GA4 属性读取失败")
				if !strings.Contains(strings.Join(tt.Texts(), ""), "Analytics 只读权限") {
					t.Fatal("缺少权限指引")
				}
				if panel == "数据源" {
					clickSettingsControl(t, tt, "重试读取属性")
					select {
					case <-f.requests:
					case <-time.After(time.Second):
						t.Fatal("显式重试未生效")
					}
					f.results <- ga4FormResult{}
					waitSettingsText(t, tt, "没有可用的候选属性")
				}
			}
			requireSettingsButton(t, tt, "解除当前绑定", false)
			clickSettingsControl(t, tt, "解除当前绑定")
			if len(f.binds) != 1 || f.binds[0] != [2]string{"test-a", ""} || s.currentSite.GA4Property != "" {
				t.Fatalf("候选未就绪时无法解绑当前站点：%+v", f.binds)
			}
		})
	}
}

func TestSettingsGA4StaleOverviewDoesNotUndoUnbind(t *testing.T) {
	s, _ := setupGA4Form(t, "")
	// 只渲染已有快照；不启动定时器或触发后台读取。
	s.overviewTickerOnce = true
	s.overviewKey, s.overviewRefreshing = overviewRequestKey(*s.currentSite, 28), true
	s.overviewCacheAt = time.Now()
	s.overview = &dashboard.Overview{GA4: dashboard.GA4Overview{Connected: true, PropertyID: "properties/old"}}
	tt := settingsTester(s, func(c *ui.Context, s *Shell, _ *ui.Theme) { renderOverview(c, s) })
	if s.currentSite.GA4Property != "" {
		t.Fatal("后台刷新时旧快照不应回写已经解除的绑定")
	}
	s.overviewRefreshing, s.overviewErr = false, "测试：网络不可用"
	tt.Frame()
	if s.currentSite.GA4Property != "" {
		t.Fatal("刷新失败时不应从旧快照恢复绑定")
	}
	s.overviewErr = ""
	s.overview.GA4.PropertyID = "properties/new"
	tt.Frame()
	if s.currentSite.GA4Property != "properties/new" {
		t.Fatal("成功的自动匹配仍应同步到站点")
	}
}

func TestSettingsGA4DialogExpiresWhenSiteChanges(t *testing.T) {
	s, f := setupGA4Form(t, "properties/301")
	tt := settingsTester(s, func(c *ui.Context, s *Shell, theme *ui.Theme) { renderSiteWorkspace(c, s) })
	clickSettingsControl(t, tt, "管理 GA4 绑定")
	s.currentSite = &s.sites[1]
	tt.Frame()
	if tt.HasText("解除当前绑定") || s.actionOpen("ga4-binding") || len(f.binds) != 0 {
		t.Fatal("旧站点的弹窗不能跟随新站点执行")
	}
}
