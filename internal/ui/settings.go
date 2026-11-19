package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"
)

// Settings 是设置面板的只读快照。
type Settings struct {
	Database      string
	Model         string
	Provider      string
	OAuth         string
	Browser       string
	Budget        string
	Schedules     string
	Notifications string
	Backup        string
	DataDeletion  string
}

// AuditEntry 是一条操作审计记录。
type AuditEntry struct {
	At        string
	Actor     string
	Operation string
	Target    string
	Outcome   string
}

// Approval 是一条待审记录。
// 审批必须绑定站点、对象、字段/动作与参数哈希，界面不能只展示标题。
type Approval struct {
	ID        string
	SiteID    int64
	Title     string
	Action    string
	Object    string
	Field     string
	Params    json.RawMessage
	Diff      ApprovalDiff
	IssuedBy  string
	ExpiresAt string
}

// ApprovalDiff 是审批要展示的精确差异。
type ApprovalDiff struct {
	Site      string
	Object    string
	Field     string
	Action    string
	ParamsOld map[string]any
	ParamsNew map[string]any
}

// DescribeApprovalDiff 生成审批 diff 的纯文本。
// 只描述结构化差异，不把任何模型文本当作批准依据。
func DescribeApprovalDiff(diff ApprovalDiff) string {
	var b strings.Builder
	fmt.Fprintf(&b, "站点：%s\n", orUnknown(diff.Site))
	fmt.Fprintf(&b, "对象：%s\n", orUnknown(diff.Object))
	fmt.Fprintf(&b, "字段：%s\n", orUnknown(diff.Field))
	fmt.Fprintf(&b, "动作：%s\n", orUnknown(diff.Action))
	fmt.Fprintf(&b, "参数：%s\n", describeParamDiff(diff.ParamsOld, diff.ParamsNew))
	return b.String()
}

// describeParamDiff 输出按字段排序的旧值→新值列表。
func describeParamDiff(old, new map[string]any) string {
	keys := make([]string, 0, len(old)+len(new))
	seen := map[string]bool{}
	for key := range old {
		if !seen[key] {
			keys = append(keys, key)
			seen[key] = true
		}
	}
	for key := range new {
		if !seen[key] {
			keys = append(keys, key)
			seen[key] = true
		}
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, fmt.Sprintf("%s: %s → %s", key, valueText(old, key), valueText(new, key)))
	}
	if len(parts) == 0 {
		return "无参数差异"
	}
	return strings.Join(parts, "；")
}

func valueText(values map[string]any, key string) string {
	value, ok := values[key]
	if !ok || value == nil {
		return "未设置"
	}
	return fmt.Sprint(value)
}

// renderApprovals 绘制审批面板；必须展示站点、对象、字段、动作与参数 diff。
func renderApprovals(c *ui.Context, s *Shell) {
	t := c.Theme()
	ui.Text(c, "审批").FontSize(17).Bold()
	if s.currentSite == nil {
		renderStatus(c, t, StatusDependencyMissing, "先选择站点")
		return
	}
	if s.dep.Approvals == nil {
		renderStatus(c, t, StatusDependencyMissing, "审批数据源未接入")
		return
	}
	view := s.View()
	switch view.ApprovalStatus {
	case StatusLoading:
		renderStatus(c, t, StatusLoading, "正在加载审批")
	case StatusError:
		renderStatus(c, t, StatusError, "审批加载失败："+view.Err)
		return
	case StatusEmpty, "":
		if len(view.Approvals) == 0 {
			renderStatus(c, t, StatusEmpty, "没有待审记录")
			return
		}
	}
	for _, approval := range view.Approvals {
		approval := approval
		ui.Column(c).FillWidth().Gap(4).Padding(10, 12).Radius(6).
			Background(t.Surface).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, approval.Title).Bold()
				ui.Badge(c, StatusLabel(StatusWaitingApproval)).TextColor(t.Warning)
				ui.Spacer(c)
				if ui.Button(c, "审阅").Clicked() {
					s.selectedApproval = approval.ID
					s.showDiff = true
				}
			})
			ui.Textf(c, "对象：%s · 字段：%s · 动作：%s",
				orUnknown(approval.Diff.Object), orUnknown(approval.Diff.Field),
				orUnknown(approval.Action)).TextColor(t.TextMuted)
			if approval.IssuedBy != "" {
				ui.Text(c, "发起人："+approval.IssuedBy).TextColor(t.TextMuted)
			}
			if s.showDiff && s.selectedApproval == approval.ID {
				renderApprovalDiff(c, t, s, approval)
			}
		})
	}
}

