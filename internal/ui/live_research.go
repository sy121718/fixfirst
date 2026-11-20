package ui

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"mygo-seo/internal/aicfg"
	"mygo-seo/internal/docbase"
	"mygo-seo/internal/localdb"
	"mygo-seo/internal/providers/dataforseo"
	"mygo-seo/internal/research"
	"mygo-seo/internal/researchdata"
)

// LiveResearch 使用本机 SQLite 保存研究快照，通过 DataForSEO 手动付费运行。
type LiveResearch struct {
	mu       sync.Mutex
	store    *researchdata.Store
	storeErr error
	status   ResearchStatus
	statusAt time.Time
	markAt   time.Time
}

// 测试可替换本机数据库与 AI 提供方；生产使用默认实现。
var (
	openResearchDB         = localdb.OpenDefault
	loadResearchAIProvider = loadAIProvider
	newResearchAdapter     = func() (research.Adapter, error) {
		options, _, err := dataforseo.DiscoverLocalConfig()
		if err != nil {
			return nil, fmt.Errorf("DataForSEO 凭据未配置：%w", err)
		}
		return dataforseo.NewAdapter(dataforseo.NewClient(options)), nil
	}
)

// NewLiveResearch 创建本机研究来源。
func NewLiveResearch() *LiveResearch { return &LiveResearch{} }

func (l *LiveResearch) storeOrError() (*researchdata.Store, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.store != nil {
		return l.store, nil
	}
	if l.storeErr != nil {
		return nil, l.storeErr
	}
	db, err := openResearchDB()
	if err != nil {
		l.storeErr = err
		return nil, err
	}
	store, err := researchdata.Open(db)
	if err != nil {
		l.storeErr = err
		return nil, err
	}
	l.store = store
	return store, nil
}

// Status 返回 DataForSEO 配置与语义索引状态；不泄漏凭据。
func (l *LiveResearch) Status() ResearchStatus {
	l.mu.Lock()
	if !l.statusAt.IsZero() && time.Since(l.statusAt) < 10*time.Second {
		status := l.status
		l.mu.Unlock()
		return status
	}
	l.mu.Unlock()
	status := ResearchStatus{}
	if cfg, err := aicfg.Load(); err == nil {
		status.Embedding = cfg.EmbeddingReady()
	}
	_, path, err := dataforseo.DiscoverLocalConfig()
	status.Path = path
	if err != nil {
		status.Error = clipText(err.Error(), 220)
	} else {
		status.Configured = true
	}
	l.mu.Lock()
	l.status, l.statusAt = status, time.Now()
	l.mu.Unlock()
	return status
}

func (l *LiveResearch) adapter() (research.Adapter, error) { return newResearchAdapter() }

func researchScope(site Site) (researchdata.Scope, error) {
	if site.WorkspaceID <= 0 || strings.TrimSpace(site.Key) == "" {
		return researchdata.Scope{}, fmt.Errorf("请先选择完整的站点属性")
	}
	return researchdata.Scope{WorkspaceID: site.WorkspaceID, SiteKey: site.Key}, nil
}

func (l *LiveResearch) prepare(site Site, draft ResearchDraft) (research.Request, string, researchdata.Preview, error) {
	scope, err := researchScope(site)
	if err != nil {
		return research.Request{}, "", researchdata.Preview{}, err
	}
	req, _, estimate, err := researchdata.Prepare(scope, researchdata.Input{
		Action: draft.Action, View: draft.View, Keywords: splitDraftTerms(draft.Action, draft.Keywords),
		Target: draft.Target, ScopeMode: draft.ScopeMode, Country: draft.Country,
		Language: draft.Language, Device: draft.Device, Depth: draft.Depth, Limit: draft.Limit,
		Competitors: splitDraftTerms("", draft.Competitors), AllowExternal: draft.AllowExternal,
	})
	if err != nil {
		return research.Request{}, "", researchdata.Preview{}, err
	}
	return req, estimate, researchdata.BuildPreview(req, estimate), nil
}

// Prepare 只做规范化与费用估算，不发起网络请求。
func (l *LiveResearch) Prepare(site Site, draft ResearchDraft) (researchdata.Preview, error) {
	_, _, preview, err := l.prepare(site, draft)
	return preview, err
}

