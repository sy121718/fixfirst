package imbot

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"mygo-seo/internal/airuntime"
	"mygo-seo/internal/automation"
	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/mcp"
)

// ManagerOpts 配置内置机器人网关管理器。
type ManagerOpts struct {
	ConfigDir  string
	DB         *sql.DB
	MCP        *mcp.Server
	Automation *automation.Service
	Sites      func(context.Context) ([]SiteOption, error)
	AIClient   func(profileID string) (airuntime.Client, error)
	Logger     *log.Logger
}

// Manager 统一管理飞书、Telegram、QQ 适配器生命周期、单宿主文件锁、策略路由与主动日报。
type Manager struct {
	configPath string
	lockPath   string
	statusPath string
	logger     *log.Logger

	mu           sync.RWMutex
	cfg          Config
	cfgMtime     time.Time
	adapters     map[Platform]Adapter
	ownerRole    string
	isOwner      bool
	lock         *ProcessLock
	parentCtx    context.Context
	adapterStop  context.CancelFunc
	heartbeatEnd chan struct{}

	history *HistoryStore
	policy  *PolicyEngine
	router  *Router
}

// NewManager 创建机器人管理器。
func NewManager(opts ManagerOpts) (*Manager, error) {
	dir := opts.ConfigDir
	if dir == "" {
		storeCfg, err := localcfg.Open()
		if err != nil {
			return nil, err
		}
		dir = storeCfg.Root
	}
	history, err := OpenHistoryStore(opts.DB)
	if err != nil {
		return nil, err
	}
	configPath := filepath.Join(dir, ConfigFileName)
	cfg, err := Load(configPath)
	if err != nil {
		cfg = DefaultConfig()
	}
	var mtime time.Time
	if info, statErr := os.Stat(configPath); statErr == nil {
		mtime = info.ModTime()
	}

	logger := opts.Logger
	if logger == nil {
		logger = log.Default()
	}
	m := &Manager{
		configPath: configPath,
		lockPath:   filepath.Join(dir, LockFileName),
		statusPath: filepath.Join(dir, StatusFileName),
		logger:     logger,
		cfg:        cfg,
		cfgMtime:   mtime,
		adapters:   make(map[Platform]Adapter),
		history:    history,
	}

	routerDeps := RouterDeps{
		MCP:        opts.MCP,
		Automation: opts.Automation,
		Sites:      opts.Sites,
		AIClient:   opts.AIClient,
		History:    history,
		Config:     m.Config,
		OnBind:     m.bindWithCode,
		OnUnbind:   m.removeBinding,
		Send:       m.Send,
	}
	m.router = NewRouter(routerDeps)
	m.policy = NewPolicyEngine(m.Config, m.Send, m.router.HandleMessage)
	return m, nil
}

// Config 返回当前内存配置副本。
func (m *Manager) Config() Config {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cfg.Clone()
}

// Load 读取磁盘配置。
func (m *Manager) Load() (Config, error) {
	return Load(m.configPath)
}

// Save 保存配置到磁盘并热更新运行中的适配器。
func (m *Manager) Save(cfg Config) error {
	if err := Save(m.configPath, cfg); err != nil {
		return err
	}
	normalized := cfg.Normalized()
	var mtime time.Time
	if info, err := os.Stat(m.configPath); err == nil {
		mtime = info.ModTime()
	}
	m.mu.Lock()
	m.cfg = normalized
	m.cfgMtime = mtime
	ctx := m.parentCtx
	owner := m.isOwner
	m.mu.Unlock()

	if owner && ctx != nil {
		m.restartAdapters(ctx, normalized)
		m.writeStatusFile()
	}
	return nil
}

