package seoteam

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func singleRequest() Request {
	r := teamRequest()
	r.Engine, r.Technical, r.Reviewer, r.MaxCalls = EngineSingle, "", "", 1
	return r
}

func TestValidateQuestionMatchesEngineBoundary(t *testing.T) {
	for _, tc := range []struct {
		name, question string
		valid          bool
	}{
		{"留空使用模板", "", true}, {"正常业务问题", "最近 28 天，哪些变化应先核实？", true},
		{"刚好512字节", strings.Repeat("问", 170) + "ab", true}, {"超过512字节", strings.Repeat("问", 171), false},
		{"地址", "请分析 https://private.example/", false}, {"未清洗的行", `{"keys":["私有词"],"clicks":2}`, false},
		{"疑似凭据", "Authorization: Bearer not-to-log", false}, {"控制字符", "第一行\n第二行", false},
		{"无效 UTF-8", string([]byte{0xff}), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := singleRequest()
			r.Question = tc.question
			uiErr := ValidateQuestion(r.Question)
			_, _, engineErr := checkRequest(r)
			if (uiErr == nil) != tc.valid || (engineErr == nil) != tc.valid {
				t.Fatalf("校验结果不一致；界面: %v，引擎: %v", uiErr, engineErr)
			}
			if !tc.valid && (uiErr.Error() != engineErr.Error() || strings.Contains(uiErr.Error(), tc.question)) {
				t.Fatal("边界必须共用不含原始输入的错误")
			}
		})
	}
}

func TestCoverageMetadataRequiresKnownSourceAndObservedMetrics(t *testing.T) {
	for _, tc := range []struct {
		kind, summary string
		valid         bool
	}{
		{"gsc", "clicks=7;partial=1;start=2026-10-01;end=2026-10-07", true}, {"gsc", "partial=0;impressions=0", true},
		{"audit", "checked=5;partial=1;omitted=3", true}, {"audit", "checked=0;omitted=0", true},
		{"gsc", "start=2026-10-01;end=2026-10-07;partial=1", false}, {"audit", "partial=0;omitted=3", false},
		{"gsc", "clicks=7;partial=2", false}, {"gsc", "clicks=7;partial=true", false}, {"gsc", "clicks=7;partial=1.0", false},
		{"gsc", "clicks=7;partial=0;partial=1", false},
		{"gsc", "clicks=7;prev_partial=1", false}, {"gsc", "clicks=7;omitted=2", false}, {"ga4", "users=2;partial=1", false},
		{"task", "total=5;partial=1", false}, {"rank", "checked=5;partial=1", false}, {"raw-gsc", "clicks=7;partial=1", false},
		{"audit", "checked=1;omitted=-1", false}, {"audit", "checked=1;omitted=1.5", false}, {"audit", "checked=1;prev_omitted=1", false},
	} {
		if got := checkAggregate(Evidence{Kind: tc.kind, Summary: tc.summary}); got != tc.valid {
			t.Errorf("%s %q 合计校验=%v，期望 %v", tc.kind, tc.summary, got, tc.valid)
		}
	}
}

