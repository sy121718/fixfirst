package ui

import (
	"context"
	"database/sql"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/localdb"
	"mygo-seo/internal/seoteam"
)

type chatCall struct {
	profile, system, user string
}

type chatRunnerStub struct {
	mu    sync.Mutex
	calls []chatCall
	reply seoteam.Reply
	err   error
}

func (r *chatRunnerStub) Chat(_ context.Context, profile, system, user string) (seoteam.Reply, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, chatCall{profile: profile, system: system, user: user})
	return r.reply, r.err
}

func (r *chatRunnerStub) snapshot() []chatCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]chatCall(nil), r.calls...)
}

type chatDemoProfiles struct{}

func (chatDemoProfiles) options() ([]teamProfileOption, error) {
	return []teamProfileOption{
		{ID: "p1", Label: "演示模型 A"},
		{ID: "p2", Label: "演示模型 B"},
	}, nil
}

func newChatJourney(t *testing.T, runner *chatRunnerStub) (*Shell, *ui.Tester, *sql.DB) {
	t.Helper()
	t.Setenv("MYGO_SEO_HOME", t.TempDir())
	db, err := localdb.Open(t.TempDir() + "/chat.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	dep := Deps{
		Sites: auditDemoSites{
			{WorkspaceID: 1, ID: 1, Key: "sc-domain:a.example", Domain: "sc-domain:a.example", Label: "演示商店 A"},
			{WorkspaceID: 1, ID: 2, Key: "sc-domain:b.example", Domain: "sc-domain:b.example", Label: "演示商店 B"},
		},
		TeamProfiles:    chatDemoProfiles{}.options,
		TeamModel:       runner,
		OpenWorkspaceDB: func() (*sql.DB, error) { return db, nil },
	}
	s := NewShell(dep)
	if err := s.LoadSites(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.NavTo(PanelAI)
	return s, aiJourneyTester(s, 1180, 900), db
}

func waitChat(t *testing.T, tt *ui.Tester, ready func() bool) {
	t.Helper()
	for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); {
		tt.Frame()
		if ready() {
			tt.Frame()
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("对话状态未在预期时间内完成：%q", tt.Texts())
}

func TestAIChatSendPersistAndReopen(t *testing.T) {
	runner := &chatRunnerStub{reply: seoteam.Reply{Text: "先核实证据。", Model: "actual-a", InputTokens: chatIntPtr(5)}}
	s, tt, _ := newChatJourney(t, runner)
	tt.Frame()
	if !tt.HasText("AI 对话") || !tt.HasText("给 AI 分析员发消息") {
		t.Fatal("AI 工作台没有默认显示对话界面")
	}
	if calls := runner.snapshot(); len(calls) != 0 {
		t.Fatal("打开对话页面就调用了模型")
	}
	auditType(t, tt, "给 AI 分析员发消息", "这个站先改什么？")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	waitChat(t, tt, func() bool {
		return tt.HasText("先核实证据。") && len(runner.snapshot()) == 1
	})
	calls := runner.snapshot()
	if len(calls) != 1 || calls[0].profile != "p1" || !strings.Contains(calls[0].user, "这个站先改什么？") ||
		!strings.Contains(calls[0].system, "只使用本轮给出的 SEO 聚合证据") || !strings.Contains(calls[0].user, "本站汇总") {
		t.Fatalf("模型调用内容错误：%+v", calls)
	}
	if !tt.HasText("模型：actual-a") || !tt.HasText("输入 5") {
		t.Fatal("没有显示实际模型和用量")
	}

	// 新窗口只读同一本机库，不能重复调用模型。
	reopened := NewShell(s.dep)
	if err := reopened.LoadSites(t.Context()); err != nil {
		t.Fatal(err)
	}
	reopened.NavTo(PanelAI)
	replay := aiJourneyTester(reopened, 1180, 900)
	waitChat(t, replay, func() bool { return replay.HasText("先核实证据。") })
	if len(runner.snapshot()) != 1 {
		t.Fatal("回看历史重新调用了模型")
	}
}

func TestAIChatProfileAndReferences(t *testing.T) {
	runner := &chatRunnerStub{reply: seoteam.Reply{Text: "回答", Model: "actual-a"}}
	s, tt, _ := newChatJourney(t, runner)
	tt.Frame()
	auditType(t, tt, "给 AI 分析员发消息", "第一问")
	auditClick(t, tt, "发送消息")
	waitChat(t, tt, func() bool { return len(runner.snapshot()) == 1 })
	aiJourneySelect(t, tt, "对话模型", "演示模型 B")
	auditType(t, tt, "给 AI 分析员发消息", "第二问")
	auditClick(t, tt, "发送消息")
	waitChat(t, tt, func() bool { return len(runner.snapshot()) == 2 })
	if calls := runner.snapshot(); calls[1].profile != "p2" {
		t.Fatalf("切换模型后仍使用旧连接：%+v", calls)
	}

	auditClick(t, tt, "选择引用")
	auditType(t, tt, "引用页面 URL", "https://a.example/page")
	auditClick(t, tt, "添加页面引用")
	auditClick(t, tt, "应用引用")
	if !tt.HasText("https://a.example/page") {
		t.Fatal("页面引用没有出现在对话中")
	}
	auditType(t, tt, "给 AI 分析员发消息", "第三问")
	auditClick(t, tt, "发送消息")
	waitChat(t, tt, func() bool { return len(runner.snapshot()) == 3 })
	calls := runner.snapshot()
	if !strings.Contains(calls[2].user, "https://a.example/page") || !strings.Contains(calls[2].user, "第三问") {
		t.Fatalf("页面引用没有发送给模型：%+v", calls[2])
	}

	// 切站不共享会话；切回后仍能读回原对话。
	if err := s.SelectSite(t.Context(), 2); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("先核实证据。") || tt.HasText("第三问") {
		t.Fatal("另一站点读到了原站点对话")
	}
	if err := s.SelectSite(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	waitChat(t, tt, func() bool { return tt.HasText("第三问") })
	if len(runner.snapshot()) != 3 {
		t.Fatal("切回原站重新调用了模型")
	}
}

func chatIntPtr(value int) *int { return &value }

func TestAIChatEnterSendsAndShiftEnterBreaksLine(t *testing.T) {
	runner := &chatRunnerStub{reply: seoteam.Reply{Text: "收到", Model: "actual-a"}}
	_, tt, _ := newChatJourney(t, runner)
	tt.Frame()
	auditType(t, tt, "给 AI 分析员发消息", "第一行")
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Frame()
	tt.Type("第二行")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	waitChat(t, tt, func() bool { return len(runner.snapshot()) == 1 })
	calls := runner.snapshot()
	if len(calls) != 1 || !strings.Contains(calls[0].user, "第一行") || !strings.Contains(calls[0].user, "第二行") {
		t.Fatalf("Enter 未发送完整内容：%+v", calls)
	}
}
