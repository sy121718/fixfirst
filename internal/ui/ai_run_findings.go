package ui

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"mygo-seo/internal/seoteam"
)

type aiFindingFilter struct{ query, class, issue, priority, state string }
type aiFindingRow struct {
	run                    seoteam.Run
	f                      seoteam.Finding
	refs                   []seoteam.Evidence
	sources                []string
	class, issue, priority string
}

func aiKind(kind string) string {
	switch kind {
	case "fact":
		return "观测事实"
	case "hypothesis":
		return "模型假设"
	case "recommendation":
		return "行动建议"
	default:
		return "待核实"
	}
}

func aiPoint(point string) string {
	labels := map[string]string{"observed": "已观测指标", "check_trend": "搜索趋势", "check_coverage": "检查覆盖范围", "check_engagement": "互动表现", "check_followup": "检查跟进", "insufficient": "证据不足"}
	if label := labels[point]; label != "" {
		return label
	}
	return "未分类"
}

func aiPriority(priority string) string {
	switch priority {
	case "high":
		return "高"
	case "medium":
		return "中"
	case "low":
		return "低"
	default:
		return "未评定"
	}
}

func aiFindingState(state string) string {
	switch state {
	case "open":
		return "待处理"
	case "accepted":
		return "已处理"
	case "dismissed":
		return "已忽略"
	default:
		return "未记录"
	}
}

