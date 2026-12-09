// Package dashboard 汇总 Search Console 与 Google Analytics 4 的首页数据。
// 它只读取提供方并做聚合，不包含界面代码；所有缺失值保持缺失。
package dashboard

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/providers"
	"mygo-seo/internal/providers/google"
)

// Site 是首页所需的站点标识，由调用方从站点列表转换。
type Site struct {
	WorkspaceID int64
	Key         string
	Domain      string
	Label       string
}

// Runner 读取一个站点在指定天数内的首页数据。
type Runner interface {
	Load(ctx context.Context, site Site, days int) (Overview, error)
}

// BindingNone 表示用户明确解绑，禁止自动匹配再次绑定。
const BindingNone = "__none__"

// PropertyOption 是可供手动绑定的 GA4 属性。
type PropertyOption struct {
	ID   string
	Name string
}

// Overview 是首页一次加载的完整快照。
type Overview struct {
	// GrantID 是本机授权的非凭据摘要；旧快照没有来源证明，不作为模型输入。
	GrantID   string `json:"grantId,omitempty"`
	Site      Site
	Days      int
	Range     providers.DateRange
	PrevRange providers.DateRange
	Search    SearchTotals
	Previous  SearchTotals
	Daily     []DayPoint
	Queries   []QueryRow
	Pages     []PageRow
	GA4       GA4Overview
	Health    Health
	Status    string
	Warnings  []string
	LoadedAt  time.Time
}

// Health 是首页可用信号推导出的站点健康分；不是 Google 官方指标。
type Health struct {
	Known   bool
	Score   int
	Grade   string
	Factors []string
}

// SearchTotals 是搜索表现合计；环比由调用方与上一周期比较。
type SearchTotals struct {
	Clicks      float64
	Impressions float64
	CTR         float64
	Position    float64
}

// DayPoint 是按日期合并后的趋势点；GSC 与 GA4 的缺失日补零。
type DayPoint struct {
	Date        string
	Clicks      float64
	Impressions float64
	Sessions    float64
	Users       float64
	KeyEvents   float64
}

// QueryRow 是热门查询。
type QueryRow struct {
	Query        string
	Clicks       float64
	Impressions  float64
	CTR          float64
	Position     float64
	PrevPosition float64
	HasPrev      bool
}

// PageRow 是热门页面。
type PageRow struct {
	Page        string
	Clicks      float64
	Impressions float64
}

// LandingRow 是 GA4 热门落地页。
type LandingRow struct {
	Page      string
	Sessions  float64
	Users     float64
	Engaged   float64
	KeyEvents float64
}

// GA4Overview 是 GA4 侧的指标、趋势与落地页。
type GA4Overview struct {
	Connected    bool
	PropertyID   string
	PropertyName string
	Error        string
	Sessions     float64
	Users        float64
	Engaged      float64
	KeyEvents    float64
	PrevSessions float64
	PrevUsers    float64
	Daily        []DayPoint
	Landings     []LandingRow
	Properties   []PropertyOption
}

// Options 配置首页数据服务；未提供的提供方保持缺失。
type Options struct {
	GSC        *google.GSC
	GA4        *google.GA4
	TokenStore providers.TokenStore
	Now        func() time.Time
	Location   *time.Location
	Bindings   map[string]string
}

// Service 聚合 GSC 与 GA4；GA4 属性绑定保存在进程内。
type Service struct {
	gsc *google.GSC
	ga4 *google.GA4
	now func() time.Time
	loc *time.Location

	mu         sync.Mutex
	properties []google.PropertySummary
	propsReady bool
	propsErr   error
	bindings   map[string]string
}

// NewService 创建首页服务。
func NewService(opts Options) *Service {
	gsc := opts.GSC
	ga4 := opts.GA4
	if gsc == nil && opts.TokenStore != nil {
		gsc = google.NewGSC(google.GSCConfig{TokenStore: opts.TokenStore})
	}
	if ga4 == nil && opts.TokenStore != nil {
		ga4 = google.NewGA4(google.GA4Config{TokenStore: opts.TokenStore})
	}
	now := opts.Now
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	loc := opts.Location
	if loc == nil {
		loc = providers.GoogleLocation()
	}
	bindings := make(map[string]string, len(opts.Bindings))
	for key, value := range opts.Bindings {
		bindings[key] = value
	}
	return &Service{gsc: gsc, ga4: ga4, now: now, loc: loc, bindings: bindings}
}

// BindGA4 手动绑定站点的 GA4 属性；下一次 Load 生效。
func (s *Service) BindGA4(siteKey, property string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if property == "" {
		delete(s.bindings, siteKey)
		return
	}
	s.bindings[siteKey] = property
}