func TestApprovalScopeBudgetAndReleaseBoundary(t *testing.T) {
	_, s := testStore(t)
	ctx := t.Context()
	for name, breakInput := range map[string]func(*Request){
		"未确认":        func(r *Request) { r.Confirmed = false },
		"匿名工作区":      func(r *Request) { r.Scope.WorkspaceID = 0 },
		"域名不能替代完整属性": func(r *Request) { r.Scope.SiteKey = "site.example" },
		"域属性不是 URL":  func(r *Request) { r.Scope.SiteKey = "sc-domain:site.example/blog/" },
		"链接凭据":       func(r *Request) { r.Scope.SiteKey = "https://user:password@site.example/" },
		"证据无归属":      func(r *Request) { r.Evidence[0].Scope = Scope{} },
		"跨工作区证据":     func(r *Request) { r.Evidence[0].Scope.WorkspaceID++ },
		"同域不同属性":     func(r *Request) { r.Evidence[0].Scope.SiteKey = "sc-domain:site.example" },
		"同域不同前缀":     func(r *Request) { r.Evidence[0].Scope.SiteKey = "https://site.example/shop/" },
		"同域其他目标":     func(r *Request) { r.Evidence[0].Target = "https://site.example/shop/" },
		"跨站目标":       func(r *Request) { r.Evidence[0].Target = "https://b.example/blog/" },
		"重复编号":       func(r *Request) { r.Evidence[1].ID = r.Evidence[0].ID },
		"未投影源":       func(r *Request) { r.Evidence[0].Kind = "raw-gsc" },
		"原始查询行":      func(r *Request) { r.Evidence[0].Summary = `{"keys":["private query"],"clicks":18}` },
		"原始落地页":      func(r *Request) { r.Evidence[1].Kind, r.Evidence[1].Summary = "ga4", "page=/private; users=1" },
		"摘要夹带信息":     func(r *Request) { r.Evidence[0].Summary = "clicks=1; impressions=1; token=private" },
		"重复指标":       func(r *Request) { r.Evidence[0].Summary = "clicks=1; clicks=8" },
		"原始问题":       func(r *Request) { r.Question = "Authorization: Bearer private" },
		"隐形控制字符":     func(r *Request) { r.Question += "‮" },
		"费用预算":       func(r *Request) { r.MaxCalls = 2 },
		"外部代理":       func(r *Request) { r.Engine = "dsh" },
		"模型不能是 URL":  func(r *Request) { r.Reviewer = "https://example.com/" },
		"不默选复核配置":    func(r *Request) { r.Reviewer = "" },
		"不能冒充团队":     func(r *Request) { r.Engine = EngineTeam; r.Technical, r.Reviewer = r.Analyst, r.Analyst },
	} {
		t.Run(name, func(t *testing.T) {
			r := teamRequest()
			breakInput(&r)
			id, err := s.Start(ctx, r, chatFunc(func(context.Context, string, string, string) (Reply, error) {
				t.Error("不得外发")
				return Reply{}, nil
			}))
			if err == nil || id != "" {
				t.Errorf("不安全请求入账: %q %v", id, err)
			}
		})
	}
	runs, err := s.Runs(ctx, teamRequest().Scope)
	if err != nil || len(runs) != 0 {
		t.Fatalf("拒绝项不该入账: %+v %v", runs, err)
	}
}

func TestNoCrossScopeReadOrFindingUpdate(t *testing.T) {
	db, s := testStore(t)
	r := singleRequest()
	var called atomic.Int32
	id, err := s.Start(t.Context(), r, chatFunc(func(ctx context.Context, p, sys, user string) (Reply, error) {
		called.Add(1)
		if p != r.Analyst || !strings.Contains(sys, "原生单模型") {
			t.Error("单配置路由错误")
		}
		return Reply{Text: searchReply}, nil
	}))
	if err != nil || called.Load() != 1 {
		t.Fatal(err, called.Load())
	}
	d, err := s.Detail(t.Context(), r.Scope, id)
	if err != nil || d.Run.Engine != EngineSingle || d.Run.CallCount != 1 || len(d.Findings) != 1 || !strings.Contains(d.Run.Report, "没有独立复核") {
		t.Fatalf("单模型标签/调用不真实: %+v %v", d, err)
	}
	for _, other := range []Scope{{99, r.Scope.SiteKey}, {12, "sc-domain:site.example"}, {12, "http://site.example/blog/"}, {12, "https://site.example/blog"}, {12, "https://site.example/shop/"}} {
		runs, err := s.Runs(t.Context(), other)
		if err != nil || len(runs) != 0 {
			t.Errorf("列表越界: %v %v", runs, err)
		}
		d, err := s.Detail(t.Context(), other, id)
		if !errors.Is(err, sql.ErrNoRows) || d.Run.ID != "" {
			t.Errorf("详情越界: %+v %v", d, err)
		}
		if err := s.SetFindingState(t.Context(), other, id, "S1", "dismissed"); !errors.Is(err, sql.ErrNoRows) {
			t.Errorf("跨范围更改: %v", err)
		}
	}
	if err := s.SetFindingState(t.Context(), r.Scope, id, "S1", "completed"); err == nil {
		t.Fatal("运行状态不能混入发现跟进状态")
	}
	d, err = s.Detail(t.Context(), r.Scope, id)
	if err != nil || d.Findings[0].State != "open" {
		t.Fatal("越界更改影响原站点", err)
	}
	// 损坏的本地快照也不能通过运行头的范围校验泄露外站数据。
	d.Evidence[0].Scope.WorkspaceID++
	snapshot, _ := json.Marshal(d.Evidence)
	if _, err := db.Exec(`UPDATE seoteam_runs SET evidence=? WHERE id=?`, string(snapshot), id); err != nil {
		t.Fatal(err)
	}
	if leaked, err := s.Detail(t.Context(), r.Scope, id); err == nil || len(leaked.Evidence) != 0 {
		t.Fatal("回放了范围不一致的持久化证据")
	}
}

