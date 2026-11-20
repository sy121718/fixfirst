package main

import (
	"context"
	"database/sql"

	appui "mygo-seo/internal/ui"

	"mygo-seo/internal/aichat"
)

func seedChatPreview(db *sql.DB) error {
	store, err := aichat.Open(db)
	if err != nil {
		return err
	}
	ctx := context.Background()
	scope := aichat.Scope{WorkspaceID: 1, SiteKey: previewSiteKey}
	sessions, err := store.Sessions(ctx, scope, 10)
	if err != nil || len(sessions) > 0 {
		return err
	}
	session, err := store.CreateSession(ctx, scope, "default")
	if err != nil {
		return err
	}
	if _, err := store.Append(ctx, scope, session.ID, aichat.Message{
		Role: aichat.RoleUser, Content: "这个站最近 28 天哪些页面值得先改？",
		Refs: []string{"本站汇总", "页面 " + previewSiteKey + "blog/a"},
	}); err != nil {
		return err
	}
	if _, err := store.Append(ctx, scope, session.ID, aichat.Message{
		Role: aichat.RoleAssistant, Model: "preview-chat",
		Content:     "先核对 [E1] 的点击变化，再看 [E2] 的技术问题。\n\n下一步：优先改 title 和内部链接，改完回读页面。",
		InputTokens: previewInt(42), OutputTokens: previewInt(18),
	}); err != nil {
		return err
	}
	return nil
}

func previewInt(value int) *int { return &value }

func renderChatPreviews(dir string, db *sql.DB) error {
	if err := seedChatPreview(db); err != nil {
		return err
	}
	deps := appui.Deps{
		Sites: fakes{}, Cache: fakes{}, DetailSearch: previewSearch{db},
		OpenWorkspaceDB: func() (*sql.DB, error) { return db, nil },
	}
	shell := appui.NewDesktopShell(appui.DesktopOptions{Deps: deps})
	p := newPreview(dir, shell.Render)
	p.nav("AI 工作台")
	p.wait("AI 对话")
	p.wait("这个站最近 28 天哪些页面值得先改？")
	p.shot("ai-chat", "这个站最近 28 天哪些页面值得先改？")
	p.size(520, 760)
	p.shot("ai-chat-narrow", "AI 对话")
	p.size(desktopW, desktopH)
	p.reveal("选择引用")
	p.click("选择引用")
	p.layer("ai-chat-refs", "选择对话引用", "应用引用", true)
	p.close("取消")
	return p.err
}