// Load 读取一个站点的首页数据。GSC 失败返回错误；GA4 失败只降低完整性。
func (s *Service) Load(ctx context.Context, site Site, days int) (Overview, error) {
	if s.gsc == nil {
		return Overview{}, fmt.Errorf("Search Console 数据源未接入")
	}
	if days != 7 && days != 28 && days != 90 {
		days = 28
	}
	out := Overview{
		Site: site, Days: days, Status: contracts.StatusComplete,
		LoadedAt: s.now(),
	}
	rng, err := providers.FinalDateRange(days, s.now(), s.loc)
	if err != nil {
		return out, err
	}
	prev, err := previousRange(rng, days)
	if err != nil {
		return out, err
	}
	out.Range, out.PrevRange = rng, prev

	scope := contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 1}
	// 当前周期的每日数据先取：GSC 不可用时直接失败，避免空等。
	current, err := s.fetchSearch(ctx, scope, site, rng, []string{"date"}, 400)
	if err != nil {
		return out, err
	}

	// 其余请求彼此独立，并行读取以缩短首屏时间。
	var (
		previous     providers.Dataset
		prevErr      error
		queries      providers.Dataset
		queryErr     error
		prevQueries  providers.Dataset
		prevQueryErr error
		pages        providers.Dataset
		pageErr      error
		ga4          GA4Overview
		wg           sync.WaitGroup
	)
	wg.Add(5)
	go func() {
		defer wg.Done()
		previous, prevErr = s.fetchSearch(ctx, scope, site, prev, []string{"date"}, 400)
	}()
	go func() {
		defer wg.Done()
		queries, queryErr = s.fetchSearch(ctx, scope, site, rng, []string{"query"}, 100)
	}()
	go func() {
		defer wg.Done()
		prevQueries, prevQueryErr = s.fetchSearch(ctx, scope, site, prev, []string{"query"}, 100)
	}()
	go func() {
		defer wg.Done()
		pages, pageErr = s.fetchSearch(ctx, scope, site, rng, []string{"page"}, 100)
	}()
	go func() {
		defer wg.Done()
		ga4 = s.loadGA4(ctx, site, rng, prev)
	}()
	wg.Wait()

	if prevErr != nil {
		out.Warnings = append(out.Warnings, "上一周期数据读取失败，环比暂不可用。")
		out.Status = contracts.StatusPartial
	}
	if queryErr != nil {
		out.Warnings = append(out.Warnings, "热门查询读取失败："+queryErr.Error())
		out.Status = contracts.StatusPartial
	}
	if pageErr != nil {
		out.Warnings = append(out.Warnings, "热门页面读取失败："+pageErr.Error())
		out.Status = contracts.StatusPartial
	}
	out.Warnings = append(out.Warnings, current.Warnings...)
	out.Search = totals(current.Rows)
	out.Previous = totals(previous.Rows)
	out.Queries = queryRows(queries.Rows, 10)
	if prevQueryErr == nil {
		attachPreviousPositions(out.Queries, prevQueries.Rows)
	}
	out.Pages = pageRows(pages.Rows, 10)
	out.GA4 = ga4
	if out.GA4.Error != "" {
		out.Status = contracts.StatusPartial
	}
	out.Daily = mergeDaily(rng, current.Rows, out.GA4.Daily)
	if current.Status == contracts.StatusPartial || out.GA4.Daily == nil {
		out.Status = contracts.StatusPartial
	}
	out.Health = computeHealth(out)
	return out, nil
}