// Run 执行一次付费研究；结果先落本机，再尝试归档知识库。
func (l *LiveResearch) Run(ctx context.Context, site Site, draft ResearchDraft) (researchdata.Run, error) {
	req, estimate, _, err := l.prepare(site, draft)
	if err != nil {
		return researchdata.Run{}, err
	}
	store, err := l.storeOrError()
	if err != nil {
		return researchdata.Run{}, err
	}
	adapter, err := l.adapter()
	if err != nil {
		return researchdata.Run{}, err
	}
	scope, _ := researchScope(site)
	runCtx, cancel := context.WithTimeout(ctx, 6*time.Minute)
	defer cancel()
	run, runErr := researchdata.ExecuteWithOptions(runCtx, store, adapter, scope, req, estimate, "", draft.View)
	if run.ID != "" && run.Terminal() && run.RowsCount > 0 && run.KBStatus != researchdata.KBStatusIndexed && run.KBStatus != researchdata.KBStatusLocalOnly {
		if archived, archiveErr := l.archive(runCtx, site, run, false, draft.Semantic); archiveErr == nil {
			run = archived
		}
	}
	if researchdata.IsResearchSiteKey(site.Key) {
		_ = store.TouchProject(runCtx, site.WorkspaceID, site.Key)
	}
	return run, runErr
}

// Continue 免费轮询未完成的提供方任务。
func (l *LiveResearch) Continue(ctx context.Context, site Site, runID string) (researchdata.Run, error) {
	store, err := l.storeOrError()
	if err != nil {
		return researchdata.Run{}, err
	}
	adapter, err := l.adapter()
	if err != nil {
		return researchdata.Run{}, err
	}
	scope, err := researchScope(site)
	if err != nil {
		return researchdata.Run{}, err
	}
	runCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	run, runErr := researchdata.Continue(runCtx, store, adapter, scope, runID)
	if run.ID != "" && run.Terminal() && run.RowsCount > 0 {
		// 续取可能增加或改动结果，强制重写同一运行的知识库版本；续取本身不触发语义向量。
		if archived, archiveErr := l.archive(runCtx, site, run, true, false); archiveErr == nil {
			run = archived
		}
	}
	return run, runErr
}

// RetryArchive 重新执行知识库归档；不会调用 DataForSEO。
func (l *LiveResearch) RetryArchive(ctx context.Context, site Site, runID string) (researchdata.Run, error) {
	store, err := l.storeOrError()
	if err != nil {
		return researchdata.Run{}, err
	}
	scope, err := researchScope(site)
	if err != nil {
		return researchdata.Run{}, err
	}
	run, err := store.Get(ctx, scope, runID)
	if err != nil {
		return researchdata.Run{}, err
	}
	archiveCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	return l.archive(archiveCtx, site, run, true, false)
}

func (l *LiveResearch) markInterrupted(site Site) {
	l.mu.Lock()
	if !l.markAt.IsZero() && time.Since(l.markAt) < time.Minute {
		l.mu.Unlock()
		return
	}
	l.markAt = time.Now()
	l.mu.Unlock()
	scope, err := researchScope(site)
	if err != nil {
		return
	}
	store, err := l.storeOrError()
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = store.MarkInterrupted(ctx, scope, time.Now().Add(-15*time.Minute))
}

// Recent 返回每个动作的最近运行，供免费浏览。
func (l *LiveResearch) Recent(site Site) ([]researchdata.Run, error) {
	l.markInterrupted(site)
	scope, err := researchScope(site)
	if err != nil {
		return nil, err
	}
	store, err := l.storeOrError()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return store.LatestByAction(ctx, scope)
}

