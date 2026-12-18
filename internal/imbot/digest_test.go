package imbot

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mygo-seo/internal/airuntime"
	"mygo-seo/internal/automation"
	"mygo-seo/internal/contracts"
	"mygo-seo/internal/mcp"
)

func TestDigestAndBroadcastAndLock(t *testing.T) {
	// 1. FormatTaskDigest 提取结构化摘要与证据。
	task := automation.Task{
		ID: "task-1", SiteKey: "sc-domain:example.com", SiteLabel: "example.com",
		Workflow: "daily-opportunities", WorkflowTitle: "每日搜索机会检查",
		Status: automation.StatusComplete, Trigger: automation.TriggerScheduled,
		UpdatedAt: time.Now(),
		Result: &contracts.Result{
			Status:   contracts.StatusComplete,
			Text:     "发现 2 个高机会词",
			Data:     json.RawMessage(`{"summary":"平均排名 6.2","items":[{"query":"go seo"}]}`),
			Warnings: []string{"GA4 未绑定"},
		},
		Evidence: []automation.Evidence{{Label: "报告数据", Detail: "点击 120"}},
	}
	title, md := FormatTaskDigest(task)
	if !strings.Contains(title, "完成") || !strings.Contains(md, "平均排名 6.2") || !strings.Contains(md, "GA4 未绑定") {
		t.Fatalf("任务摘要格式不完整: title=%q md=%q", title, md)
	}

	// 2. BuildDailyBrief：AI 成功与 AI 失败降级均可产出简报。
	disp := &fakeMCPDispatcher{}
	mcpSrv := mcp.New(contracts.NewRegistryWithExtensions(), disp)
	cfg := DefaultConfig()
	cfg.AIDigest = true

	_, briefWithAI := BuildDailyBrief(context.Background(), RouterDeps{
		MCP:      mcpSrv,
		Config:   func() Config { return cfg },
		AIClient: func(string) (airuntime.Client, error) { return &scriptAIClient{}, nil },
	}, "")
	if !strings.Contains(briefWithAI, "AI 重点解读") || !strings.Contains(briefWithAI, "320") {
		t.Fatalf("AI 简报缺失预期内容: %s", briefWithAI)
	}

	_, briefFallback := BuildDailyBrief(context.Background(), RouterDeps{
		MCP:      mcpSrv,
		Config:   func() Config { return cfg },
		AIClient: func(string) (airuntime.Client, error) { return nil, errors.New("offline") },
	}, "")
	if !strings.Contains(briefFallback, "320") {
		t.Fatalf("AI 不可用时应保留确定性简报: %s", briefFallback)
	}

	// 3. BroadcastReports 只向启用平台且 ReceiveReports=true 的会话推送。
	cfg.Feishu.Enabled = true
	cfg.Telegram.Enabled = true
	cfg.Bindings = []BoundChat{
		{Platform: PlatformFeishu, ChatID: "oc_yes", ChatType: ChatGroup, ReceiveReports: true},
		{Platform: PlatformTelegram, ChatID: "tg_no", ChatType: ChatPrivate, ReceiveReports: false},
	}
	var sentTo []string
	err := BroadcastReports(context.Background(), cfg, func(_ context.Context, p Platform, msg OutgoingMessage) error {
		sentTo = append(sentTo, string(p)+":"+msg.ChatID)
		return nil
	}, "每日简报", "内容")
	if err != nil || len(sentTo) != 1 || sentTo[0] != "feishu:oc_yes" {
		t.Fatalf("广播目标不符: sentTo=%v err=%v", sentTo, err)
	}

	// 4. 文件锁互斥与状态心跳。
	dir := t.TempDir()
	lockPath := filepath.Join(dir, LockFileName)
	l1, ok1, err := TryAcquireLock(lockPath)
	if err != nil || !ok1 {
		t.Fatalf("首次加锁应成功: ok=%v err=%v", ok1, err)
	}
	defer l1.Release()

	l2, ok2, err := TryAcquireLock(lockPath)
	if err != nil || ok2 || l2 != nil {
		t.Fatalf("重复加锁应被拒绝: ok=%v err=%v", ok2, err)
	}

	statusPath := filepath.Join(dir, StatusFileName)
	if err := WriteRuntimeStatus(statusPath, RuntimeStatus{
		OwnerPID: 42, OwnerRole: "scheduler", UpdatedAt: time.Now().UTC(), Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	st, fresh := ReadRuntimeStatus(statusPath, time.Minute)
	if !fresh || st.OwnerRole != "scheduler" || st.OwnerPID != 42 {
		t.Fatalf("状态文件读取异常: fresh=%v st=%+v", fresh, st)
	}
}