func TestCannotPersistModelMetadataSpoofsPrivateTextOrRawErrors(t *testing.T) {
	_, s := testStore(t)
	r := singleRequest()
	const marker = "private-never-store-oauth"
	for name, reply := range map[string]string{
		"私有推理":       `{"findings":[],"reasoning":"` + marker + `"}`,
		"伪造事件与用量":    `{"findings":[],"status":"completed","model":"` + marker + `","input_tokens":999}`,
		"任意 HTTP 指令": `{"findings":[],"tool":{"method":"GET","url":"https://` + marker + `.example/"}}`,
		"任意观点与 SQL":  `{"findings":[{"kind":"fact","point":"SELECT ` + marker + `","evidence_ids":["E1"]}]}`,
		"事实缺证据":      `{"findings":[{"kind":"fact","point":"observed","evidence_ids":[]}]}`,
		"虚构编号":       strings.Replace(searchReply, "E1", marker, 1),
		"重复字段掩盖外部引用": strings.Replace(searchReply, `"evidence_ids":`, `"evidence_ids":["`+marker+`"],"evidence_ids":`, 1),
		"非协议字段大小写":   strings.Replace(searchReply, `"point":`, `"POINT":`, 1),
		"追加正文":       searchReply + marker,
		"调用失败":       "",
	} {
		t.Run(name, func(t *testing.T) {
			id, err := s.Start(t.Context(), r, chatFunc(func(context.Context, string, string, string) (Reply, error) {
				if reply == "" {
					return Reply{}, errors.New("Authorization: Bearer " + marker)
				}
				return Reply{Text: reply, Model: "sk-secret-" + marker, InputTokens: new(-1)}, nil
			}))
			if id == "" || err == nil || strings.Contains(err.Error(), marker) {
				t.Fatalf("未隔离出错运行: %s %v", id, err)
			}
			d, err := s.Detail(t.Context(), r.Scope, id)
			if err != nil || d.Run.Status != "failed" || len(d.Findings) != 0 || len(d.Events) != 2 {
				t.Fatalf("失败状态: %+v %v", d, err)
			}
			stored, _ := json.Marshal(d)
			e := d.Events[1]
			if strings.Contains(string(stored), marker) || e.Status != "failed" || e.Model != "" || e.InputTokens != nil || e.OutputTokens != nil || e.Output != "" {
				t.Errorf("保存了未经验证的文本或用量: %+v", e)
			}
		})
	}
}

