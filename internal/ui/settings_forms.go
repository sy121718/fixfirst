package ui

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/aicfg"
	"mygo-seo/internal/notify"
)

// settingsForms 持有设置草稿和操作结果；分区摘要始终使用已保存的配置。
type settingsForms struct {
	aiDraft       aicfg.Config
	notifyDraft   notify.Config
	aiCheck       settingsCheck
	notifyCheck   settingsCheck
	ga4BindFailed bool
}

// settingsCheck 的状态只由界面线程更新；关闭抽屉不丢失已经发出的测试结果。
type settingsCheck struct {
	pending <-chan string
	result  string
}

func (check *settingsCheck) start(c *ui.Context, timeout time.Duration, run func(context.Context) string) {
	if check.pending != nil {
		return
	}
	done := make(chan string, 1)
	check.pending, check.result = done, ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		done <- run(ctx)
		c.Invalidate()
	}()
}

func (check *settingsCheck) busy() bool {
	select {
	case check.result = <-check.pending:
		check.pending = nil
	default:
	}
	return check.pending != nil
}

// settingsInput 既保留可访问名称也绘制可见标签；密钥使用密码框。
func settingsInput(c *ui.Context, t *ui.Theme, label string, value *string, hint string, secret bool) {
	formField(c, t, label, func() {
		input := ui.TextInput(c.Key(label), value).FillWidth().MinWidth(0).Label(label).Placeholder(hint)
		if secret {
			input.Password()
		}
	})
}

func settingsNote(c *ui.Context, text string, color ui.Color) {
	if text != "" {
		ui.Text(c, text).FontSize(12).TextColor(color)
	}
}

// settingsReadFailure 不允许以空表单覆盖未能读取的已有配置。
func settingsReadFailure(c *ui.Context, t *ui.Theme, message string, retry func() bool) {
	uiCard(c, t, func() {
		settingsNote(c, message, t.Warning)
		if ui.Button(c, "重试读取").Clicked() {
			retry()
		}
	})
}
