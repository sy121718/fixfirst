package imbot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	larkevent "github.com/larksuite/oapi-sdk-go/v3/event"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
)

func strPtr(s string) *string { return &s }

func TestFeishuEventParsingCardAndTest(t *testing.T) {
	// 1. 解析群聊 @ 文本消息并剥离 @_user_1。
	evt := &larkim.P2MessageReceiveV1{
		EventV2Base: &larkevent.EventV2Base{Header: &larkevent.EventHeader{EventID: "ev-1"}},
		Event: &larkim.P2MessageReceiveV1Data{
			Sender: &larkim.EventSender{
				SenderType: strPtr("user"),
				SenderId:   &larkim.UserId{OpenId: strPtr("ou_sender")},
			},
			Message: &larkim.EventMessage{
				MessageId:   strPtr("om_1"),
				ChatId:      strPtr("oc_group"),
				ChatType:    strPtr("group"),
				MessageType: strPtr("text"),
				Content:     strPtr(`{"text":"@_user_1 看一下今天收录"}`),
				Mentions: []*larkim.MentionEvent{
					{Key: strPtr("@_user_1"), MentionedType: strPtr("bot")},
				},
			},
		},
	}
	msg, eid, ok := ParseFeishuMessageEvent(evt)
	if !ok || eid != "ev-1" {
		t.Fatalf("解析文本事件失败: ok=%v eid=%q", ok, eid)
	}
	if !msg.MentionedBot || msg.ChatType != ChatGroup || msg.Text != "看一下今天收录" || msg.SenderID != "ou_sender" {
		t.Fatalf("消息字段不符: %+v", msg)
	}

	// 2. 解析 post 富文本并过滤 bot 自身消息。
	postEvt := &larkim.P2MessageReceiveV1{
		Event: &larkim.P2MessageReceiveV1Data{
			Sender: &larkim.EventSender{SenderType: strPtr("user"), SenderId: &larkim.UserId{OpenId: strPtr("ou_2")}},
			Message: &larkim.EventMessage{
				MessageId:   strPtr("om_2"),
				ChatId:      strPtr("oc_p2p"),
				ChatType:    strPtr("p2p"),
				MessageType: strPtr("post"),
				Content:     strPtr(`{"title":"日报","content":[[{"tag":"text","text":"查一下"}]]}`),
			},
		},
	}
	pMsg, _, ok := ParseFeishuMessageEvent(postEvt)
	if !ok || pMsg.ChatType != ChatPrivate || !strings.Contains(pMsg.Text, "查一下") {
		t.Fatalf("post 解析不符: ok=%v msg=%+v", ok, pMsg)
	}

	botEvt := &larkim.P2MessageReceiveV1{
		Event: &larkim.P2MessageReceiveV1Data{
			Sender:  &larkim.EventSender{SenderType: strPtr("bot")},
			Message: postEvt.Event.Message,
		},
	}
	if _, _, ok := ParseFeishuMessageEvent(botEvt); ok {
		t.Fatal("机器人自己的消息应被忽略")
	}

	// 3. 去重与 Interactive Card 2.0 结构校验。
	ad := NewFeishuAdapter(FeishuConfig{Enabled: true, AppID: "cli_x", AppSecret: "secret_x"})
	if !ad.markSeen("ev-1", "om_1") || ad.markSeen("ev-1", "om_1") {
		t.Fatal("重复事件应当被去重")
	}
	cardJSON := BuildFeishuCard("每日简报", "**点击**：100")
	var card map[string]any
	if err := json.Unmarshal([]byte(cardJSON), &card); err != nil || card["schema"] != "2.0" {
		t.Fatalf("飞书卡片结构非法: %s", cardJSON)
	}

	// 4. 离线模拟 token + bot/v3/info 验证 Test() 与 Send()。
	var replied bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/open-apis/auth/v3/tenant_access_token/internal":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "tenant_access_token": "t-123", "expire": 7200})
		case "/open-apis/bot/v3/info":
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "bot": map[string]any{"app_name": "FixFirst飞书助手"}})
		case "/open-apis/im/v1/messages/om_1/reply":
			replied = true
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"message_id": "om_reply"}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	mockAd := NewFeishuAdapter(FeishuConfig{Enabled: true, Domain: srv.URL, AppID: "cli_x", AppSecret: "secret_x", UseCard: true})
	botName, err := mockAd.Test(context.Background())
	if err != nil || botName != "FixFirst飞书助手" {
		t.Fatalf("飞书 Test 失败: name=%q err=%v", botName, err)
	}
	if err := mockAd.Send(context.Background(), OutgoingMessage{ChatID: "oc_group", ReplyToID: "om_1", Title: "标题", Markdown: "正文"}); err != nil || !replied {
		t.Fatalf("飞书 Send 失败: replied=%v err=%v", replied, err)
	}
}
