package ui

import (
	"context"
	"time"

	"mygo-seo/internal/docbase"
	"mygo-seo/internal/researchdata"
)

// ResearchDraft 是研究运行的界面草稿；由来源规范化后再确认费用。
type ResearchDraft struct {
	Action        string
	View          string
	Keywords      string
	Target        string
	ScopeMode     string
	Country       string
	Language      string
	Device        string
	Depth         int
	Limit         int
	Competitors   string
	AllowExternal bool
	Semantic      bool
}

// ResearchStatus 是 DataForSEO 与语义索引的只读状态；不包含凭据。
type ResearchStatus struct {
	Configured bool
	Path       string
	Error      string
	Embedding  bool
}

// ResearchSource 提供本机研究快照、付费运行与对比。
// 浏览历史、读取结果和对比不得触发任何 DataForSEO 调用。
type ResearchSource interface {
	Status() ResearchStatus
	Prepare(site Site, draft ResearchDraft) (researchdata.Preview, error)
	Run(ctx context.Context, site Site, draft ResearchDraft) (researchdata.Run, error)
	Continue(ctx context.Context, site Site, runID string) (researchdata.Run, error)
	RetryArchive(ctx context.Context, site Site, runID string) (researchdata.Run, error)
	Recent(site Site) ([]researchdata.Run, error)
	Get(site Site, runID string) (researchdata.Run, error)
	Runs(site Site, action string, since time.Time) ([]researchdata.Run, error)
	Rows(site Site, runID string) ([]researchdata.Row, error)
	Tasks(site Site, runID string) ([]researchdata.Task, error)
	Diff(site Site, before, after researchdata.Run) (researchdata.Diff, error)

	PrepareBatch(site Site, draft researchdata.BatchDraft) (researchdata.BatchPreview, error)
	RunBatch(ctx context.Context, site Site, draft researchdata.BatchDraft, progress func(researchdata.Run)) (researchdata.Batch, error)
	Batches(site Site, limit int) ([]researchdata.Batch, error)
	Batch(site Site, batchID string) (researchdata.Batch, error)
	RunsByBatch(site Site, batchID string) ([]researchdata.Run, error)
	Projects(ctx context.Context, workspaceID int64) ([]researchdata.Project, error)
	CreateProject(ctx context.Context, workspaceID int64, domain string) (researchdata.Project, error)
	Archives(ctx context.Context, site Site) ([]docbase.Document, error)
}