// Start 尝试持有单宿主锁并启动所有已启用平台的双向连接；
// 如果已有另一个进程（如常驻调度器）持有锁，则静默退让为只读观察者，避免冲突。
func (m *Manager) Start(ctx context.Context, ownerRole string) error {
	lock, acquired, err := TryAcquireLock(m.lockPath)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.parentCtx = ctx
	m.ownerRole = ownerRole
	m.isOwner = acquired
	m.lock = lock
	cfg := m.cfg.Clone()
	m.mu.Unlock()

	if !acquired {
		m.logger.Printf("机器人入站连接由另一宿主进程托管，当前进程（%s）只保留状态查看与主动推送", ownerRole)
		return nil
	}

	m.restartAdapters(ctx, cfg)
	m.writeStatusFile()

	done := make(chan struct{})
	m.mu.Lock()
	m.heartbeatEnd = done
	m.mu.Unlock()

	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		defer close(done)
		lastStatus := time.Now()
		for {
			select {
			case <-ctx.Done():
				m.stopAdapters()
				m.releaseLock()
				return
			case <-ticker.C:
				m.ReloadFromDiskIfChanged(ctx)
				if time.Since(lastStatus) >= 15*time.Second {
					m.writeStatusFile()
					lastStatus = time.Now()
				}
			}
		}
	}()
	return nil
}

// Stop 主动停止当前管理器的适配器并释放文件锁。
func (m *Manager) Stop() {
	m.stopAdapters()
	m.releaseLock()
}

// ReloadFromDiskIfChanged 在常驻调度器 Tick 时检测 imbot.json 变更并热重载。
func (m *Manager) ReloadFromDiskIfChanged(ctx context.Context) {
	info, err := os.Stat(m.configPath)
	if err != nil {
		return
	}
	m.mu.RLock()
	last := m.cfgMtime
	owner := m.isOwner
	m.mu.RUnlock()
	if !info.ModTime().After(last) {
		return
	}
	cfg, err := Load(m.configPath)
	if err != nil {
		return
	}
	m.mu.Lock()
	m.cfg = cfg
	m.cfgMtime = info.ModTime()
	m.mu.Unlock()
	if owner {
		m.restartAdapters(ctx, cfg)
		m.writeStatusFile()
	}
}

func (m *Manager) restartAdapters(ctx context.Context, cfg Config) {
	m.stopAdapters()
	if !cfg.Enabled || ctx == nil || ctx.Err() != nil {
		return
	}
	runCtx, cancel := context.WithCancel(ctx)
	adapters := make(map[Platform]Adapter)
	if cfg.Feishu.Enabled {
		adapters[PlatformFeishu] = NewFeishuAdapter(cfg.Feishu)
	}
	if cfg.Telegram.Enabled {
		adapters[PlatformTelegram] = NewTelegramAdapter(cfg.Telegram)
	}
	if cfg.QQ.Enabled {
		adapters[PlatformQQ] = NewQQAdapter(cfg.QQ)
	}

	m.mu.Lock()
	m.adapterStop = cancel
	m.adapters = adapters
	m.mu.Unlock()

	for platform, adapter := range adapters {
		p, ad := platform, adapter
		go func() {
			if err := ad.Start(runCtx, func(msg IncomingMessage) {
				m.policy.Handle(runCtx, msg)
			}); err != nil && runCtx.Err() == nil {
				m.logger.Printf("机器人适配器 %s 异常退出: %v", p, err)
			}
		}()
	}
}

