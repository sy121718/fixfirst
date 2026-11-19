package ui

import (
	"context"
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"mygo-seo/internal/rank"
)

var rankCountries = []struct{ Code, Label string }{
	{"us", "美国"}, {"cn", "中国"}, {"gb", "英国"}, {"de", "德国"}, {"jp", "日本"},
}

var rankDevices = []struct{ Code, Label string }{{"mobile", "移动"}, {"desktop", "桌面"}}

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
	keywords := s.dep.Rankings.ListKeywords(s.currentSite.Key)
	tracked, top10, improved, missing := 0, 0, 0, 0
	for _, kw := range keywords {
		tracked++
		latest, hasLatest := s.dep.Rankings.Latest(kw.ID)
		if !hasLatest || !latest.Found {
			missing++
			continue
		}
		if latest.Position <= 10 && latest.Position > 0 {
			top10++
		}
		if previous, hasPrevious := s.dep.Rankings.Previous(kw.ID); !hasPrevious || !previous.Found ||
			latest.Position < previous.Position {
			improved++
		}
	}
	ui.Text(c, "这是本地扩展能力：独立关键词 SERP 排名。冻结契约中的“排名”仍指 Google Search Console 平均位置。").
		FontSize(10).TextColor(t.TextMuted)
	ui.Grid(c).Columns(gridColumns(c, 4)).Gap(12).Children(func() {
		automationStat(c, t, "跟踪关键词", tracked, t.Accent)
		automationStat(c, t, "前 10 名", top10, t.Success)
		automationStat(c, t, "有提升", improved, t.Accent)
		automationStat(c, t, "未上榜", missing, t.Warning)
	})

	uiCard(c, t, func() {
		sectionHeading(c, t, "添加关键词", "每个站点、市场与设备组合只保留一条")
		ui.Row(c).AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
			ui.TextInput(c, &s.rankPhrase).Placeholder("输入关键词…").Label("关键词").Grow(1)
			countryLabels := make([]string, 0, len(rankCountries))
			for _, item := range rankCountries {
				countryLabels = append(countryLabels, item.Label)
			}
			if s.rankCountry < 0 || s.rankCountry >= len(countryLabels) {
				s.rankCountry = 0
			}
			selected := countryLabels[s.rankCountry]
			if ui.Select(c, &selected, countryLabels).Width(100).Label("国家/地区").Changed() {
				for i, item := range rankCountries {
					if item.Label == selected {
						s.rankCountry = i
					}
				}
			}
			if ui.Segmented(c, &s.rankDevice, "移动", "桌面").Label("设备").Changed() {
				// 直接写入 s.rankDevice。
			}
			if ui.PrimaryButton(c, "添加").Clicked() {
				phrase := s.rankPhrase
				if phrase == "" {
					s.setRankNotice("关键词不能为空")
				} else {
					country := rankCountries[s.rankCountry].Code
					device := rankDevices[s.rankDevice].Code
					created, err := s.dep.Rankings.AddKeyword(*s.currentSite, phrase, country, device)
					if err != nil {
						s.setRankNotice("添加失败：" + err.Error())
					} else if !created {
						s.setRankNotice("关键词已存在")
					} else {
						s.setRankNotice("关键词已添加")
						s.rankPhrase = ""
					}
				}
			}
		})
	})
	rankOutput, rankRunning := s.rankSnapshot()
	uiCard(c, t, func() {
		sectionHeading(c, t, "SERP 排名检查", "DataForSEO 自然搜索；按调用计费")
		ui.Text(c, "一次检查最多 5 个关键词一批，按实际 SERP 调用计费（约 $0.02/关键词）。这不是 GSC 平均位置。").
			FontSize(11).TextColor(t.TextMuted)
		ui.Row(c).AlignItems(ui.Center).Gap(10).Wrap().Children(func() {
			ui.Checkbox(c, &s.rankConfirmCost, "我确认本次检查会产生 DataForSEO 费用")
			ui.Spacer(c)
			check := ui.PrimaryButton(c, "检查全部排名").
				Disabled(rankRunning || len(keywords) == 0 || !s.rankConfirmCost)
			if check.Clicked() {
				s.startRankCheck(c)
			}
			if rankRunning {
				tintedBadge(c, "检查中", t.Accent)
			}
		})
		if rankOutput != "" {
			ui.Text(c, rankOutput).FontSize(11).TextColor(t.TextMuted)
		}
	})
	if len(keywords) == 0 {
		emptyState(c, t, StatusEmpty, "还没有跟踪关键词",
			"添加关键词后手动检查，位置与费用会保存在本机。", nil)
		return
	}
	renderRankTable(c, s, t, keywords)
}

func renderRankTable(c *ui.Context, s *Shell, t *ui.Theme, keywords []rank.Keyword) {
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
		for _, kw := range keywords {
			kw := kw
			latest, hasLatest := s.dep.Rankings.Latest(kw.ID)
			previous, hasPrevious := s.dep.Rankings.Previous(kw.ID)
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

func (s *Shell) setRankNotice(text string) {
	s.rankMu.Lock()
	s.rankNotice = text
	s.rankMu.Unlock()
}

func (s *Shell) rankSnapshot() (string, bool) {
	s.rankMu.Lock()
	defer s.rankMu.Unlock()
	return s.rankNotice, s.rankRunning
}

func (s *Shell) startRankCheck(c *ui.Context) {
	if s.currentSite == nil {
		return
	}
	s.rankMu.Lock()
	if s.rankRunning {
		s.rankMu.Unlock()
		return
	}
	s.rankToken++
	token := s.rankToken
	s.rankRunning = true
	s.rankNotice = ""
	s.rankMu.Unlock()
	siteKey := s.currentSite.Key
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		checks, cost, err := s.dep.Rankings.CheckSite(ctx, siteKey)
		s.rankMu.Lock()
		if token == s.rankToken {
			s.rankRunning = false
			if err != nil {
				s.rankNotice = "检查失败：" + err.Error()
			} else if cost != "" {
				s.rankNotice = fmt.Sprintf("已检查 %d 个关键词，费用 %s USD", len(checks), cost)
			} else {
				s.rankNotice = fmt.Sprintf("已检查 %d 个关键词", len(checks))
			}
		}
		s.rankMu.Unlock()
		c.Invalidate()
	}()
}
