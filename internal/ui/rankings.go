package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/rank"
)

var rankCountries = []struct{ Code, Label string }{
	{"us", "美国"}, {"cn", "中国"}, {"gb", "英国"}, {"de", "德国"}, {"jp", "日本"},
}

var rankDevices = []struct{ Code, Label string }{{"mobile", "移动"}, {"desktop", "桌面"}}

// rankPairs 一次取该站所有关键词的最近两次检查；数据源不支持批量时回退到逐词查询。
func rankPairs(source RankSource, siteKey string, keywords []rank.Keyword) map[string][2]rank.Check {
	if bulk, ok := source.(RankPairsSource); ok {
		return bulk.RecentPairs(siteKey)
	}
	out := make(map[string][2]rank.Check, len(keywords))
	for _, kw := range keywords {
		latest, hasLatest := source.Latest(kw.ID)
		previous, hasPrevious := source.Previous(kw.ID)
		var pair [2]rank.Check
		if hasLatest {
			pair[0] = latest
		}
		if hasPrevious {
			pair[1] = previous
		}
		out[kw.ID] = pair
	}
	return out
}

// renderRankings 绘制独立关键词排名与历史变化。
func renderRankings(c *ui.Context, s *Shell) {
	t := c.Theme()
	if s.dep.Rankings == nil {
		emptyState(c, t, StatusDependencyMissing, "排名跟踪未接入",
			"需要使用 DataForSEO SERP 读取独立关键词排名。", nil)
		return
	}
	if s.currentSite == nil {
		emptyState(c, t, StatusDependencyMissing, "先选择一个站点",
			"排名按站点保存关键词与历史。", func() {
				if ui.Button(c, "去站点组合").Clicked() {
					s.NavTo(PanelSites)
				}
			})
		return
	}
	// 取数与统计都在后台快照里完成，render 路径零查询、零排序。
	s.refreshRankings(c)
	snap, loadState, errText := s.rankingsSnap.peek()
	// 快照作用域一变（切站时 snapshotRefresh 会清空旧值，siteKey 随之归零），
	// 就把页码复位：新站点从第一页开始，不沿用上一站翻到的页码。
	if snap.siteKey != s.currentSite.Key {
		s.rankPage.Reset()
	}
	switch loadState {
	case StatusLoading:
		// 明确画加载态：绝不把"还没读到"伪装成"没有关键词"。
		emptyState(c, t, StatusLoading, "正在读取关键词",
			"后台读取完成后自动更新，位置与费用仍保存在本机。", nil)
		return
	case StatusError:
		emptyState(c, t, StatusError, "关键词列表加载失败", errText, func() {
			if ui.Button(c, "重试").Clicked() {
				s.rankingsSnap.invalidate()
			}
		})
		return
	}
	keywords, pairs := snap.keywords, snap.pairs
	tracked, top10, improved, missing := snap.tracked, snap.top10, snap.improved, snap.missing
	ui.Text(c, "这是本地扩展能力：独立关键词 SERP 排名。冻结契约中的“排名”仍指 Google Search Console 平均位置。").
		FontSize(10).TextColor(t.TextMuted)
	ui.Grid(c).Columns(gridColumns(c, 4)).Gap(12).Children(func() {
		automationStat(c, t, "跟踪关键词", tracked, t.Accent)
		automationStat(c, t, "前 10 名", top10, t.Success)
		automationStat(c, t, "有提升", improved, t.Accent)
		automationStat(c, t, "未上榜", missing, t.Warning)
	})

	site := *s.currentSite
	status := s.rankSnapshot(site.Key)
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
		sectionHeading(c, t, "关键词列表", fmt.Sprintf("%d 个", len(keywords)))
		if status.running {
			tintedBadge(c, "检查中", t.Accent)
		}
		ui.Spacer(c)
		if primaryButton(c, "新增关键词").Clicked() {
			s.rankPhrase, s.rankNotice = "", ""
			s.rankCountry, s.rankDevice = 0, 0
			s.openAction(rankKeywordAction)
		}
		if ui.Button(c, "付费检查排名").Disabled(status.running || len(keywords) == 0).Clicked() {
			s.rankConfirmCost, s.rankCheckSubmitted = false, false
			s.openAction(rankCheckAction)
		}
	})
	if status.notice != "" {
		color := t.TextMuted
		if status.failed {
			color = t.Danger
		}
		ui.Text(c, status.notice).FontSize(12).TextColor(color)
	}
	if len(keywords) == 0 {
		emptyState(c, t, StatusEmpty, "还没有跟踪关键词",
			"添加关键词后手动检查，位置与费用会保存在本机。", nil)
	} else {
		renderRankTable(c, s, t, keywords, pairs)
	}
	renderRankKeywordAction(c, s, t, site)
	renderRankCheckAction(c, s, t, site, len(keywords), status)
}

const (
	rankKeywordAction = "rank-keyword-add"
	rankCheckAction   = "rank-paid-check"
)

