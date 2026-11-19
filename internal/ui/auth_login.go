package ui

import (
	"context"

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
