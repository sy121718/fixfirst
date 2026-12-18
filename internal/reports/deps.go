package reports

import (
	"context"
	"time"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/crawl"
	"mygo-seo/internal/performance"
)

// GSCRow 是 Search Console 的一行；缺失指标用 Has* 判断，不以 0 代替。
type GSCRow struct {
	Query       string
	Page        string
	Country     string
	Device      string
	SearchType  string
	Date        string
	Clicks      float64
	Impressions float64
	CTR         float64
	Position    float64
	HasClicks   bool
	HasImpr     bool
	HasCTR      bool
	HasPosition bool
}

// GSCQuery 是一次 Search Console 读取请求。
type GSCQuery struct {
	Site        string
	StartDate   string
	EndDate     string
	Days        int
	Dimensions  []string
	SearchType  string
	Aggregation string
	RowLimit    int
	Refresh     bool
}

// GSCData 是 Search Console 读取结果；Status 只描述数据完整性。
type GSCData struct {
	Rows              []GSCRow
	Status            string
	StartDate         string
	EndDate           string
	Source            string
	PossiblyTruncated bool
	Warnings          []string
}

// GA4Row 是 GA4 的一行；金额与计数均保留原始值。
type GA4Row struct {
	Date            string
	LandingPage     string
	SessionSource   string
	SessionMedium   string
	Sessions        float64
	TotalUsers      float64
	EngagedSessions float64
	KeyEvents       float64
}

// GA4Query 是一次 GA4 读取请求。
type GA4Query struct {
	Property   string
	StartDate  string
	EndDate    string
	Dimensions []string
	Limit      int
	Refresh    bool
}

// GA4Data 是 GA4 读取结果。
type GA4Data struct {
	Rows              []GA4Row
	Status            string
	StartDate         string
	EndDate           string
	PossiblyTruncated bool
	Warnings          []string
}

// IndexFreshness 记录周频收录快照的保鲜状态（默认 7 天 TTL）。
type IndexFreshness struct {
	AsOfDate string `json:"asOfDate,omitempty"`
	AgeDays  int    `json:"ageDays"`
	Reused   bool   `json:"reused"`
	Stale    bool   `json:"stale"`
}

// IndexSnapshot 是 GSC Page Indexing 的只读结构化快照。
// Available=false 表示未采集，必须显示未采集，不能用 Sitemap/Inspection 回填。
type IndexSnapshot struct {
	Available        bool
	Indexed          int
	NotIndexed       int
	Total            int
	Reasons          map[string]int
	ReasonsTotal     int
	UnexplainedDelta int
	DeltaTolerance   int
	ConservationOK   bool
	Freshness        *IndexFreshness
	ReportDate       string
	ObservedAt       time.Time
	Source           string
	Scope            string
	Evidence         string
}

// SetupStatus 是 setup-check 的本地配置与登录状态。
type SetupStatus struct {
	LoggedIn   bool
	Scopes     []string
	ConfigOK   bool
	DefaultsOK bool
	Missing    []string
}

// DataDeps 是报告执行的数据依赖；nil 依赖必须显式降级为 dependency_missing。
type DataDeps struct {
	GSC           func(context.Context, contracts.Scope, GSCQuery) (GSCData, error)
	GA4           func(context.Context, contracts.Scope, GA4Query) (GA4Data, error)
	Bing          func(context.Context, contracts.Scope, GSCQuery) (GSCData, error)
	Crawl         func(context.Context, contracts.Scope, crawl.CrawlOptions) (crawl.CrawlResult, error)
	FetchPage     func(context.Context, string, crawl.CrawlOptions) (crawl.PageEvidence, error)
	Performance   func(context.Context, string) (performance.PerformanceResult, error)
	IndexSnapshot func(context.Context, contracts.Scope, string) (IndexSnapshot, error)
	SitemapURLs   func(context.Context, contracts.Scope, string) ([]string, error)
	SetupStatus   func(context.Context, contracts.Scope, string) (SetupStatus, error)
	Now           func() time.Time
}

// NowOr 返回注入时钟，缺省使用当前时间。
func (d DataDeps) NowOr() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

// MissingDependency 返回 dependency_missing 结果，不报错也不伪造数据。
func MissingDependency(what string) (contracts.Result, error) {
	return contracts.Result{
		Status:   contracts.StatusDependencyMissing,
		Warnings: []string{what + " 未配置；该能力保持 dependency_missing"},
	}, nil
}