func TestReviewConflictAndPartialRoleFailures(t *testing.T) {
	_, s := testStore(t)
	r := teamRequest()
	for _, tc := range []struct {
		name, search, tech, review, wantStatus string
		facts                                  int
	}{
		{"角色不可引用另一输入", strings.Replace(searchReply, "E1", "E2", 1), techReply, `{"reviews":[{"id":"T1","decision":"accept"}]}`, "partial", 0},
		{"复核指出冲突", searchReply, techReply, `{"reviews":[{"id":"S1","decision":"conflict"},{"id":"T1","decision":"accept"}]}`, "partial", 0},
		{"复核无证据", searchReply, techReply, `{"reviews":[{"id":"S1","decision":"insufficient"},{"id":"T1","decision":"reject"}]}`, "partial", 0},
		{"复核伪造候选", searchReply, techReply, strings.Replace(reviewReply, "S1", "R99", 1), "partial", 0},
		{"复核重复候选", searchReply, techReply, strings.Replace(reviewReply, "T1", "S1", 1), "partial", 0},
		{"复核未返回", searchReply, techReply, "", "partial", 0},
		{"一位分析员出错", searchReply, "", `{"reviews":[{"id":"S1","decision":"accept"}]}`, "partial", 1},
		{"分析员均失败", "", "", "", "failed", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id, err := s.Start(t.Context(), r, chatFunc(func(_ context.Context, p, _, msg string) (Reply, error) {
				text := map[string]string{r.Analyst: tc.search, r.Technical: tc.tech, r.Reviewer: tc.review}[p]
				if p == r.Reviewer && tc.search != searchReply && (strings.Contains(msg, "E1") || strings.Contains(msg, "S1")) {
					t.Error("复核员收到未入选的证据或候选")
				}
				if text == "" {
					return Reply{}, errors.New("上游错误无需回放")
				}
				return Reply{Text: text, Model: p}, nil
			}))
			if err == nil {
				t.Fatal("部分/失败运行需要明确返回错误")
			}
			d, err := s.Detail(t.Context(), r.Scope, id)
			if err != nil || d.Run.Status != tc.wantStatus {
				t.Fatalf("状态: %+v %v", d.Run, err)
			}
			facts := 0
			for _, f := range d.Findings {
				if f.Kind == "fact" {
					facts++
				}
			}
			if facts != tc.facts {
				t.Fatalf("将未核对候选错误认定为事实: %+v", d.Findings)
			}
		})
	}
}

func TestActualModelsDetermineTeamLabel(t *testing.T) {
	_, s := testStore(t)
	r := teamRequest()
	for _, v := range []struct {
		name, model string
		missing     bool
		engine      string
	}{{"不同配置指向同模型", "one-model", false, EngineSingle}, {"实际模型完全未知", "", false, EngineNative}, {"只确认一个模型", "same", true, EngineNative}} {
		t.Run(v.name, func(t *testing.T) {
			id, err := s.Start(t.Context(), r, chatFunc(func(_ context.Context, p, _, _ string) (Reply, error) {
				text := map[string]string{r.Analyst: searchReply, r.Technical: techReply, r.Reviewer: reviewReply}[p]
				model := v.model
				if v.missing && p == r.Reviewer {
					model = ""
				}
				return Reply{Text: text, Model: model}, nil
			}))
			if err != nil {
				t.Fatal(err)
			}
			d, err := s.Detail(t.Context(), r.Scope, id)
			if err != nil || d.Run.Engine != v.engine || d.Run.CallCount != 3 || strings.Contains(d.Run.Report, "原生多模型") {
				t.Fatalf("伪造团队: %+v %v", d.Run, err)
			}
		})
	}
}

func TestCancellationTimeoutAndNoEvidence(t *testing.T) {
	_, s := testStore(t)
	r := singleRequest()
	for _, tc := range []struct {
		label, status string
		want          error
	}{{"取消", "canceled", context.Canceled}, {"超时", "timeout", context.DeadlineExceeded}} {
		t.Run(tc.label, func(t *testing.T) {
			var ctx context.Context
			var cancel context.CancelFunc
			if tc.status == "timeout" {
				ctx, cancel = context.WithTimeout(t.Context(), 125*time.Millisecond)
			} else {
				ctx, cancel = context.WithCancel(t.Context())
			}
			defer cancel()
			started := false
			run, err := s.StartTracked(ctx, r, chatFunc(func(ctx context.Context, _, _, _ string) (Reply, error) {
				if !started {
					t.Error("回调必须在模型调用前")
				}
				if tc.status == "canceled" {
					cancel()
				}
				<-ctx.Done()
				return Reply{}, ctx.Err()
			}), func(id string) {
				d, e := s.Detail(t.Context(), r.Scope, id)
				if e != nil || d.Run.CallCount != 0 {
					t.Errorf("回调时尚未落账或已调用: %+v %v", d, e)
				}
				started = true
			})
			if !errors.Is(err, tc.want) || !started {
				t.Fatalf("返回状态: %v", err)
			}
			d, e := s.Detail(t.Context(), r.Scope, run.ID)
			if e != nil || run.Status != tc.status || d.Run.Status != tc.status || d.Run.EndedAt == nil || d.Events[1].Status != tc.status || d.Events[1].EndedAt == nil {
				t.Fatalf("取消后仍需落账: %+v %v", d, e)
			}
		})
	}
	r.Evidence = nil
	id, err := s.Start(t.Context(), r, chatFunc(func(context.Context, string, string, string) (Reply, error) {
		t.Error("无获准证据时不得伪造调用")
		return Reply{}, nil
	}))
	if err == nil {
		t.Fatal("无证据不应标成功")
	}
	d, err := s.Detail(t.Context(), r.Scope, id)
	if err != nil || d.Run.Status != "partial" || d.Run.CallCount != 0 || len(d.Findings) > 0 {
		t.Fatalf("缺证据: %+v %v", d, err)
	}
}

