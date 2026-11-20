package aichat

import (
	"strings"
	"testing"

	"mygo-seo/internal/localdb"
)

func openChatStore(t *testing.T) *Store {
	t.Helper()
	db, err := localdb.Open(t.TempDir() + "/chat.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	store, err := Open(db)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func TestChatSessionsMessagesAndScope(t *testing.T) {
	store := openChatStore(t)
	scope := Scope{WorkspaceID: 3, SiteKey: "sc-domain:example.com"}
	session, err := store.CreateSession(t.Context(), scope, "profile-a")
	if err != nil {
		t.Fatal(err)
	}
	user, err := store.Append(t.Context(), scope, session.ID, Message{
		Role: RoleUser, Content: "这个站最近哪些页面值得先改？", Refs: []string{"本站汇总", "页面 https://example.com/a"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if user.ID == "" || len(user.Refs) != 2 {
		t.Fatalf("用户消息未保存：%+v", user)
	}
	reply, err := store.Append(t.Context(), scope, session.ID, Message{
		Role: RoleAssistant, Content: "先核实 [E1] 的点击变化。", Model: "actual-model",
		InputTokens: intPtr(7), OutputTokens: nil,
	})
	if err != nil {
		t.Fatal(err)
	}
	if reply.OutputTokens != nil || reply.InputTokens == nil || *reply.InputTokens != 7 {
		t.Fatalf("未报告的 token 不应补 0：%+v", reply)
	}
	sessions, err := store.Sessions(t.Context(), scope, 10)
	if err != nil || len(sessions) != 1 || !strings.HasPrefix(sessions[0].Title, "这个站最近") {
		t.Fatalf("会话标题未更新：%v %+v", err, sessions)
	}
	messages, err := store.Messages(t.Context(), scope, session.ID)
	if err != nil || len(messages) != 2 || messages[0].Role != RoleUser || messages[1].Model != "actual-model" {
		t.Fatalf("消息顺序或模型错误：%v %+v", err, messages)
	}
	other := Scope{WorkspaceID: 3, SiteKey: "sc-domain:other.test"}
	if _, err := store.Session(t.Context(), other, session.ID); err == nil {
		t.Fatal("另一属性读到了对话")
	}
	if list, err := store.Sessions(t.Context(), other, 10); err != nil || len(list) != 0 {
		t.Fatalf("另一属性读到会话列表：%v %d", err, len(list))
	}
	if _, err := store.Append(t.Context(), other, session.ID, Message{Role: RoleUser, Content: "x"}); err == nil {
		t.Fatal("向另一属性写入消息")
	}
}

func TestChatUpdateProfileAndReopen(t *testing.T) {
	store := openChatStore(t)
	scope := Scope{WorkspaceID: 1, SiteKey: "https://example.com/"}
	session, err := store.CreateSession(t.Context(), scope, "profile-a")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateProfile(t.Context(), scope, session.ID, "profile-b"); err != nil {
		t.Fatal(err)
	}
	got, err := store.Session(t.Context(), scope, session.ID)
	if err != nil || got.ProfileID != "profile-b" {
		t.Fatalf("连接未更新：%v %+v", err, got)
	}
	if _, err := store.Append(t.Context(), scope, session.ID, Message{Role: RoleAssistant, Content: "", Error: "模型失败"}); err != nil {
		t.Fatal(err)
	}
	messages, err := store.Messages(t.Context(), scope, session.ID)
	if err != nil || len(messages) != 1 || messages[0].Error != "模型失败" || messages[0].Content != "" {
		t.Fatalf("错误消息未保存：%v %+v", err, messages)
	}
}

func intPtr(value int) *int { return &value }
