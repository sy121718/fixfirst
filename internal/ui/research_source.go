package ui

import (
	"context"
	"time"

	"mygo-seo/internal/researchdata"
)

// ResearchDraft 是研究运行的界面草稿；由来源规范化后再确认费用。
type ResearchDraft struct {
	Action      string
	Keywords    string
	Target      string
	ScopeMode   string
	Country     string
	Language    string
	Device      string
	Depth       int
	Limit       int
	Competitors string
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
}