func TestCallAccountingFailureStopsUnsafeProgress(t *testing.T) {
	for _, tc := range []struct {
		name, trigger string
		calls         int
	}{
		{"未记录请求不能调用", `BEFORE INSERT ON seoteam_events WHEN NEW.kind='call'`, 0},
		{"未记录结束不能采信", `BEFORE UPDATE ON seoteam_events WHEN NEW.kind='call' AND NEW.status='completed'`, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, s := testStore(t)
			r := singleRequest()
			calls := 0
			if _, err := db.Exec(`CREATE TRIGGER unavailable ` + tc.trigger + ` BEGIN SELECT RAISE(ABORT,'offline'); END`); err != nil {
				t.Fatal(err)
			}
			id, err := s.Start(t.Context(), r, chatFunc(func(context.Context, string, string, string) (Reply, error) {
				calls++
				return Reply{Text: searchReply, Model: "test"}, nil
			}))
			if id == "" || err == nil || calls != tc.calls {
				t.Fatalf("调用/记账未闭环: %q %d %v", id, calls, err)
			}
			d, e := s.Detail(t.Context(), r.Scope, id)
			if e != nil || d.Run.Status != "failed" || d.Run.CallCount != tc.calls || len(d.Findings) != 0 {
				t.Fatalf("错误回放: %+v %v", d, e)
			}
			for _, ev := range d.Events {
				if ev.Status == "running" {
					t.Fatal("失败的运行留下执行中的事件", ev)
				}
			}
		})
	}
}

func TestOpeningAnotherConnectionCannotInterruptLiveOwner(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shared.db")
	firstDB, secondDB := testDB(t, path), testDB(t, path)
	first, err := Open(firstDB)
	if err != nil {
		t.Fatal(err)
	}
	r := singleRequest()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	ids, called, resume, done := make(chan string, 1), make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		_, err := first.StartTracked(ctx, r, chatFunc(func(ctx context.Context, _, _, _ string) (Reply, error) {
			close(called)
			select {
			case <-resume:
				return Reply{Text: searchReply, Model: "active-model"}, nil
			case <-ctx.Done():
				return Reply{}, ctx.Err()
			}
		}), func(id string) { ids <- id })
		done <- err
	}()
	select {
	case <-called:
	case <-ctx.Done():
		t.Fatal("首个进程未进入假模型")
	}
	id := <-ids
	// 将正在执行的真实假调用标为另一个确定不同的进程身份，观察方使用独立 SQLite 连接。
	if _, err := secondDB.Exec(`UPDATE seoteam_runs SET owner='other-live-owner' WHERE id=?`, id); err != nil {
		t.Fatal(err)
	}
	viewer, err := Open(secondDB)
	if err != nil {
		t.Fatal(err)
	}
	d, err := viewer.Detail(ctx, r.Scope, id)
	if err != nil || d.Run.Status != "unconfirmed" || len(d.Events) != 2 {
		t.Fatalf("其他进程不能武断地判定活跃情况: %+v %v", d, err)
	}
	for _, e := range d.Events {
		if e.Status != "unconfirmed" || e.EndedAt != nil {
			t.Fatalf("事件被误标: %+v", e)
		}
	}
	runs, err := viewer.Runs(ctx, r.Scope)
	if err != nil || len(runs) != 1 || runs[0].Status != "unconfirmed" {
		t.Fatalf("运行列表与详情应一致: %+v %v", runs, err)
	}
	var persisted string
	var recoverAfter int64
	if err := secondDB.QueryRow(`SELECT status,recover_after FROM seoteam_runs WHERE id=?`, id).Scan(&persisted, &recoverAfter); err != nil {
		t.Fatal(err)
	}
	deadline, _ := ctx.Deadline()
	if persisted != "running" || recoverAfter <= deadline.UnixNano() || recoverAfter >= deadline.Add(time.Minute).UnixNano() {
		t.Fatal("运行须保留真实状态并记录实际截止时间及收尾余量", persisted, recoverAfter)
	}
	close(resume)
	if err := <-done; err != nil {
		t.Fatalf("观察其他进程使原运行无法提交: %v", err)
	}
	d, err = viewer.Detail(ctx, r.Scope, id)
	if err != nil || d.Run.Status != "completed" || d.Run.CallCount != 1 || len(d.Findings) != 1 {
		t.Fatalf("其他进程应回放真实终态: %+v %v", d, err)
	}
}