// renderApprovalDiff 展示精确差异，并给出批准/拒绝入口。
func renderApprovalDiff(c *ui.Context, t *ui.Theme, s *Shell, approval Approval) {
	diff := approval.Diff
	ui.Column(c).Gap(2).Padding(8, 10).Radius(6).
		Background(t.Background).Children(func() {
		ui.Text(c, "站点："+orUnknown(diff.Site))
		ui.Text(c, "对象："+orUnknown(diff.Object))
		ui.Text(c, "字段："+orUnknown(diff.Field))
		ui.Text(c, "动作："+orUnknown(diff.Action))
		ui.Text(c, "参数："+describeParamDiff(diff.ParamsOld, diff.ParamsNew))
	})
	ui.Row(c).Gap(8).Children(func() {
		if ui.PrimaryButton(c, "批准").Clicked() {
			if err := s.ResolveApproval(context.Background(), approval.ID, ApprovalApprove); err != nil {
				s.setError(err)
			}
		}
		if ui.Button(c, "拒绝").Clicked() {
			if err := s.ResolveApproval(context.Background(), approval.ID, ApprovalReject); err != nil {
				s.setError(err)
			}
		}
	})
}

// renderSettingsCenter 绘制设置与操作审计。
func renderSettingsCenter(c *ui.Context, s *Shell) {
	t := c.Theme()
	ui.Text(c, "设置 / 操作审计").FontSize(17).Bold()
	if s.dep.Settings == nil {
		renderStatus(c, t, StatusDependencyMissing, "设置数据源未接入")
	} else {
		settings, status, err := s.dep.Settings.LoadSettings(context.Background())
		status = normalizeStatus(status, err, 1)
		switch status {
		case StatusError:
			renderStatus(c, t, status, "设置加载失败："+errText(err))
		case StatusDependencyMissing:
			renderStatus(c, t, status, "设置依赖缺失")
		default:
			renderSettingsRows(c, t, settings)
		}
	}

	if s.dep.AuthLogin != nil {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if ui.PrimaryButton(c, "登录 Google").Clicked() {
				session, err := s.dep.AuthLogin.BeginLogin(context.Background())
				if err != nil {
					s.SetAuthState("登录启动失败", "", err.Error(), false)
				} else {
					s.SetAuthState("等待浏览器授权…", session.AuthURLText(), "", true)
					go func() {
						if err := session.Wait(context.Background()); err != nil {
							s.SetAuthState("登录失败", "", err.Error(), false)
						} else {
							s.SetAuthState("已登录；切换页面后刷新设置", "", "", false)
						}
					}()
				}
			}
			state := s.AuthStateView()
			if state.Busy {
				renderStatus(c, t, StatusLoading, state.Status)
			} else if state.Err != "" {
				renderStatus(c, t, StatusError, "登录失败："+state.Err)
			} else if state.Status != "" {
				renderStatus(c, t, StatusReady, state.Status)
			}
		})
		if state := s.AuthStateView(); state.Busy && state.URL != "" {
			ui.Text(c, "授权地址："+state.URL).TextColor(t.TextMuted)
		}
	}

	ui.Text(c, "操作审计").FontSize(13).Bold()
	if s.currentSite == nil {
		renderStatus(c, t, StatusDependencyMissing, "先选择站点")
		return
	}
	if s.dep.Audit == nil {
		renderStatus(c, t, StatusDependencyMissing, "审计数据源未接入")
		return
	}
	entries, status, err := s.dep.Audit.ListAudit(context.Background(), s.currentSite.Scope())
	status = normalizeStatus(status, err, len(entries))
	switch status {
	case StatusError:
		renderStatus(c, t, status, "审计加载失败："+errText(err))
		return
	case StatusEmpty:
		renderStatus(c, t, status, "暂无审计记录")
		return
	}
	for _, entry := range entries {
		ui.Textf(c, "%s · %s · %s · %s · %s",
			entry.At, entry.Actor, entry.Operation, entry.Target, entry.Outcome).
			TextColor(t.TextMuted)
	}
}

func renderSettingsRows(c *ui.Context, t *ui.Theme, settings Settings) {
	rows := []struct{ label, value string }{
		{"数据库", settings.Database},
		{"模型", settings.Model},
		{"提供方", settings.Provider},
		{"OAuth", settings.OAuth},
		{"浏览器运行时", settings.Browser},
		{"预算", settings.Budget},
		{"计划任务", settings.Schedules},
		{"通知", settings.Notifications},
		{"备份", settings.Backup},
		{"数据删除", settings.DataDeletion},
	}
	for _, row := range rows {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, row.label).Width(110).TextColor(t.TextMuted)
			ui.Text(c, orUnknown(row.value))
		})
	}
}
