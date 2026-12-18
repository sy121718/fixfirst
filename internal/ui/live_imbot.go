package ui

import (
	"context"
	"fmt"
	"sync"
	"time"

	"mygo-seo/internal/automation"
	"mygo-seo/internal/imbot"
	"mygo-seo/internal/localcfg"
)

// IMBotSource 为桌面设置面板与任务中心提供内置机器人的配置、状态与推送能力。
type IMBotSource interface {
	Load() (imbot.Config, error)
	Save(cfg imbot.Config) error
	Status() imbot.RuntimeStatus
	GeneratePairingCode() (imbot.PairingCode, error)
	TestPlatform(ctx context.Context, cfg imbot.Config, platform imbot.Platform) (string, error)
	SendTestReport(ctx context.Context, cfg imbot.Config) error
	NotifyTask(task automation.Task)
}

// LiveIMBot 连接本地 imbot.json 与运行中的 imbot.Manager。
type LiveIMBot struct {
	mgr *imbot.Manager

	mu         sync.Mutex
	configPath string
	statusPath string
}

// NewLiveIMBot 创建内置机器人来源；mgr 为 nil 时退化为只读写配置与状态快照。
func NewLiveIMBot(mgr *imbot.Manager) *LiveIMBot {
	return &LiveIMBot{mgr: mgr}
}

func (l *LiveIMBot) paths() (string, string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.configPath != "" && l.statusPath != "" {
		return l.configPath, l.statusPath, nil
	}
	storeCfg, err := localcfg.Open()
	if err != nil {
		return "", "", err
	}
	l.configPath = storeCfg.Path(imbot.ConfigFileName)
	l.statusPath = storeCfg.Path(imbot.StatusFileName)
	return l.configPath, l.statusPath, nil
}

// Load 读取本地机器人配置。
func (l *LiveIMBot) Load() (imbot.Config, error) {
	if l.mgr != nil {
		return l.mgr.Load()
	}
	path, _, err := l.paths()
	if err != nil {
		return imbot.Config{}, err
	}
	return imbot.Load(path)
}

// Save 保存本地机器人配置并在当前宿主激活时热重载适配器。
func (l *LiveIMBot) Save(cfg imbot.Config) error {
	if l.mgr != nil {
		return l.mgr.Save(cfg)
	}
	path, _, err := l.paths()
	if err != nil {
		return err
	}
	return imbot.Save(path, cfg)
}

// Status 读取实时运行状态（如由常驻调度器托管则读取其心跳文件）。
func (l *LiveIMBot) Status() imbot.RuntimeStatus {
	if l.mgr != nil {
		return l.mgr.Status()
	}
	_, statusPath, err := l.paths()
	if err == nil {
		if st, ok := imbot.ReadRuntimeStatus(statusPath, 45*time.Second); ok {
			return st
		}
	}
	cfg, _ := l.Load()
	return imbot.RuntimeStatus{
		Enabled: cfg.Enabled,
		Platforms: map[imbot.Platform]imbot.AdapterStatus{
			imbot.PlatformFeishu:   {Platform: imbot.PlatformFeishu, Enabled: cfg.Feishu.Enabled},
			imbot.PlatformTelegram: {Platform: imbot.PlatformTelegram, Enabled: cfg.Telegram.Enabled},
			imbot.PlatformQQ:       {Platform: imbot.PlatformQQ, Enabled: cfg.QQ.Enabled},
		},
	}
}

// GeneratePairingCode 生成 10 分钟有效的绑定码。
func (l *LiveIMBot) GeneratePairingCode() (imbot.PairingCode, error) {
	if l.mgr != nil {
		return l.mgr.GeneratePairingCode()
	}
	cfg, err := l.Load()
	if err != nil {
		return imbot.PairingCode{}, err
	}
	code, err := imbot.GeneratePairingCode(time.Now().UTC())
	if err != nil {
		return imbot.PairingCode{}, err
	}
	cfg.PendingBind = &code
	if err := l.Save(cfg); err != nil {
		return imbot.PairingCode{}, err
	}
	return code, nil
}

// TestPlatform 测试飞书、Telegram 或 QQ 配置连通性。
func (l *LiveIMBot) TestPlatform(ctx context.Context, cfg imbot.Config, platform imbot.Platform) (string, error) {
	if l.mgr != nil {
		return l.mgr.TestPlatform(ctx, cfg, platform)
	}
	mgr, err := imbot.NewManager(imbot.ManagerOpts{})
	if err != nil {
		return "", fmt.Errorf("初始化测试管理器失败: %w", err)
	}
	return mgr.TestPlatform(ctx, cfg, platform)
}

// SendTestReport 向所有勾选了日报推送的已绑定会话发送一份真实简报。
func (l *LiveIMBot) SendTestReport(ctx context.Context, cfg imbot.Config) error {
	if l.mgr != nil {
		return l.mgr.SendTestReport(ctx, cfg)
	}
	mgr, err := imbot.NewManager(imbot.ManagerOpts{})
	if err != nil {
		return err
	}
	return mgr.SendTestReport(ctx, cfg)
}

// NotifyTask 在任务终态时向绑定会话推送任务摘要。
func (l *LiveIMBot) NotifyTask(task automation.Task) {
	if l.mgr != nil {
		l.mgr.NotifyTask(task)
	}
}