// computeHealth 按当前周期可用信号给出 0-100 的相对健康分。
func computeHealth(overview Overview) Health {
	if overview.Search.Clicks == 0 && overview.Search.Impressions == 0 &&
		overview.GA4.Sessions == 0 && len(overview.Queries) == 0 {
		return Health{Grade: "数据不足"}
	}
	score := 100
	var factors []string
	penalize := func(condition bool, points int, reason string) {
		if condition {
			score -= points
			factors = append(factors, reason)
		}
	}
	drop := func(current, previous float64) bool {
		return previous > 0 && (current-previous)/previous < -0.20
	}
	penalize(drop(overview.Search.Clicks, overview.Previous.Clicks), 20, "点击次数较上一周期下降超过 20%")
	penalize(drop(overview.Search.Impressions, overview.Previous.Impressions), 10, "展示次数下降超过 20%")
	penalize(drop(overview.Search.CTR, overview.Previous.CTR), 10, "平均点击率下降超过 20%")
	penalize(overview.Previous.Position > 0 && overview.Search.Position > overview.Previous.Position*1.20,
		10, "平均排名明显变差")
	penalize(drop(overview.GA4.Sessions, overview.GA4.PrevSessions), 15, "GA4 会话下降超过 20%")
	penalize(len(overview.Warnings) > 0, minInt(15, len(overview.Warnings)*5),
		fmt.Sprintf("报告有 %d 条警告", len(overview.Warnings)))
	penalize(overview.GA4.Error != "", 10, "GA4 数据不完整："+overview.GA4.Error)
	if score < 0 {
		score = 0
	}
	grade := "风险"
	switch {
	case score >= 85:
		grade = "优秀"
	case score >= 70:
		grade = "良好"
	case score >= 50:
		grade = "需关注"
	}
	if len(factors) == 0 {
		factors = append(factors, "当前周期没有明显异常信号")
	}
	return Health{Known: true, Score: score, Grade: grade, Factors: factors}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// fetchSearch 读取一页 GSC 数据；property 使用真实属性 URL 或 sc-domain。
func (s *Service) fetchSearch(ctx context.Context, scope contracts.Scope, site Site,
	rng providers.DateRange, dimensions []string, rowLimit int) (providers.Dataset, error) {
	property := strings.TrimSpace(site.Domain)
	if property == "" {
		property = site.Key
	}
	input := map[string]any{
		"kind": "search", "property": property, "type": "web",
		"dimensions": dimensions, "startDate": rng.StartDate, "endDate": rng.EndDate,
		"rowLimit": rowLimit,
	}
	raw, _ := json.Marshal(input)
	return s.gsc.Fetch(ctx, scope, raw)
}

// loadGA4 读取绑定的 GA4 属性；未绑定或失败时返回可解释状态而不是伪造数据。
func (s *Service) loadGA4(ctx context.Context, site Site, rng, prev providers.DateRange) GA4Overview {
	out := GA4Overview{}
	property, options, err := s.resolveGA4(ctx, site)
	out.Properties = options
	if err != nil {
		out.Error = err.Error()
		return out
	}
	if property == "" {
		out.Error = "尚未绑定 GA4 属性"
		return out
	}
	out.PropertyID = property
	out.PropertyName = s.propertyName(property)
	if s.ga4 == nil {
		out.Error = "GA4 数据源未接入"
		return out
	}
	scope := contracts.Scope{Level: contracts.ScopeSite, WorkspaceID: 1, SiteID: 1}
	current, err := s.fetchGA4(ctx, scope, property, rng, []string{"date"}, 400)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	previous, _ := s.fetchGA4(ctx, scope, property, prev, []string{"date"}, 400)
	// 落地页总数不设展示上限；25000 是与 GSC 明细一致的单次采集安全阀。
	landings, _ := s.fetchGA4(ctx, scope, property, rng, []string{"landingPage"}, 25000)
	out.Sessions = sumMetric(current.Rows, "sessions")
	out.Users = sumMetric(current.Rows, "totalUsers")
	out.Engaged = sumMetric(current.Rows, "engagedSessions")
	out.KeyEvents = sumMetric(current.Rows, "keyEvents")
	out.PrevSessions = sumMetric(previous.Rows, "sessions")
	out.PrevUsers = sumMetric(previous.Rows, "totalUsers")
	out.Daily = ga4Daily(current.Rows)
	// 落地页没有站点档案里的全量页可跳转，概览卡片内翻页承载全部落地页。
	out.Landings = landingRows(landings.Rows)
	out.Connected = true
	return out
}

// resolveGA4 返回绑定属性；未绑定时尝试用属性名与站点域名匹配。
func (s *Service) resolveGA4(ctx context.Context, site Site) (string, []PropertyOption, error) {
	s.mu.Lock()
	bound := s.bindings[site.Key]
	s.mu.Unlock()
	if bound == BindingNone {
		return "", nil, nil
	}
	if bound != "" {
		return bound, nil, nil
	}
	if err := s.loadProperties(ctx); err != nil {
		return "", nil, err
	}
	s.mu.Lock()
	properties := append([]google.PropertySummary(nil), s.properties...)
	s.mu.Unlock()
	if len(properties) == 1 {
		property := properties[0].Property
		s.BindGA4(site.Key, property)
		return property, nil, nil
	}
	match := matchProperty(site, properties)
	if match != "" {
		s.BindGA4(site.Key, match)
		return match, nil, nil
	}
	return "", propertyOptions(properties), nil
}

// loadProperties 读取并缓存 GA4 属性列表。
func (s *Service) loadProperties(ctx context.Context) error {
	s.mu.Lock()
	if s.propsReady {
		err := s.propsErr
		s.mu.Unlock()
		return err
	}
	if s.ga4 == nil {
		s.propsReady, s.propsErr = true, nil
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()

	scope := contracts.Scope{Level: contracts.ScopeWorkspace, WorkspaceID: 1}
	properties, err := s.ga4.ListProperties(ctx, scope)
	s.mu.Lock()
	if err == nil {
		s.properties, s.propsReady, s.propsErr = properties, true, nil
	} else {
		s.propsErr = err
	}
	s.mu.Unlock()
	return err
}

// propertyName 返回属性显示名，找不到时退回属性 ID。
func (s *Service) propertyName(property string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, item := range s.properties {
		if item.Property == property || "properties/"+strings.TrimPrefix(property, "properties/") == item.Property {
			return item.DisplayName
		}
	}
	return property
}

// fetchGA4 读取 GA4 报表。
func (s *Service) fetchGA4(ctx context.Context, scope contracts.Scope, property string,
	rng providers.DateRange, dimensions []string, limit int) (providers.Dataset, error) {
	input := map[string]any{
		"kind": "report", "property": property, "dimensions": dimensions,
		"metrics":   []string{"sessions", "totalUsers", "engagedSessions", "keyEvents"},
		"startDate": rng.StartDate, "endDate": rng.EndDate, "limit": limit,
	}
	raw, _ := json.Marshal(input)
	return s.ga4.Fetch(ctx, scope, raw)
}

// previousRange 返回紧邻当前周期之前的同样长度区间。
func previousRange(current providers.DateRange, days int) (providers.DateRange, error) {
	end, err := time.Parse("2006-01-02", current.StartDate)
	if err != nil {
		return providers.DateRange{}, err
	}
	end = end.AddDate(0, 0, -1)
	start := end.AddDate(0, 0, 1-days)
	return providers.DateRange{
		StartDate: start.Format("2006-01-02"),
		EndDate:   end.Format("2006-01-02"),
	}, nil
}

// totals 汇总 GSC 行；CTR 与平均排名按展示次数加权。
func totals(rows []providers.Row) SearchTotals {
	var out SearchTotals
	var weighted float64
	for _, row := range rows {
		clicks := row.Metrics["clicks"]
		impressions := row.Metrics["impressions"]
		out.Clicks += clicks
		out.Impressions += impressions
		if position, ok := row.Metrics["position"]; ok {
			weighted += position * impressions
		}
	}
	if out.Impressions > 0 {
		out.CTR = out.Clicks / out.Impressions
		out.Position = weighted / out.Impressions
	}
	return out
}

func sumMetric(rows []providers.Row, name string) float64 {
	var total float64
	for _, row := range rows {
		total += row.Metrics[name]
	}
	return total
}

// queryRows 把 GSC 查询行转为按点击降序的前 n 行。
func queryRows(rows []providers.Row, n int) []QueryRow {
	out := make([]QueryRow, 0, len(rows))
	for _, row := range rows {
		if len(row.Keys) == 0 {
			continue
		}
		out = append(out, QueryRow{
			Query: row.Keys[0], Clicks: row.Metrics["clicks"],
			Impressions: row.Metrics["impressions"],
			CTR:         row.Metrics["ctr"], Position: row.Metrics["position"],
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Clicks != out[j].Clicks {
			return out[i].Clicks > out[j].Clicks
		}
		return out[i].Impressions > out[j].Impressions
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}

// pageRows 把 GSC 页面行转为按点击降序的前 n 行。
func pageRows(rows []providers.Row, n int) []PageRow {
	out := make([]PageRow, 0, len(rows))
	for _, row := range rows {
		if len(row.Keys) == 0 {
			continue
		}
		out = append(out, PageRow{
			Page: row.Keys[0], Clicks: row.Metrics["clicks"],
			Impressions: row.Metrics["impressions"],
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Clicks != out[j].Clicks {
			return out[i].Clicks > out[j].Clicks
		}
		return out[i].Impressions > out[j].Impressions
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}

// landingRows 把全部 GA4 落地页行按会话降序；展示上限由界面分页决定。
func landingRows(rows []providers.Row) []LandingRow {
	out := make([]LandingRow, 0, len(rows))
	for _, row := range rows {
		if len(row.Keys) == 0 {
			continue
		}
		out = append(out, LandingRow{
			Page: row.Keys[0], Sessions: row.Metrics["sessions"],
			Users: row.Metrics["totalUsers"], Engaged: row.Metrics["engagedSessions"],
			KeyEvents: row.Metrics["keyEvents"],
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Sessions > out[j].Sessions })
	return out
}

// ga4Daily 把 GA4 日期行转为趋势点，日期统一为 YYYY-MM-DD。
func ga4Daily(rows []providers.Row) []DayPoint {
	out := make([]DayPoint, 0, len(rows))
	for _, row := range rows {
		if len(row.Keys) == 0 {
			continue
		}
		date := normalizeDate(row.Keys[0])
		if date == "" {
			continue
		}
		out = append(out, DayPoint{
			Date: date, Sessions: row.Metrics["sessions"],
			Users: row.Metrics["totalUsers"], KeyEvents: row.Metrics["keyEvents"],
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out
}

// mergeDaily 按完整日期区间合并 GSC 与 GA4 趋势；缺失日补零，保持连续。
func mergeDaily(rng providers.DateRange, gscRows []providers.Row, ga4Rows []DayPoint) []DayPoint {
	start, err := time.Parse("2006-01-02", rng.StartDate)
	if err != nil {
		return nil
	}
	end, err := time.Parse("2006-01-02", rng.EndDate)
	if err != nil || end.Before(start) {
		return nil
	}
	points := map[string]*DayPoint{}
	for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
		key := day.Format("2006-01-02")
		points[key] = &DayPoint{Date: key}
	}
	for _, row := range gscRows {
		if len(row.Keys) == 0 {
			continue
		}
		key := normalizeDate(row.Keys[0])
		if point, ok := points[key]; ok {
			point.Clicks = row.Metrics["clicks"]
			point.Impressions = row.Metrics["impressions"]
		}
	}
	for _, row := range ga4Rows {
		if point, ok := points[row.Date]; ok {
			point.Sessions = row.Sessions
			point.Users = row.Users
			point.KeyEvents = row.KeyEvents
		}
	}
	out := make([]DayPoint, 0, len(points))
	for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
		out = append(out, *points[day.Format("2006-01-02")])
	}
	return out
}

// normalizeDate 接受 GSC 的 2006-01-02 与 GA4 的 20060102。
func normalizeDate(value string) string {
	value = strings.TrimSpace(value)
	if len(value) == 8 {
		if parsed, err := time.Parse("20060102", value); err == nil {
			return parsed.Format("2006-01-02")
		}
	}
	if parsed, err := time.Parse("2006-01-02", value); err == nil {
		return parsed.Format("2006-01-02")
	}
	return ""
}

// matchProperty 用站点域名与 GA4 属性显示名做保守匹配；只接受唯一匹配。
func matchProperty(site Site, properties []google.PropertySummary) string {
	host := siteHost(site)
	if host == "" {
		return ""
	}
	hostKey := compact(host)
	hostLabel := compact(strings.Split(host, ".")[0])
	var matches []string
	for _, property := range properties {
		name := compact(property.DisplayName)
		if name == "" {
			continue
		}
		switch {
		case strings.Contains(name, hostKey), strings.Contains(hostKey, name) && len(name) >= 4:
			matches = append(matches, property.Property)
		case len(hostLabel) >= 4 && strings.Contains(name, hostLabel):
			matches = append(matches, property.Property)
		}
	}
	if len(matches) == 1 {
		return matches[0]
	}
	return ""
}

// siteHost 提取可比较的域名，兼容 sc-domain 与完整 URL。
func siteHost(site Site) string {
	value := strings.TrimSpace(site.Domain)
	if value == "" {
		value = strings.TrimSpace(site.Key)
	}
	value = strings.TrimPrefix(value, "sc-domain:")
	if !strings.Contains(value, "://") {
		value = "https://" + strings.TrimSuffix(value, "/")
	}
	parsed, err := url.Parse(value)
	if err != nil {
		return ""
	}
	host := strings.ToLower(parsed.Hostname())
	return strings.TrimPrefix(host, "www.")
}

// compact 去掉名称中的标点与空白，便于比较域名和属性名。
func compact(value string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(value) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r > 127 {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// propertyOptions 转为界面下拉选项。
func propertyOptions(properties []google.PropertySummary) []PropertyOption {
	out := make([]PropertyOption, 0, len(properties))
	for _, property := range properties {
		out = append(out, PropertyOption{ID: property.Property, Name: property.DisplayName})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// attachPreviousPositions 把上一周期同查询的排名附到当前行，用于排名变化。
func attachPreviousPositions(rows []QueryRow, previous []providers.Row) {
	index := map[string]float64{}
	for _, row := range previous {
		if len(row.Keys) == 0 {
			continue
		}
		position, ok := row.Metrics["position"]
		if ok {
			index[row.Keys[0]] = position
		}
	}
	for i := range rows {
		if position, ok := index[rows[i].Query]; ok {
			rows[i].PrevPosition, rows[i].HasPrev = position, true
		}
	}
}