// Get 返回一次运行；不触发网络。
func (l *LiveResearch) Get(site Site, runID string) (researchdata.Run, error) {
	scope, err := researchScope(site)
	if err != nil {
		return researchdata.Run{}, err
	}
	store, err := l.storeOrError()
	if err != nil {
		return researchdata.Run{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return store.Get(ctx, scope, runID)
}

// Runs 返回筛选后的运行历史。
func (l *LiveResearch) Runs(site Site, action string, since time.Time) ([]researchdata.Run, error) {
	scope, err := researchScope(site)
	if err != nil {
		return nil, err
	}
	store, err := l.storeOrError()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return store.Runs(ctx, scope, researchdata.Filter{Action: action, Since: since, Limit: 300})
}

// Rows 返回已保存结果；不触发网络。
func (l *LiveResearch) Rows(site Site, runID string) ([]researchdata.Row, error) {
	scope, err := researchScope(site)
	if err != nil {
		return nil, err
	}
	store, err := l.storeOrError()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return store.Rows(ctx, scope, runID)
}

// Tasks 返回异步任务状态。
func (l *LiveResearch) Tasks(site Site, runID string) ([]researchdata.Task, error) {
	scope, err := researchScope(site)
	if err != nil {
		return nil, err
	}
	store, err := l.storeOrError()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return store.Tasks(ctx, scope, runID)
}

// Diff 比较两次运行；不触发网络。
func (l *LiveResearch) Diff(site Site, before, after researchdata.Run) (researchdata.Diff, error) {
	if before.SiteKey != site.Key || after.SiteKey != site.Key || before.WorkspaceID != site.WorkspaceID || after.WorkspaceID != site.WorkspaceID {
		return researchdata.Diff{}, fmt.Errorf("只能对比当前站点自己的运行")
	}
	beforeRows, err := l.Rows(site, before.ID)
	if err != nil {
		return researchdata.Diff{}, err
	}
	afterRows, err := l.Rows(site, after.ID)
	if err != nil {
		return researchdata.Diff{}, err
	}
	return researchdata.DiffRuns(before, after, beforeRows, afterRows), nil
}

// Projects 返回工作区内的本地研究项目；不需要 GSC 登录。
func (l *LiveResearch) Projects(ctx context.Context, workspaceID int64) ([]researchdata.Project, error) {
	store, err := l.storeOrError()
	if err != nil {
		return nil, err
	}
	return store.Projects(ctx, workspaceID, 100)
}

// CreateProject 创建或重新打开研究项目；域名唯一。
func (l *LiveResearch) CreateProject(ctx context.Context, workspaceID int64, domain string) (researchdata.Project, error) {
	store, err := l.storeOrError()
	if err != nil {
		return researchdata.Project{}, err
	}
	return store.CreateProject(ctx, workspaceID, domain, domain)
}

// PrepareBatch 只做规范化与估算，不发起 DataForSEO 调用。
func (l *LiveResearch) PrepareBatch(site Site, draft researchdata.BatchDraft) (researchdata.BatchPreview, error) {
	scope, err := researchScope(site)
	if err != nil {
		return researchdata.BatchPreview{}, err
	}
	return researchdata.PrepareBatch(scope, draft)
}

// RunBatch 顺序执行用户一次确认的研究方案；单项失败不自动重试。
func (l *LiveResearch) RunBatch(ctx context.Context, site Site, draft researchdata.BatchDraft, progress func(researchdata.Run)) (researchdata.Batch, error) {
	if !draft.Confirmed {
		return researchdata.Batch{}, fmt.Errorf("研究方案需要费用确认")
	}
	scope, err := researchScope(site)
	if err != nil {
		return researchdata.Batch{}, err
	}
	store, err := l.storeOrError()
	if err != nil {
		return researchdata.Batch{}, err
	}
	adapter, err := l.adapter()
	if err != nil {
		return researchdata.Batch{}, err
	}
	preview, err := researchdata.PrepareBatch(scope, draft)
	if err != nil {
		return researchdata.Batch{}, err
	}
	if problems := preview.Problems(); problems > 0 {
		return researchdata.Batch{}, fmt.Errorf("有 %d 个动作参数不完整，请先修正", problems)
	}
	valid := preview.ValidActions()
	if len(valid) == 0 {
		return researchdata.Batch{}, fmt.Errorf("没有可运行的研究动作")
	}
	actions := make([]researchdata.BatchAction, 0, len(valid))
	for _, item := range valid {
		actions = append(actions, item.Action)
	}
	batch, err := store.BeginBatch(ctx, scope, researchdata.BatchInput{
		Title: draft.Title, Actions: actions, PlanJSON: draft.PlanJSON,
		CostEstimated: preview.Estimate, Confirmed: true,
	})
	if err != nil {
		return researchdata.Batch{}, err
	}
	if researchdata.IsResearchSiteKey(site.Key) {
		_ = store.TouchProject(ctx, site.WorkspaceID, site.Key)
	}
	actual, unknownCost := "", false
	succeeded, failed, pending, unknownRuns := 0, 0, 0, 0
	for _, item := range valid {
		runCtx, cancel := context.WithTimeout(ctx, 6*time.Minute)
		run, runErr := researchdata.ExecuteWithOptions(runCtx, store, adapter, scope, item.Request, item.Estimate, batch.ID, item.Action.View)
		if run.ID != "" {
			if run.CostActual != "" {
				if actual == "" {
					actual = run.CostActual
				} else if sum, addErr := research.AddAmount(actual, run.CostActual); addErr == nil {
					actual = sum
				} else {
					unknownCost = true
				}
			} else {
				unknownCost = true
			}
			switch run.Status {
			case researchdata.StatusSucceeded:
				succeeded++
			case researchdata.StatusFailed:
				failed++
			case researchdata.StatusPending, researchdata.StatusRunning:
				pending++
			default:
				unknownRuns++
			}
			if run.Terminal() && run.RowsCount > 0 {
				if archived, archiveErr := l.archive(runCtx, site, run, false, draft.Semantic); archiveErr == nil {
					run = archived
				}
			}
			if progress != nil {
				progress(run)
			}
		} else if runErr != nil {
			failed++
		}
		cancel()
	}
	status := researchdata.BatchStatusComplete
	switch {
	case failed == len(valid):
		status = researchdata.BatchStatusFailed
	case failed > 0 || pending > 0 || unknownRuns > 0:
		status = researchdata.BatchStatusPartial
	}
	note := fmt.Sprintf("成功 %d，失败 %d，待续取 %d", succeeded, failed, pending)
	if unknownRuns > 0 {
		note += fmt.Sprintf("，结果未知 %d", unknownRuns)
	}
	if unknownCost {
		note += "；部分实际费用未提供"
	}
	finished, finishErr := store.FinishBatch(ctx, scope, batch.ID, status, actual, note)
	if finishErr != nil {
		return batch, finishErr
	}
	return finished, nil
}

// Batches 返回站点的最近研究批次。
func (l *LiveResearch) Batches(site Site, limit int) ([]researchdata.Batch, error) {
	scope, err := researchScope(site)
	if err != nil {
		return nil, err
	}
	store, err := l.storeOrError()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return store.Batches(ctx, scope, limit)
}

// Batch 返回一个批次。
func (l *LiveResearch) Batch(site Site, batchID string) (researchdata.Batch, error) {
	scope, err := researchScope(site)
	if err != nil {
		return researchdata.Batch{}, err
	}
	store, err := l.storeOrError()
	if err != nil {
		return researchdata.Batch{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return store.GetBatch(ctx, scope, batchID)
}

// RunsByBatch 返回一个批次下的运行。
func (l *LiveResearch) RunsByBatch(site Site, batchID string) ([]researchdata.Run, error) {
	scope, err := researchScope(site)
	if err != nil {
		return nil, err
	}
	store, err := l.storeOrError()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return store.RunsByBatch(ctx, scope, batchID)
}

// Archives 返回站点/研究项目「SEO 研究数据」库中的文档；不调用 AI。
func (l *LiveResearch) Archives(ctx context.Context, site Site) ([]docbase.Document, error) {
	if _, err := l.storeOrError(); err != nil {
		return nil, err
	}
	db, err := openResearchDB()
	if err != nil {
		return nil, err
	}
	base, err := docbase.Open(db)
	if err != nil {
		return nil, err
	}
	kb, err := base.EnsureKnowledgeBase(ctx, site.Key, docbase.ResearchKnowledgeBaseName, "DataForSEO 研究结果自动归档")
	if err != nil {
		return nil, err
	}
	return base.ListByKB(ctx, site.Key, kb.ID, "")
}

func (l *LiveResearch) archive(ctx context.Context, site Site, run researchdata.Run, force, semantic bool) (researchdata.Run, error) {
	scope, err := researchScope(site)
	if err != nil {
		return run, err
	}
	store, err := l.storeOrError()
	if err != nil {
		return run, err
	}
	if !force && (run.KBStatus == researchdata.KBStatusIndexed || run.KBStatus == researchdata.KBStatusLocalOnly) {
		return run, nil
	}
	rows, err := l.Rows(site, run.ID)
	if err != nil {
		return run, err
	}
	if len(rows) == 0 {
		return store.SetKB(ctx, scope, run.ID, researchdata.KBStatusSkipped, "", 0, "")
	}
	db, err := openResearchDB()
	if err != nil {
		updated, _ := store.SetKB(ctx, scope, run.ID, researchdata.KBStatusFailed, "", 0, clipText(err.Error(), 300))
		return updated, err
	}
	base, err := docbase.Open(db)
	if err != nil {
		updated, _ := store.SetKB(ctx, scope, run.ID, researchdata.KBStatusFailed, "", 0, clipText(err.Error(), 300))
		return updated, err
	}
	view, _ := researchdata.View(run.Action)
	title := fmt.Sprintf("%s · %s · %s", view.Label, run.Target, run.StartedAt.Local().Format("2006-01-02 15:04"))
	input := docbase.DocumentInput{
		KBID: "", Title: title, Source: "research:run:" + run.ID,
		Kind: "research", Category: researchdata.KnowledgeCategory(run.Action),
		Tags:    []string{"dataforseo", run.Action, run.Target, run.StartedAt.Format("2006-01-02")},
		Content: researchdata.Markdown(run, rows),
	}
	kb, err := base.EnsureKnowledgeBase(ctx, site.Key, docbase.ResearchKnowledgeBaseName, "DataForSEO 研究结果自动归档")
	if err != nil {
		updated, _ := store.SetKB(ctx, scope, run.ID, researchdata.KBStatusFailed, "", 0, clipText(err.Error(), 300))
		return updated, err
	}
	input.KBID = kb.ID
	status := researchdata.KBStatusLocalOnly
	if semantic {
		if provider, _ := loadResearchAIProvider(); provider != nil && provider.EmbeddingReady() {
			base.SetAI(provider)
			status = researchdata.KBStatusIndexed
		}
	}
	document, _, ingestErr := base.Ingest(ctx, site.Key, input)
	if ingestErr == nil && status == researchdata.KBStatusIndexed {
		// 同一运行可能先前以本地向量归档；按需语义化时重算当前库的语义向量。
		if _, rebuildErr := base.RebuildVectors(ctx, site.Key, kb.ID); rebuildErr != nil {
			status = researchdata.KBStatusLocalOnly
		}
	}
	if ingestErr != nil && status == researchdata.KBStatusIndexed {
		// 语义向量失败时回退本地向量；研究结果本身已保存在本机。
		if local, openErr := docbase.Open(db); openErr == nil {
			if fallback, _, fallbackErr := local.Ingest(ctx, site.Key, input); fallbackErr == nil {
				document, ingestErr = fallback, nil
				status = researchdata.KBStatusLocalOnly
			}
		}
	}
	if ingestErr != nil {
		updated, setErr := store.SetKB(ctx, scope, run.ID, researchdata.KBStatusFailed, "", 0, clipText(ingestErr.Error(), 300))
		if setErr != nil {
			return updated, setErr
		}
		return updated, ingestErr
	}
	return store.SetKB(ctx, scope, run.ID, status, document.ID, document.VersionNo, "")
}

func splitDraftTerms(action, raw string) []string {
	separators := func(r rune) bool {
		switch r {
		case '\n', '\r', '\t', ';', '；', '、':
			return true
		case ',', '，':
			// AI 问题可能包含中文逗号，只按换行拆分。
			return action != research.ActionAIAnswers
		}
		return false
	}
	return strings.FieldsFunc(raw, separators)
}

func clipText(value string, max int) string {
	value = strings.TrimSpace(value)
	if utf8.RuneCountInString(value) <= max {
		return value
	}
	runes := []rune(value)
	return string(runes[:max]) + "…"
}