// renderRankKeywordAction 仅在显式保存时添加关键词；错误与重复都保留草稿。
func renderRankKeywordAction(c *ui.Context, s *Shell, t *ui.Theme, site Site) {
	dirty := s.rankPhrase != "" || s.rankCountry != 0 || s.rankDevice != 0
	s.renderAction(c, actionSpec{ID: rankKeywordAction, Title: "新增关键词", Dirty: dirty}, func() {
		ui.Textf(c, "站点：%s。同一市场和设备组合只保留一条。", site.Label).TextColor(t.TextMuted)
		formField(c, t, "关键词", func() {
			ui.TextInput(c, &s.rankPhrase).FillWidth().Placeholder("输入关键词…").Label("关键词")
		})
		formField(c, t, "国家/地区", func() {
			labels := make([]string, 0, len(rankCountries))
			for _, country := range rankCountries {
				labels = append(labels, country.Label)
			}
			segmented(c, &s.rankCountry, labels...).Label("国家/地区")
		})
		formField(c, t, "设备", func() {
			segmented(c, &s.rankDevice, rankDevices[0].Label, rankDevices[1].Label).Label("设备")
		})
		if s.rankNotice != "" {
			ui.Text(c, s.rankNotice).TextColor(t.Danger)
		}
	}, func() {
		if primaryButton(c, "保存关键词").Clicked() {
			phrase := strings.TrimSpace(s.rankPhrase)
			if phrase == "" {
				s.rankNotice = "关键词不能为空"
				return
			}
			created, err := s.dep.Rankings.AddKeyword(site, phrase, rankCountries[s.rankCountry].Code, rankDevices[s.rankDevice].Code)
			switch {
			case err != nil:
				s.rankNotice = "添加失败：" + err.Error()
			case !created:
				s.rankNotice = "关键词已存在"
			default:
				s.closeAction()
				// 新增成功：作废快照，下一帧后台重载，新关键词立刻出现在列表里。
				s.rankingsSnap.invalidate()
			}
		}
	})
}

// renderRankCheckAction 把本次费用、授权和提交放在一起，绝不沿用上次授权。
func renderRankCheckAction(c *ui.Context, s *Shell, t *ui.Theme, site Site, count int, status rankCheckStatus) {
	if !s.actionOpen(rankCheckAction) {
		s.rankConfirmCost = false
		return
	}
	if s.rankCheckSubmitted && !status.running && !status.failed {
		s.closeAction()
		return
	}
	spec := actionSpec{ID: rankCheckAction, Title: "确认付费排名检查"}
	if status.running {
		spec.CloseLabel = "关闭"
	}
	s.renderAction(c, spec, func() {
		ui.Textf(c, "站点：%s（%s）", site.Label, site.Key)
		ui.Textf(c, "本次检查 %d 个关键词，约 $0.02/关键词，预计 $%.2f USD。", count, float64(count)*0.02)
		ui.Text(c, "每批最多 5 个关键词，按实际 DataForSEO SERP 调用计费；这不是 GSC 平均位置。").TextColor(t.TextMuted)
		if status.running {
			ui.Text(c, "正在检查；关闭窗口不会停止已发起的检查。").TextColor(t.TextMuted)
		} else {
			ui.Checkbox(c, &s.rankConfirmCost, "我确认本次检查会产生 DataForSEO 费用")
			if s.rankCheckSubmitted && status.failed {
				ui.Text(c, status.notice+"。重试会发起新的付费请求。").TextColor(t.Danger)
			}
		}
	}, func() {
		if primaryButton(c, "确认付费并检查").Disabled(status.running || count == 0 || !s.rankConfirmCost).Clicked() {
			s.startRankCheck(c)
		}
	})
}