func (m *Manager) stopAdapters() {
	m.mu.Lock()
	cancel := m.adapterStop
	m.adapterStop = nil
	m.adapters = make(map[Platform]Adapter)
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (m *Manager) releaseLock() {
	m.mu.Lock()
	lock := m.lock
	m.lock = nil
	m.isOwner = false
	m.mu.Unlock()
	if lock != nil {
		_ = lock.Release()
	}
}

// Status 返回实时运行状态；非宿主进程会读取最新的状态快照文件。
func (m *Manager) Status() RuntimeStatus {
	m.mu.RLock()
	owner := m.isOwner
	role := m.ownerRole
	cfg := m.cfg.Clone()
	adapters := make(map[Platform]Adapter, len(m.adapters))
	for k, v := range m.adapters {
		adapters[k] = v
	}
	m.mu.RUnlock()

	if !owner {
		if snap, fresh := ReadRuntimeStatus(m.statusPath, 45*time.Second); fresh {
			return snap
		}
		return RuntimeStatus{
			Enabled:   cfg.Enabled,
			Platforms: emptyPlatformStatuses(cfg),
		}
	}

	statuses := emptyPlatformStatuses(cfg)
	for p, ad := range adapters {
		statuses[p] = ad.Status()
	}
	return RuntimeStatus{
		OwnerPID:  os.Getpid(),
		OwnerRole: role,
		UpdatedAt: time.Now().UTC(),
		Enabled:   cfg.Enabled,
		Platforms: statuses,
	}
}

func emptyPlatformStatuses(cfg Config) map[Platform]AdapterStatus {
	return map[Platform]AdapterStatus{
		PlatformFeishu:   {Platform: PlatformFeishu, Enabled: cfg.Feishu.Enabled},
		PlatformTelegram: {Platform: PlatformTelegram, Enabled: cfg.Telegram.Enabled},
		PlatformQQ:       {Platform: PlatformQQ, Enabled: cfg.QQ.Enabled},
	}
}

func (m *Manager) writeStatusFile() {
	_ = WriteRuntimeStatus(m.statusPath, m.Status())
}

// Send 通过已运行的适配器或临时直连适配器向目标平台发送消息。
func (m *Manager) Send(ctx context.Context, platform Platform, msg OutgoingMessage) error {
	m.mu.RLock()
	adapter := m.adapters[platform]
	cfg := m.cfg.Clone()
	m.mu.RUnlock()

	if adapter == nil {
		if platform == PlatformQQ && cfg.QQ.Enabled && cfg.QQ.Mode == defaultQQMode {
			return sendQQOneShot(ctx, cfg.QQ, msg)
		}
		var err error
		adapter, err = buildOutboundAdapter(cfg, platform)
		if err != nil {
			return err
		}
	}
	return adapter.Send(ctx, msg)
}

func buildOutboundAdapter(cfg Config, platform Platform) (Adapter, error) {
	switch platform {
	case PlatformFeishu:
		if !cfg.Feishu.Enabled {
			return nil, errors.New("飞书未启用")
		}
		return NewFeishuAdapter(cfg.Feishu), nil
	case PlatformTelegram:
		if !cfg.Telegram.Enabled {
			return nil, errors.New("Telegram 未启用")
		}
		return NewTelegramAdapter(cfg.Telegram), nil
	case PlatformQQ:
		if !cfg.QQ.Enabled {
			return nil, errors.New("QQ 未启用")
		}
		if cfg.QQ.Mode == qqModeReverse {
			return nil, errors.New("QQ 反向 WebSocket 需要宿主运行中才能主动发送")
		}
		return nil, errors.New("QQ 需通过活动 WebSocket 会话发送")
	default:
		return nil, errors.New("未知平台")
	}
}

// TestPlatform 对指定平台执行连通性自检（绝不泄露密钥）。
func (m *Manager) TestPlatform(ctx context.Context, cfg Config, platform Platform) (string, error) {
	cfg = cfg.Normalized()
	switch platform {
	case PlatformFeishu:
		return NewFeishuAdapter(cfg.Feishu).Test(ctx)
	case PlatformTelegram:
		return NewTelegramAdapter(cfg.Telegram).Test(ctx)
	case PlatformQQ:
		m.mu.RLock()
		active := m.adapters[PlatformQQ]
		m.mu.RUnlock()
		if active != nil && cfg.QQ.Mode == qqModeReverse {
			return active.Test(ctx)
		}
		return NewQQAdapter(cfg.QQ).Test(ctx)
	default:
		return "", errors.New("未知平台")
	}
}

// GeneratePairingCode 生成并保存新的 10 分钟一次性绑定码。
func (m *Manager) GeneratePairingCode() (PairingCode, error) {
	cfg, err := m.Load()
	if err != nil {
		return PairingCode{}, err
	}
	code, err := GeneratePairingCode(time.Now().UTC())
	if err != nil {
		return PairingCode{}, err
	}
	cfg.PendingBind = &code
	if err := m.Save(cfg); err != nil {
		return PairingCode{}, err
	}
	return code, nil
}

// SendTestReport 向所有勾选了日报推送的绑定会话发送一条真实格式的测试简报。
func (m *Manager) SendTestReport(ctx context.Context, cfg Config) error {
	cfg = cfg.Normalized()
	if !cfg.Enabled {
		return errors.New("请先启用机器人接入")
	}
	title, md := BuildDailyBrief(ctx, RouterDeps{
		MCP:        m.router.deps.MCP,
		Automation: m.router.deps.Automation,
		Sites:      m.router.deps.Sites,
		AIClient:   m.router.deps.AIClient,
		History:    m.history,
		Config:     func() Config { return cfg },
	}, cfg.DefaultSite)
	return BroadcastReports(ctx, cfg, func(sendCtx context.Context, p Platform, msg OutgoingMessage) error {
		m.mu.RLock()
		adapter := m.adapters[p]
		m.mu.RUnlock()
		if adapter != nil {
			return adapter.Send(sendCtx, msg)
		}
		if p == PlatformQQ && cfg.QQ.Mode == defaultQQMode {
			return sendQQOneShot(sendCtx, cfg.QQ, msg)
		}
		ad, err := buildOutboundAdapter(cfg, p)
		if err != nil {
			return err
		}
		return ad.Send(sendCtx, msg)
	}, title, md)
}

func sendQQOneShot(ctx context.Context, cfg QQConfig, msg OutgoingMessage) error {
	ad := NewQQAdapter(cfg)
	conn, _, err := ad.dialer.DialContext(ctx, ad.cfg.WSURL, ad.authHeaders())
	if err != nil {
		return errors.New("无法连接 QQ OneBot WebSocket")
	}
	defer conn.Close()
	text := msg.Text
	if msg.Title != "" && text != "" {
		text = msg.Title + "\n\n" + text
	}
	action := "send_private_msg"
	params := map[string]any{"message": text, "user_id": parseIDAny(msg.ChatID)}
	if msg.ChatType == ChatGroup {
		action = "send_group_msg"
		params = map[string]any{"message": text, "group_id": parseIDAny(msg.ChatID)}
	}
	if err := conn.WriteJSON(onebotReq{Action: action, Params: params, Echo: "oneshot"}); err != nil {
		return err
	}
	deadline := time.Now().Add(5 * time.Second)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = conn.SetReadDeadline(deadline)
	for {
		var resp onebotResp
		if err := conn.ReadJSON(&resp); err != nil {
			return fmt.Errorf("等待 QQ 发送确认失败: %w", err)
		}
		if resp.Echo != "oneshot" {
			continue
		}
		if resp.Status != "ok" && resp.RetCode != 0 {
			return fmt.Errorf("QQ 发送失败（retcode %d）", resp.RetCode)
		}
		return nil
	}
}

// NotifyTask 在自动化任务进入终态时把结构化汇报推送给已绑定的机器人会话。
func (m *Manager) NotifyTask(task automation.Task) {
	if m == nil {
		return
	}
	cfg, err := m.Load()
	if err != nil || !cfg.Enabled || !cfg.HasReportTargets() {
		return
	}
	title, md := FormatTaskDigest(task)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = BroadcastReports(ctx, cfg, m.Send, title, md)
	}()
}

func (m *Manager) bindWithCode(code string, chat BoundChat) (bool, error) {
	cfg, err := m.Load()
	if err != nil {
		return false, err
	}
	if !cfg.ConsumePairingCode(code, time.Now().UTC()) {
		return false, nil
	}
	cfg.UpsertBinding(chat)
	if err := m.Save(cfg); err != nil {
		return false, err
	}
	return true, nil
}

func (m *Manager) removeBinding(platform Platform, chatID string) error {
	cfg, err := m.Load()
	if err != nil {
		return err
	}
	if !cfg.RemoveBinding(platform, chatID) {
		return nil
	}
	return m.Save(cfg)
}
