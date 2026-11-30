package ui

import (
	"context"
	"fmt"
	"sync"
	"time"

	"mygo-seo/internal/automation"
	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/notify"
)

// NotificationSource 读写通知配置并发送测试/任务通知。
type NotificationSource interface {
	Load() (notify.Config, error)
	Save(cfg notify.Config) error
	SendTest(ctx context.Context, cfg notify.Config) error
	SendMessage(ctx context.Context, msg notify.Message) error
	NotifyTask(task automation.Task)
	LastStatus() (time.Time, string)
}

// LiveNotifications 使用本机 notifications.json 发送外部通知。
type LiveNotifications struct {
	mu      sync.Mutex
	path    string
	lastAt  time.Time
	lastErr string
}

// NewLiveNotifications 创建通知来源。
func NewLiveNotifications() *LiveNotifications { return &LiveNotifications{} }

func (l *LiveNotifications) configPath() (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.path != "" {
		return l.path, nil
	}
	storeCfg, err := localcfg.Open()
	if err != nil {
		return "", err
	}
	l.path = storeCfg.Path("notifications.json")
	return l.path, nil
}

// Load 读取通知配置。
func (l *LiveNotifications) Load() (notify.Config, error) {
	path, err := l.configPath()
	if err != nil {
		return notify.Config{}, err
	}
	return notify.Load(path)
}

// Save 保存通知配置。
func (l *LiveNotifications) Save(cfg notify.Config) error {
	path, err := l.configPath()
	if err != nil {
		return err
	}
	return notify.Save(path, cfg)
}

// SendTest 发送一条测试通知。
func (l *LiveNotifications) SendTest(ctx context.Context, cfg notify.Config) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	if !hasChannel(cfg) {
		return fmt.Errorf("至少启用一个通知渠道")
	}
	err := notify.NewClient(cfg).Send(ctx, notify.Message{
		Title: "FixFirst 测试通知",
		Body:  "如果你看到这条消息，Webhook/Telegram/邮件通道已可用。",
		At:    time.Now(),
	})
	l.record(err)
	return err
}

// SendMessage 使用已保存的配置发送一条自定义消息。
func (l *LiveNotifications) SendMessage(ctx context.Context, msg notify.Message) error {
	cfg, err := l.Load()
	if err != nil {
		return err
	}
	if !cfg.Enabled || !hasChannel(cfg) {
		return fmt.Errorf("外部通知未启用或没有可用渠道")
	}
	err = notify.NewClient(cfg).Send(ctx, msg)
	l.record(err)
	return err
}

// NotifyTask 在任务终态发送通知；失败只记录在状态中，不影响任务。
func (l *LiveNotifications) NotifyTask(task automation.Task) {
	cfg, err := l.Load()
	if err != nil || !cfg.Enabled || !hasChannel(cfg) {
		return
	}
	title := "FixFirst · 任务完成"
	if task.Status == automation.StatusFailed {
		title = "FixFirst · 任务失败"
	}
	status := string(task.Status)
	if task.Result != nil {
		status += " · 报告：" + task.Result.Status
	}
	body := fmt.Sprintf("站点：%s\n工作流：%s\n状态：%s\n时间：%s",
		task.SiteLabel, task.WorkflowTitle, status, task.UpdatedAt.Local().Format("2006-01-02 15:04"))
	if task.Error != "" {
		body += "\n错误：" + task.Error
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		l.record(notify.NewClient(cfg).Send(ctx, notify.Message{
			Title: title, Body: body, Site: task.SiteLabel, Status: status, At: task.UpdatedAt,
		}))
	}()
}

// LastStatus 返回最近一次通知结果。
func (l *LiveNotifications) LastStatus() (time.Time, string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.lastAt, l.lastErr
}

func (l *LiveNotifications) record(err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lastAt = time.Now()
	if err != nil {
		l.lastErr = err.Error()
	} else {
		l.lastErr = ""
	}
}

func hasChannel(cfg notify.Config) bool {
	return cfg.WebhookURL != "" || (cfg.TelegramToken != "" && cfg.TelegramChatID != "") || cfg.Email.Enabled
}