func renderRankTable(c *ui.Context, s *Shell, t *ui.Theme, keywords []rank.Keyword, pairs map[string][2]rank.Check) {
	// 分页状态由表格自己同步：总数变化（新增/删除关键词后快照重载）时 SetTotal
	// 会把越界页码夹回合法范围，因此不会出现空表 + 页码停在旧值。
	if s.rankPage.name == "" {
		s.rankPage.name = "关键词列表"
	}
	s.rankPage.SetTotal(len(keywords))
	start, end := s.rankPage.Window()
	ui.Column(c).FillWidth().Clip().Radius(12).Background(cardColor(t)).
		Border(1, hairlineColor(t).Alpha(0.55)).Children(func() {
		ui.Row(c).FillWidth().Padding(8, 12).Gap(10).Background(subtleColor(t)).Children(func() {
			for i, title := range []string{"关键词", "市场", "最新", "上次", "变化", "检查时间", ""} {
				grow := float32(1)
				if i == 0 {
					grow = 2.2
				}
				ui.Text(c, title).FontSize(11).FontWeight(600).TextColor(t.TextMuted).
					Grow(grow).MinWidth(0)
			}
		})
		for _, kw := range keywords[start:end] {
			kw := kw
			latest, hasLatest := pairs[kw.ID][0], !pairs[kw.ID][0].At.IsZero()
			previous, hasPrevious := pairs[kw.ID][1], !pairs[kw.ID][1].At.IsZero()
			ui.Divider(c)
			ui.Row(c).FillWidth().Padding(8, 12).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Grow(2.2).MinWidth(0).Gap(1).Children(func() {
					ui.Text(c, kw.Phrase).FontSize(12).FontWeight(500).SingleLine()
					ui.Text(c, kw.Domain).FontSize(9).TextColor(t.TextMuted).SingleLine()
				})
				ui.Text(c, rankCountryLabel(kw.Country)+" · "+rankDeviceLabel(kw.Device)).
					FontSize(11).TextColor(t.TextMuted).Grow(1).MinWidth(0)
				ui.Text(c, rankPositionText(latest, hasLatest)).FontSize(12).
					TextColor(rankPositionColor(t, latest, hasLatest)).Grow(1).MinWidth(0)
				ui.Text(c, rankPositionText(previous, hasPrevious)).FontSize(11).
					TextColor(t.TextMuted).Grow(1).MinWidth(0)
				change, color := rankChange(t, latest, hasLatest, previous, hasPrevious)
				ui.Text(c, change).FontSize(11).TextColor(color).Grow(1).MinWidth(0)
				checked := "—"
				if hasLatest {
					checked = latest.At.Local().Format("01-02 15:04")
				}
				ui.Text(c, checked).FontSize(10).TextColor(t.TextMuted).Grow(1).MinWidth(0)
				if ui.Button(c, "删除").Padding(2, 8).Radius(6).Clicked() {
					s.dep.Rankings.RemoveKeyword(kw.ID)
					// 删除后立刻失效：统计数（跟踪/未上榜）要跟着重算。
					s.rankingsSnap.invalidate()
				}
			})
		}
		// 翻页条挂在表格底部；只有发生翻页时才请求重绘，其余帧不产生额外渲染。
		if _, pages := s.rankPage.PageInfo(); pages > 1 {
			ui.Divider(c)
			ui.Column(c).FillWidth().Padding(6, 12).Children(func() {
				if renderPager(c, t, &s.rankPage) {
					c.Invalidate()
				}
			})
		}
	})
}

func rankCountryLabel(code string) string {
	for _, item := range rankCountries {
		if item.Code == code {
			return item.Label
		}
	}
	return code
}

func rankDeviceLabel(code string) string {
	for _, item := range rankDevices {
		if item.Code == code {
			return item.Label
		}
	}
	return code
}

func rankPositionText(check rank.Check, ok bool) string {
	if !ok || !check.Found || check.Position <= 0 {
		if ok {
			return "未上榜"
		}
		return "—"
	}
	return fmt.Sprintf("%d", check.Position)
}

func rankPositionColor(t *ui.Theme, check rank.Check, ok bool) ui.Color {
	if !ok || !check.Found {
		return t.TextMuted
	}
	if check.Position <= 10 {
		return t.Success
	}
	return t.Text
}

func rankChange(t *ui.Theme, latest rank.Check, hasLatest bool, previous rank.Check, hasPrevious bool) (string, ui.Color) {
	if !hasLatest {
		return "—", t.TextMuted
	}
	if !latest.Found {
		if hasPrevious && previous.Found {
			return "掉出榜单", t.Danger
		}
		return "—", t.TextMuted
	}
	if !hasPrevious || !previous.Found {
		return "新上榜", t.Success
	}
	delta := previous.Position - latest.Position
	switch {
	case delta > 0:
		return fmt.Sprintf("↑ %d", delta), t.Success
	case delta < 0:
		return fmt.Sprintf("↓ %d", -delta), t.Danger
	default:
		return "持平", t.TextMuted
	}
}

func (s *Shell) rankSnapshot(siteKey string) rankCheckStatus {
	s.rankMu.Lock()
	defer s.rankMu.Unlock()
	return s.rankChecks[siteKey]
}

// startRankCheck 消费一次明确授权；后台只更新发起站点，不读取当前界面或关闭别的弹窗。
func (s *Shell) startRankCheck(c *ui.Context) {
	if !s.rankConfirmCost || s.currentSite == nil || !s.actionOpen(rankCheckAction) {
		return
	}
	siteKey := s.currentSite.Key
	s.rankMu.Lock()
	if s.rankChecks[siteKey].running {
		s.rankMu.Unlock()
		return
	}
	if s.rankChecks == nil {
		s.rankChecks = make(map[string]rankCheckStatus)
	}
	s.rankChecks[siteKey] = rankCheckStatus{running: true}
	s.rankMu.Unlock()
	s.rankConfirmCost, s.rankCheckSubmitted = false, true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		checks, cost, err := s.dep.Rankings.CheckSite(ctx, siteKey)
		result := rankCheckStatus{}
		switch {
		case err != nil:
			result.failed, result.notice = true, "检查失败："+err.Error()
		case cost != "":
			result.notice = fmt.Sprintf("已检查 %d 个关键词，费用 %s USD", len(checks), cost)
		default:
			result.notice = fmt.Sprintf("已检查 %d 个关键词", len(checks))
		}
		s.rankMu.Lock()
		s.rankChecks[siteKey] = result
		s.rankMu.Unlock()
		// 付费检查结束后位置与历史都变了：作废排名快照，下一帧后台重载。
		s.rankingsSnap.invalidate()
		c.Invalidate()
	}()
}