func TestOpenMarksOnlyExplicitlyExpiredOwnerWithoutReplay(t *testing.T) {
	db, s := testStore(t)
	req := singleRequest()
	r := Run{ID: "prior-session", Scope: req.Scope, StartedAt: time.Now().Add(-time.Hour), Engine: EngineSingle, MaxCalls: 1}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	if err := s.begin(ctx, r, req.Evidence); err != nil {
		t.Fatal(err)
	}
	if err := s.transaction(t.Context(), func(tx *sql.Tx) error {
		return insertEvent(tx, r.ID, Event{ID: "single", ParentID: "workflow", Kind: "call", Role: "single", Profile: req.Analyst, StartedAt: r.StartedAt.Add(time.Second)})
	}); err != nil {
		t.Fatal(err)
	}
	// 同一进程的第二个只读视图不等于重新启动，不能打断仍在运行的调用。
	second, err := Open(db)
	if err != nil {
		t.Fatal(err)
	}
	active, err := second.Detail(t.Context(), r.Scope, r.ID)
	if err != nil || active.Run.Status != "running" {
		t.Fatalf("重复打开误标中断: %+v %v", active.Run, err)
	}
	// 旧结构没有可证明的最迟收尾时间。升级只增加可空字段，绝不能由 started_at 或 owner 推断中断。
	if _, err := db.Exec(`ALTER TABLE seoteam_runs DROP COLUMN recover_after`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE seoteam_runs SET owner='prior-process' WHERE id=?`, r.ID); err != nil {
		t.Fatal(err)
	}
	legacy, err := Open(db)
	if err != nil {
		t.Fatal(err)
	}
	unknown, err := legacy.Detail(t.Context(), r.Scope, r.ID)
	if err != nil || unknown.Run.Status != "unconfirmed" || unknown.Run.Report != "" {
		t.Fatalf("旧记录无法确认，不应伪造结论: %+v %v", unknown.Run, err)
	}
	var persisted string
	if err := db.QueryRow(`SELECT status FROM seoteam_runs WHERE id=? AND recover_after IS NULL`, r.ID).Scan(&persisted); err != nil || persisted != "running" {
		t.Fatalf("旧记录被改写: %q %v", persisted, err)
	}
	// 只有有明确记录且已经过去的最迟收尾时间才允许持久化中断，不猜测结束时刻和用量。
	if _, err := db.Exec(`UPDATE seoteam_runs SET recover_after=? WHERE id=?`, time.Now().Add(-time.Minute).UnixNano(), r.ID); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		next, err := Open(db)
		if err != nil {
			t.Fatal(err)
		}
		d, err := next.Detail(t.Context(), r.Scope, r.ID)
		if err != nil {
			t.Fatal(err)
		}
		if d.Run.Status != "interrupted" || d.Run.EndedAt != nil || d.Run.CallCount != 1 || len(d.Events) != 2 || !strings.Contains(d.Run.Report, "未重放") {
			t.Fatalf("重启不应产生调用或编造结束时间: %+v", d.Run)
		}
		for _, e := range d.Events {
			if e.Status != "interrupted" || e.EndedAt != nil || e.InputTokens != nil || e.OutputTokens != nil {
				t.Fatalf("旧事件不应被认作已完成: %+v", e)
			}
		}
	}
}
