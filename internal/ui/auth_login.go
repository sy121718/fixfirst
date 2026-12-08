package ui

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/oauth"
)

// LocalOAuthLogin 用本地 settings 启动自动回调 OAuth 登录。
type LocalOAuthLogin struct{}

type loginSessionAdapter struct {
	session *oauth.LoginSession
}

func (a loginSessionAdapter) AuthURLText() string { return a.session.AuthURLText() }

func (a loginSessionAdapter) Wait(ctx context.Context) error {
	_, err := a.session.Wait(ctx)
	return err
}

// beginLogin 启动浏览器授权，并在完成后请求重绘。
// 登录过程不阻塞界面；状态写入 Shell，供各面板读取。
func (s *Shell) beginLogin(c *ui.Context) {
	if s.dep.AuthLogin == nil {
		return
	}
	session, err := s.dep.AuthLogin.BeginLogin(context.Background())
	if err != nil {
		s.SetAuthState("登录启动失败", "", err.Error(), false)
		return
	}
	s.SetAuthState("等待浏览器授权…", session.AuthURLText(), "", true)
	go func() {
		if err := session.Wait(context.Background()); err != nil {
			s.SetAuthState("登录失败", "", err.Error(), false)
		} else {
			s.SetAuthState("已登录；正在读取该账号的站点", "", "", false)
			s.authMu.Lock()
			s.authChanged = true
			s.authMu.Unlock()
		}
		c.Invalidate()
	}()
}

// resetChangedGrant 在界面线程撤下旧授权的数据、抽屉和待发送工作，再从新账号读取。
func (s *Shell) resetChangedGrant() {
	s.authMu.Lock()
	changed := s.authChanged
	s.authChanged = false
	s.authMu.Unlock()
	if !changed {
		return
	}
	s.siteLoads = make(chan siteLoadResult, 1)
	s.sites, s.currentSite, s.sitesStatus = nil, nil, ""
	s.siteLoading, s.siteRefreshing, s.cacheLoaded, s.siteAttempted = false, false, false, false
	s.siteCacheSeq.Add(1)
	s.siteTasks = nil
	s.clearPortfolio()
	s.siteCacheAt, s.siteNextRetry = time.Time{}, time.Time{}
	s.tasks, s.task, s.selectedTask, s.tasksStatus = nil, nil, "", ""
	s.events, s.cursor, s.approvals, s.apprStatus = nil, 0, nil, ""
	s.compareSiteKeys = nil
	s.sitePickStates = make(map[string]*ui.CheckState)
	s.compareMu.Lock()
	s.compareKey, s.compareStates = "", make(map[string]*compareOverviewState)
	s.compareMu.Unlock()
	s.ga4PropsMu.Lock()
	s.ga4PropsToken++
	s.ga4Props, s.ga4PropsLoaded, s.ga4PropsLoading, s.ga4PropsErr = nil, false, false, ""
	s.ga4PropsMu.Unlock()
	s.closeAction()
	s.clearSiteDetail()
	s.reconcileAIWorkspace()
	s.leaveAIWorkspace()
	s.resetSiteForms()
	s.CloseReport()
	s.invalidateOverview()
}

// renderLoginStatus 显示登录进度或结果，不重复绘制操作按钮。
func (s *Shell) renderLoginStatus(c *ui.Context, t *ui.Theme) {
	state := s.AuthStateView()
	switch {
	case state.Busy:
		renderStatus(c, t, StatusLoading, state.Status)
		if state.URL != "" {
			ui.Text(c, "浏览器未自动打开时，访问授权地址："+shortError(state.URL, 120)).
				FontSize(11).TextColor(t.TextMuted)
		}
	case state.Err != "":
		renderStatus(c, t, StatusError, "登录失败："+shortError(state.Err, 160))
	case state.Status != "":
		renderStatus(c, t, StatusReady, state.Status)
	}
}

// BeginLogin 实现 AuthLoginSource。
func (LocalOAuthLogin) BeginLogin(context.Context) (LoginSession, error) {
	storeCfg, err := localcfg.Open()
	if err != nil {
		return nil, err
	}
	settings, err := storeCfg.Settings()
	if err != nil {
		return nil, err
	}
	config, err := oauth.ConfigFromSettings(settings, "", "")
	if err != nil {
		return nil, err
	}
	service := &oauth.LoginService{
		Store: storeCfg, Config: config,
		Options: oauth.LoginOptions{
			Email: settings.DefaultAccount, OpenBrowser: oauth.OpenBrowser,
		},
	}
	session, err := service.Begin()
	if err != nil {
		return nil, err
	}
	return loginSessionAdapter{session: session}, nil
}
