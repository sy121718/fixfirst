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
	if s.currentSite == nil {
		emptyState(c, t, StatusDependencyMissing, "先选择站点",
			"审批按站点作用域绑定对象与字段。", func() {
				if ui.Button(c, "去站点工作区").Clicked() {
					s.NavTo(PanelSites)
				}
			})
		return
	}
	if s.dep.Approvals == nil {
		emptyState(c, t, StatusDependencyMissing, "审批数据源未接入",
			"写操作前必须在这里确认站点、对象、字段与参数差异；没有数据源时不会自动放行。", nil)
		return
	}
	view := s.View()
	switch view.ApprovalStatus {
	case StatusLoading:
		emptyState(c, t, StatusLoading, "正在加载审批", "读取当前站点的待审记录。", nil)
		return
	case StatusError:
		emptyState(c, t, StatusError, "审批加载失败", view.Err, nil)
		return
	case StatusEmpty, "":
		if len(view.Approvals) == 0 {
			emptyState(c, t, StatusEmpty, "没有待审记录",
				"所有写操作都需要在这里确认后才会执行。", nil)
			return
		}
	}
	for _, approval := range view.Approvals {
		approval := approval
		ui.Column(c).FillWidth().Gap(8).Padding(16).Radius(12).
			Background(cardColor(t)).Border(1, hairlineColor(t).Alpha(0.55)).
			Shadow(0, 1, 3, 0, cardShadow(t)).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, approval.Title).FontSize(14).FontWeight(600)
				tintedBadge(c, StatusLabel(StatusWaitingApproval), t.Warning)
				ui.Spacer(c)
				if ui.Button(c, "审阅").Clicked() {
					s.selectedApproval = approval.ID
					s.showDiff = true
				}
			})
			ui.Textf(c, "对象：%s · 字段：%s · 动作：%s",
				orUnknown(approval.Diff.Object), orUnknown(approval.Diff.Field),
				orUnknown(approval.Action)).FontSize(12).TextColor(t.TextMuted)
			if approval.IssuedBy != "" {
				ui.Text(c, "发起人："+approval.IssuedBy).FontSize(12).TextColor(t.TextMuted)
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
	ui.Column(c).Gap(3).Padding(12).Radius(8).
		Background(subtleColor(t)).Children(func() {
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

// renderSettingsCenter 绘制账号、运行环境、数据合规与操作审计。
func renderSettingsCenter(c *ui.Context, s *Shell) {
	t := c.Theme()
	var settings Settings
	if s.dep.Settings == nil {
		emptyState(c, t, StatusDependencyMissing, "设置来源未接入", "无法读取账号与运行环境状态。", nil)
	} else {
		loaded, status, err := s.dep.Settings.LoadSettings(context.Background())
		status = normalizeStatus(status, err, 1)
		switch status {
		case StatusError:
			emptyState(c, t, status, "设置读取失败", errText(err), nil)
		case StatusDependencyMissing:
			emptyState(c, t, status, "设置依赖缺失", "账号或运行环境尚未配置。", nil)
		default:
			settings = loaded
		}
	}

	sectionHeading(c, t, "账号", "Google Search Console 与 GA4 共用同一次授权")
	uiCard(c, t, func() {
		ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, "Google 账号").FontSize(12).TextColor(t.TextMuted)
				ui.Text(c, orUnknown(settings.OAuth)).FontSize(17).FontWeight(600)
			})
			if strings.Contains(settings.OAuth, "已登录") {
				tintedBadge(c, "已授权", t.Success)
			} else {
				tintedBadge(c, "未授权", t.Warning)
			}
		})
		if s.dep.AuthLogin != nil {
			state := s.AuthStateView()
			label := "登录 Google"
			if strings.Contains(settings.OAuth, "已登录") {
				label = "重新登录 Google"
			}
			ui.Row(c).Gap(8).Children(func() {
				if ui.PrimaryButton(c, label).Clicked() {
					s.beginLogin(c)
				}
				if state.Busy {
					ui.Button(c, "等待授权…").Disabled(true)
				}
			})
			s.renderLoginStatus(c, t)
		}
	})

	sectionHeading(c, t, "运行环境", "本机配置")
	uiCard(c, t, func() {
		ui.Grid(c).Columns(2).GapX(24).GapY(10).Children(func() {
			metaRow(c, t, "数据库", orUnknown(settings.Database), ui.Color{})
			metaRow(c, t, "浏览器", orUnknown(settings.Browser), ui.Color{})
			metaRow(c, t, "模型", orUnknown(settings.Model), ui.Color{})
			metaRow(c, t, "提供方", orUnknown(settings.Provider), ui.Color{})
			metaRow(c, t, "预算", orUnknown(settings.Budget), ui.Color{})
			metaRow(c, t, "计划任务", orUnknown(settings.Schedules), ui.Color{})
			metaRow(c, t, "通知", orUnknown(settings.Notifications), ui.Color{})
		})
	})

	sectionHeading(c, t, "数据与合规", "")
	uiCard(c, t, func() {
		metaRow(c, t, "备份", orUnknown(settings.Backup), ui.Color{})
		metaRow(c, t, "数据删除", orUnknown(settings.DataDeletion), ui.Color{})
	})

	sectionHeading(c, t, "操作审计", "按站点作用域")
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
	ui.Column(c).Gap(6).Children(func() {
		for _, entry := range entries {
			ui.Textf(c, "%s · %s · %s · %s · %s",
				entry.At, entry.Actor, entry.Operation, entry.Target, entry.Outcome).
				FontSize(12).TextColor(t.TextMuted)
		}
	})
}
