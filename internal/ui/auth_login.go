package ui

import (
	"context"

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
			s.SetAuthState("已登录；刷新后生效", "", "", false)
			// 登录后丢弃旧的首页失败状态，下次进入概览会重新读取。
			s.invalidateOverview()
		}
		c.Invalidate()
	}()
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