func aiFindingRows(d *seoteam.Detail) []aiFindingRow {
	outputs := map[string]aiItem{}
	verdicts := map[string]string{}
	for _, e := range d.Events {
		for _, item := range aiOutput(e) {
			if item.Decision != "" {
				verdicts[item.ID] = item.Decision
			} else {
				outputs[item.ID] = item
			}
		}
	}
	rows := make([]aiFindingRow, 0, len(d.Findings))
	for _, f := range d.Findings {
		row := aiFindingRow{run: d.Run, f: f, class: aiKind(f.Kind), issue: aiPoint(outputs[f.ID].Point), priority: aiPriority(outputs[f.ID].Priority)}
		if outputs[f.ID].Point == "insufficient" || len(f.EvidenceIDs) == 0 || (d.Run.MaxCalls > 1 && verdicts[f.ID] != "accept") {
			row.class = "待核实"
		}
		for _, id := range f.EvidenceIDs {
			for _, e := range d.Evidence {
				if e.Scope == d.Run.Scope && e.ID == id {
					row.refs = append(row.refs, e)
					break
				}
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// 目标只在离线回放时解析，不进入模型输入。整站体检的入口不是某条发现的受影响页面。
func aiFindingSources(ctx context.Context, open func() (*sql.DB, error), rows []aiFindingRow) {
	if open == nil || len(rows) == 0 {
		return
	}
	db, err := open()
	if err != nil || db == nil {
		return
	}
	type key struct {
		scope seoteam.Scope
		id    string
	}
	cache := map[key]string{}
	for i := range rows {
		for _, e := range rows[i].refs {
			if ctx.Err() != nil {
				return
			}
			k := key{e.Scope, e.Target}
			label, seen := cache[k]
			if !seen {
				switch {
				case e.Target == e.Scope.SiteKey:
					label = "本站汇总"
				case strings.HasPrefix(e.Target, "ref-"):
					var kind, target, page string
					err := db.QueryRowContext(ctx, `SELECT l.kind,l.target,COALESCE(r.target,'') FROM site_ai_locators l
					 LEFT JOIN site_history_runs r ON l.kind='audit' AND r.kind='audit-page' AND r.workspace_id=l.workspace_id AND r.site_key=l.site_key AND r.id=l.target
					 WHERE l.workspace_id=? AND l.site_key=? AND l.id=?`, e.Scope.WorkspaceID, e.Scope.SiteKey, e.Target).Scan(&kind, &target, &page)
					if err == nil {
						label = aiTargetLabel(kind, target)
						if page != "" {
							label += " · " + page
						}
					}
				case e.Kind == "audit" && e.Target != "":
					label = aiTargetLabel("audit", e.Target)
				}
				cache[k] = label
			}
			if label != "" && !slices.Contains(rows[i].sources, label) {
				rows[i].sources = append(rows[i].sources, label)
			}
		}
	}
}

func (s *Shell) renderAIFindings(c *ui.Context, rows []aiFindingRow, global bool) {
	p := &s.aiWork.aiWorkspacePage
	if len(rows) == 0 {
		aiNote(c, "这个范围没有已保存的 SEO 发现。没有证据不代表没有问题。")
		return
	}
	aiNote(c, "观测事实、模型假设和仍待核实的事项分别标注。处理状态只记录人工跟进，不等于验证通过。")
	filter := &p.find
	if ui.TextInput(c, &filter.query).Label("查找发现").Placeholder("查找 URL、来源、发现或运行编号").FillWidth().Changed() {
		p.page = 0
	}
	ui.Row(c).FillWidth().Wrap().Gap(6).Children(func() {
		pick := func(label string, selected *string, values []string) {
			all := "全部" + label
			opts := append([]string{all}, values...)
			v := *selected
			if v == "" {
				v = all
			}
			if ui.Select(c, &v, opts).Width(132).Label("筛选" + label).Changed() {
				if v == all {
					v = ""
				}
				*selected = v
				p.page = 0
			}
		}
		pick("发现分类", &filter.class, []string{"观测事实", "模型假设", "待核实", "行动建议"})
		pick("处理状态", &filter.state, []string{"待处理", "已处理", "已忽略"})
		var issues, priorities []string
		for _, row := range rows {
			if !slices.Contains(issues, row.issue) {
				issues = append(issues, row.issue)
			}
			if !slices.Contains(priorities, row.priority) {
				priorities = append(priorities, row.priority)
			}
		}
		pick("问题类型", &filter.issue, issues)
		pick("优先级", &filter.priority, priorities)
	})
	q := strings.ToLower(strings.TrimSpace(filter.query))
	var matches []aiFindingRow
	for _, row := range rows {
		if _, ok := s.aiSite(row.run.Scope); !ok {
			continue
		}
		if filter.class != "" && row.class != filter.class || filter.state != "" && aiFindingState(row.f.State) != filter.state || filter.issue != "" && row.issue != filter.issue || filter.priority != "" && row.priority != filter.priority {
			continue
		}
		text := row.run.ID + " " + row.f.ID + " " + row.f.Title + " " + row.f.Summary + " " + row.run.Scope.SiteKey + " " + strings.Join(row.sources, " ")
		for _, e := range row.refs {
			text += " " + e.Target + " " + e.Kind
		}
		if strings.Contains(strings.ToLower(text), q) {
			matches = append(matches, row)
		}
	}
	if len(matches) == 0 {
		aiNote(c, "没有符合这些筛选条件的发现。")
		return
	}
	start, end := s.aiPagination(c, len(matches))
	uiCard(c, c.Theme(), func() {
		for _, row := range matches[start:end] {
			f := row.f
			ui.Text(c, row.class+" · "+f.Title).FillWidth().FontWeight(600)
			aiNote(c, f.Summary)
			aiNote(c, aiFindingState(f.State)+" · "+row.issue+" · 模型建议优先级："+row.priority)
			for _, source := range row.sources {
				aiNote(c, "来源："+source)
			}
			aiNote(c, aiRole(f.Role)+" · "+row.run.Scope.SiteKey+" · "+row.run.ID+" / "+f.ID)
			if global {
				if ui.Button(c, "打开对应运行").Label("打开来源运行 " + row.run.ID + " " + f.ID).Clicked() {
					s.openAIRun(row.run)
					p.tab, p.find = "SEO 发现", aiFindingFilter{query: f.ID}
				}
			} else {
				for _, e := range row.refs {
					s.renderAIRef(c, &seoteam.Detail{Run: row.run, Evidence: row.refs}, e.ID, "发现 "+f.ID)
				}
				ui.Row(c).FillWidth().Wrap().Gap(6).Children(func() {
					for _, op := range []struct{ id, label string }{{"open", "重新待处理"}, {"accepted", "标记已处理"}, {"dismissed", "忽略发现"}} {
						if f.State != op.id && ui.Button(c, op.label).Label(op.label+" "+f.ID).Clicked() {
							s.setAIFinding(row, op.id)
						}
					}
				})
			}
			ui.Divider(c)
		}
	})
}

func (s *Shell) setAIFinding(row aiFindingRow, state string) {
	p := &s.aiWork.aiWorkspacePage
	if _, ok := s.aiSite(row.run.Scope); !ok || p.view != "run" || p.scope != row.run.Scope || p.runID != row.run.ID {
		return
	}
	store, err := s.teamRecords()
	if err == nil && store != nil {
		ctx, done := context.WithTimeout(context.Background(), 2*time.Second)
		defer done()
		err = store.SetFindingState(ctx, row.run.Scope, row.run.ID, row.f.ID, state)
	} else if err == nil {
		p.notice = "本机运行记录库未接入。"
		return
	}
	if err != nil {
		p.notice = "更新本机跟进状态失败：" + err.Error()
		return
	}
	p.notice = "已更新人工跟进状态，原报告与复核结果未改变。"
	s.resetAIRead()
}
