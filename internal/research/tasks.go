package research

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"time"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/store"
)

// 任务状态。
const (
	TaskPending   = "pending"
	TaskSucceeded = "succeeded"
	TaskUnknown   = "unknown"
)

// EstimateFunc 按请求给出预估费用；返回空串表示无法预估（unknown）。
type EstimateFunc func(req Request) string

// EstimateTable 是长期不变的本地估算表，仅在端点未返回费用时用于预留。
type EstimateTable struct {
	// PerCall 是每个动作的基础估算（USD）。
	PerCall map[string]string
	// PerKeyword 是每个关键词的附加估算（USD）。
	PerKeyword map[string]string
}

// DefaultEstimates 是按动作的保守估算；实际费用以端点响应为准，
// 端点未报告时账本显示 unknown，不把估算冒充实际费用。
var DefaultEstimates = EstimateTable{
	PerCall: map[string]string{
		ActionKeywordMetrics:   "0.10",
		ActionRankedKeywords:   "0.05",
		ActionSerp:             "0.02",
		ActionCompetitors:      "0.05",
		ActionBacklinks:        "0.05",
		ActionLinkGap:          "0.20",
		ActionAIAnswers:        "0.10",
		ActionTopPages:         "0.05",
		ActionPagesByBacklinks: "0.05",
		ActionKeywordIdeas:     "0.05",
		ActionSerpOverlap:      "0.10",
		ActionIndexCheck:       "0.01",
		ActionMentions:         "0.03",
	},
	PerKeyword: map[string]string{
		ActionSerp:         "0.02",
		ActionSerpOverlap:  "0.01",
		ActionKeywordIdeas: "0.01",
		ActionAIAnswers:    "0.01",
	},
}

// Estimate 返回动作的本地估算；不支持的动作返回空串。
func (t EstimateTable) Estimate(req Request) string {
	base, ok := t.PerCall[req.Action]
	if !ok {
		return ""
	}
	if len(req.Keywords) == 0 {
		return base
	}
	per, ok := t.PerKeyword[req.Action]
	if !ok {
		return base
	}
	total, err := addRat(base, multiplyRat(per, int64(len(req.Keywords))))
	if err != nil {
		return base
	}
	return total
}

func ratOf(value string) (*big.Rat, bool) {
	rat, ok := new(big.Rat).SetString(value)
	return rat, ok
}

func addRat(a, b string) (string, error) {
	left, ok := ratOf(a)
	if !ok {
		return "", errors.New("金额格式非法")
	}
	right, ok := ratOf(b)
	if !ok {
		return "", errors.New("金额格式非法")
	}
	return formatAmount(left.Add(left, right)), nil
}

func multiplyRat(a string, n int64) string {
	left, ok := ratOf(a)
	if !ok {
		return "0"
	}
	return formatAmount(left.Mul(left, new(big.Rat).SetInt64(n)))
}

// Service 统一调度研究动作、计量与任务续取。
type Service struct {
	store     *store.Store
	meter     *Metering
	adapters  map[string]Adapter
	estimates EstimateFunc
	now       func() time.Time
	// cacheTTL 是研究结果复用窗口。
	cacheTTL time.Duration
}

// Option 配置 Service。
type Option func(*Service)

// WithEstimator 覆盖费用估算函数。
func WithEstimator(fn EstimateFunc) Option {
	return func(s *Service) {
		if fn != nil {
			s.estimates = fn
		}
	}
}

// WithCacheTTL 设置缓存有效期。
func WithCacheTTL(ttl time.Duration) Option {
	return func(s *Service) {
		if ttl > 0 {
			s.cacheTTL = ttl
		}
	}
}

// WithClock 覆盖时间来源，便于测试。
func WithClock(now func() time.Time) Option {
	return func(s *Service) {
		if now != nil {
			s.now = now
		}
	}
}

// NewService 创建研究服务；缺少 store 时付费动作必须失败。
func NewService(st *store.Store, adapters ...Adapter) *Service {
	svc := &Service{
		store:     st,
		adapters:  make(map[string]Adapter, len(adapters)),
		estimates: DefaultEstimates.Estimate,
		now:       func() time.Time { return time.Now().UTC() },
		cacheTTL:  24 * time.Hour,
	}
	for _, adapter := range adapters {
		svc.adapters[adapter.Name()] = adapter
	}
	if st != nil {
		svc.meter = NewMetering(st)
	}
	return svc
}

// Result 是一次研究调用对外返回的形态。
type Result struct {
	Provider   string           `json:"provider"`
	Action     string           `json:"action"`
	Target     string           `json:"target,omitempty"`
	Scope      string           `json:"scope,omitempty"`
	Country    string           `json:"country"`
	Language   string           `json:"language,omitempty"`
	Device     string           `json:"device,omitempty"`
	ObservedAt time.Time        `json:"observedAt"`
	Missing    []string         `json:"missing,omitempty"`
	Rows       []map[string]any `json:"rows"`
	// Pending 为真时表示任务已付费、结果尚未就绪，可按 TaskID 免费续取。
	Pending bool     `json:"pending,omitempty"`
	TaskID  string   `json:"taskId,omitempty"`
	Cost    *Cost    `json:"cost"`
	Partial bool     `json:"partial,omitempty"`
	Cache   bool     `json:"cacheHit,omitempty"`
	SavedAt string   `json:"savedAt,omitempty"`
	Notes   []string `json:"notes,omitempty"`
}

// Cost 是费用视图；Actual 为空表示 unknown，不得显示为 0。
type Cost struct {
	Currency  string `json:"currency"`
	Estimated string `json:"estimated,omitempty"`
	Reserved  string `json:"reserved,omitempty"`
	Actual    string `json:"actual,omitempty"`
	Source    string `json:"source"`
	Unknown   bool   `json:"unknown"`
}

// Execute 执行一次研究请求，处理缓存、预算、任务与结算。
func (s *Service) Execute(ctx context.Context, req Request) (Result, error) {
	if err := req.Scope.Validate(); err != nil {
		return Result{}, err
	}
	if req.Scope.Level != contracts.ScopeSite {
		return Result{}, &contracts.Error{
			Code:    contracts.CodeScopeMismatch,
			Message: "研究动作需要 site 作用域",
		}
	}
	norm, _, err := Normalize(req)
	if err != nil {
		return Result{}, err
	}
	adapter, ok := s.adapters[norm.Provider]
	if !ok {
		return Result{}, ProviderError(CodeProviderNotConfigured, norm.Provider, "未配置客户端", false)
	}
	if s.meter == nil {
		return Result{}, &contracts.Error{Code: contracts.CodeNotImplemented, Message: "研究服务缺少数据库存储"}
	}
	key := CacheKey(norm)
	if !norm.Refresh {
		cached, savedAt, err := s.meter.ReadCache(ctx, norm.Scope, key)
		if err != nil {
			return Result{}, err
		}
		if cached != nil {
			return s.cachedResult(ctx, norm, key, cached, savedAt)
		}
	}
	observedBefore := s.now()

	estimate := ""
	if s.estimates != nil {
		estimate = s.estimates(norm)
	}
	reservationID, reservedAmount, err := s.reserve(ctx, norm, estimate)
	if err != nil {
		return Result{}, err
	}

	outcome, runErr := adapter.Run(ctx, norm)
	return s.finish(ctx, norm, key, estimate, reservationID, reservedAmount, observedBefore, outcome, runErr)
}

// Poll 免费续取一个已付费任务；不再预留、不再计费。
func (s *Service) Poll(ctx context.Context, scope contracts.Scope, taskID string) (Result, error) {
	if err := scope.Validate(); err != nil {
		return Result{}, err
	}
	if s.meter == nil {
		return Result{}, &contracts.Error{Code: contracts.CodeNotImplemented, Message: "研究服务缺少数据库存储"}
	}
	ref, _, err := s.meter.LoadTask(ctx, scope, taskID)
	if err != nil {
		return Result{}, err
	}
	providerName, _ := ref.Metadata["provider"].(string)
	if providerName == "" {
		providerName = ProviderDataForSEO
	}
	adapter, ok := s.adapters[providerName]
	if !ok {
		return Result{}, ProviderError(CodeProviderNotConfigured, providerName, "未配置客户端", false)
	}
	observedAt := s.now()
	outcome, pollErr := adapter.Poll(ctx, ref)
	if pollErr != nil {
		if _, ok := pollErr.(*TransportError); ok {
			// 传输失败：任务已付费，状态保持 unknown，可继续免费轮询，不重复计费。
			_ = s.meter.UpdateTask(ctx, scope, taskID, TaskUnknown, "", ref.Metadata)
			return Result{
				Provider:   providerName,
				Action:     ref.Action,
				Pending:    true,
				TaskID:     taskID,
				ObservedAt: observedAt,
				Rows:       []map[string]any{},
				Cost:       &Cost{Currency: "USD", Source: CostSourceUnknown, Unknown: true},
				Notes:      []string{"提供方暂未应答，任务保持 unknown，可继续免费轮询"},
			}, nil
		}
		return Result{}, pollErr
	}
	if outcome.Pending {
		_ = s.meter.UpdateTask(ctx, scope, taskID, TaskPending, "", mergeMetadata(ref.Metadata, outcome.Extra))
		return Result{
			Provider:   providerName,
			Action:     ref.Action,
			Pending:    true,
			TaskID:     taskID,
			ObservedAt: observedAt,
			Rows:       []map[string]any{},
			Cost:       &Cost{Currency: currencyOf(outcome, "USD"), Actual: outcome.Cost, Source: CostSourceEndpoint, Unknown: outcome.Cost == ""},
			Notes:      []string{"任务仍在提供方队列中，可稍后继续免费轮询"},
		}, nil
	}
	_ = s.meter.UpdateTask(ctx, scope, taskID, TaskSucceeded, outcome.Cost, mergeMetadata(ref.Metadata, outcome.Extra))
	norm := Request{Scope: scope, Provider: providerName, Action: ref.Action, Currency: currencyOf(outcome, "USD")}
	outcome.Cacheable = true
	result := BuildResult(norm, outcome, observedAt)
	result.TaskID = taskID
	s.writeCache(ctx, scope, providerName, ref.Action, CacheKey(norm), outcome)
	return result, nil
}

func (s *Service) reserve(ctx context.Context, req Request, estimate string) (reservationID, amount string, err error) {
	currency := req.Currency
	amount, err = ReserveAmount(estimate)
	if err != nil {
		return "", "", &contracts.Error{Code: contracts.CodeInvalidAmount, Message: err.Error()}
	}
	if amount == "" {
		// 无估值时仍要求预算已配置，避免付费调用绕过预算门禁。
		amount = "0.000001"
	}
	id, err := s.store.ReserveBudget(ctx, req.Scope, currency, amount)
	if err != nil {
		return "", "", err
	}
	return id, amount, nil
}

func (s *Service) finish(ctx context.Context, req Request, key, estimate, reservationID, reservedAmount string,
	observedBefore time.Time, outcome Outcome, runErr error) (Result, error) {
	currency := currencyOf(outcome, req.Currency)

	if runErr != nil {
		var transport *TransportError
		if errors.As(runErr, &transport) {
			if outcome.TaskID != "" {
				// 付费后立即持久化任务 ID；结果状态 unknown。
				_ = s.meter.SaveTask(ctx, req.Scope, req.Provider, req.Action, key, outcome.TaskID, TaskUnknown,
					outcome.Cost, currency, metadataFor(req, outcome))
				entry, _ := s.meter.Settle(ctx, req.Scope, req.Provider, req.Action, key, currency, LedgerEntry{
					ReservationID: reservationID,
					Reserved:      reservedAmount,
					Estimated:     estimate,
					Currency:      currency,
					Actual:        outcome.Cost,
					CostSource:    CostSourceUnknown,
				})
				return Result{
					Provider:   req.Provider,
					Action:     req.Action,
					Target:     req.Target,
					Scope:      req.ScopeMode,
					Pending:    true,
					TaskID:     outcome.TaskID,
					Country:    req.Country,
					Language:   req.Language,
					Device:     req.Device,
					ObservedAt: observedBefore,
					Rows:       []map[string]any{},
					Cost:       costView(currency, entry),
					Notes:      []string{"传输中断，任务已付费；结果状态 unknown，可用 taskId 免费续取或人工核对"},
				}, nil
			}
			// 未取得任务 ID：释放预留，不把未知计费记为已支出。
			_, _ = s.meter.Settle(ctx, req.Scope, req.Provider, req.Action, key, currency, LedgerEntry{
				ReservationID: reservationID,
				Reserved:      reservedAmount,
				Estimated:     estimate,
				Currency:      currency,
				Actual:        "0",
				CostSource:    CostSourceUnknown,
			})
			return Result{}, &contracts.Error{
				Code:      contracts.CodeUnknownOutcome,
				Message:   "提供方响应中断，结果未知；不得盲目重试付费请求",
				Retryable: false,
				Details:   mustJSON(map[string]any{"provider": req.Provider}),
			}
		}
		// 提供方明确失败：按端点报告的费用结算；未知则释放预留。
		actual := outcome.Cost
		source := CostSourceEndpoint
		if actual == "" {
			actual = "0"
			source = CostSourceUnknown
		}
		_, _ = s.meter.Settle(ctx, req.Scope, req.Provider, req.Action, key, currency, LedgerEntry{
			ReservationID: reservationID, Reserved: reservedAmount, Estimated: estimate, Currency: currency, Actual: actual, CostSource: source,
		})
		return Result{}, runErr
	}

	if outcome.Pending {
		if outcome.TaskID != "" {
			if err := s.meter.SaveTask(ctx, req.Scope, req.Provider, req.Action, key, outcome.TaskID, TaskPending,
				outcome.Cost, currency, metadataFor(req, outcome)); err != nil {
				return Result{}, err
			}
		}
		entry, err := s.meter.Settle(ctx, req.Scope, req.Provider, req.Action, key, currency, LedgerEntry{
			ReservationID: reservationID, Reserved: reservedAmount, Estimated: estimate, Actual: outcome.Cost,
			CostSource: costSource(outcome), Currency: currency,
		})
		if err != nil {
			return Result{}, err
		}
		result := BuildResult(req, outcome, observedBefore)
		result.Pending = true
		result.TaskID = outcome.TaskID
		result.Cost = costView(currency, entry)
		return result, nil
	}

	entry, err := s.meter.Settle(ctx, req.Scope, req.Provider, req.Action, key, currency, LedgerEntry{
		ReservationID: reservationID, Reserved: reservedAmount, Estimated: estimate, Currency: currency,
		Actual: outcome.Cost, CostSource: costSource(outcome),
	})
	if err != nil {
		return Result{}, err
	}
	result := BuildResult(req, outcome, observedBefore)
	result.Cost = costView(currency, entry)
	if outcome.Cacheable {
		s.writeCache(ctx, req.Scope, req.Provider, req.Action, key, outcome)
	}
	return result, nil
}

func (s *Service) cachedResult(ctx context.Context, req Request, key string, cached *CachedPayload, savedAt time.Time) (Result, error) {
	currency := cached.Currency
	if currency == "" {
		currency = req.Currency
	}
	entry, err := s.meter.Settle(ctx, req.Scope, req.Provider, req.Action, key, currency, LedgerEntry{
		Currency:   currency,
		CostSource: CostSourceCached,
		CacheHit:   true,
	})
	if err != nil {
		return Result{}, err
	}
	outcome := Outcome{
		Rows:     cached.Rows,
		Cost:     cached.Cost,
		Currency: currency,
		Partial:  cached.Partial,
		Missed:   cached.Missed,
		NoData:   cached.NoData,
		Extra:    cached.Extra,
	}
	result := BuildResult(req, outcome, savedAt)
	result.Cost = costView(currency, entry)
	result.Cost.Actual = "0"
	result.Cost.Source = CostSourceCached
	result.Cost.Unknown = false
	result.Cache = true
	result.SavedAt = savedAt.UTC().Format(time.RFC3339)
	result.Notes = append(result.Notes, "命中缓存，本次不重复计费")
	return result, nil
}

func costView(currency string, entry LedgerEntry) *Cost {
	return &Cost{
		Currency:  currency,
		Estimated: entry.Estimated,
		Reserved:  entry.Reserved,
		Actual:    entry.Actual,
		Source:    entry.CostSource,
		Unknown:   entry.Actual == "",
	}
}

func costSource(outcome Outcome) string {
	if outcome.Cost == "" {
		return CostSourceUnknown
	}
	return CostSourceEndpoint
}

func currencyOf(outcome Outcome, fallback string) string {
	if outcome.Currency != "" {
		return outcome.Currency
	}
	if fallback != "" {
		return fallback
	}
	return "USD"
}

func (s *Service) writeCache(ctx context.Context, scope contracts.Scope, provider, action, key string, outcome Outcome) {
	if !outcome.Cacheable {
		return
	}
	payload := CachedPayload{
		Rows:     outcome.Rows,
		Cost:     outcome.Cost,
		Currency: outcome.Currency,
		Partial:  outcome.Partial,
		Missed:   outcome.Missed,
		NoData:   outcome.NoData,
		Extra:    outcome.Extra,
	}
	_ = s.meter.WriteCache(ctx, scope, provider, action, key, payload, outcome.Currency, outcome.Cost, s.cacheTTL)
}

// BuildResult 把提供方结果规范化为可保存的结果；桌面研究存储复用它。
func BuildResult(req Request, outcome Outcome, observedAt time.Time) Result {
	rows := outcome.Rows
	if rows == nil {
		rows = []map[string]any{}
	}
	for _, row := range rows {
		annotateRow(row, req)
	}
	notes := outcome.Warnings
	if req.Provider == ProviderAhrefs && req.Language == "" {
		// Ahrefs 按国家查询，不提供语言参数；显式说明而不是留空当缺失。
		notes = append(notes, "Ahrefs 按国家查询，不提供语言参数")
	}
	return Result{
		Provider:   req.Provider,
		Action:     req.Action,
		Target:     req.Target,
		Scope:      scopeOrEmpty(req),
		Country:    req.Country,
		Language:   req.Language,
		Device:     req.Device,
		ObservedAt: observedAt,
		Missing:    unionMissing(outcome.Missed, outcome.NoData),
		Rows:       rows,
		Cost:       &Cost{Currency: currencyOf(outcome, req.Currency), Actual: outcome.Cost, Source: costSource(outcome), Unknown: outcome.Cost == ""},
		Partial:    outcome.Partial,
		Notes:      notes,
	}
}

// annotateRow 统一补齐提供方、国家、语言、设备字段。
// search_volume 为 null 时改为 unknown；显式 0 保持不变。
func annotateRow(row map[string]any, req Request) {
	if row == nil {
		return
	}
	setIfAbsent(row, "provider", req.Provider)
	setIfAbsent(row, "country", req.Country)
	if req.Language != "" {
		setIfAbsent(row, "language", req.Language)
	}
	if req.Device != "" {
		setIfAbsent(row, "device", req.Device)
	}
	for _, key := range []string{"search_volume", "volume"} {
		if value, present := row[key]; present && value == nil {
			row[key] = "unknown"
		}
	}
}

func setIfAbsent(row map[string]any, key string, value any) {
	if value == nil {
		return
	}
	if _, present := row[key]; present {
		return
	}
	row[key] = value
}

func unionMissing(missed, noData []string) []string {
	seen := make(map[string]struct{}, len(missed)+len(noData))
	out := make([]string, 0, len(missed)+len(noData))
	for _, list := range [][]string{missed, noData} {
		for _, value := range list {
			if value == "" {
				continue
			}
			if _, ok := seen[value]; ok {
				continue
			}
			seen[value] = struct{}{}
			out = append(out, value)
		}
	}
	return out
}

func scopeOrEmpty(req Request) string {
	if req.ScopeMode != "" {
		return req.ScopeMode
	}
	if req.Target != "" {
		return ResolveScope(req.Target, "")
	}
	return ""
}

func metadataFor(req Request, outcome Outcome) map[string]any {
	return map[string]any{
		"provider":   req.Provider,
		"country":    req.Country,
		"language":   req.Language,
		"device":     req.Device,
		"target":     req.Target,
		"scope":      req.ScopeMode,
		"keywords":   req.Keywords,
		"currency":   req.Currency,
		"requestKey": CacheKey(req),
		"extra":      outcome.Extra,
	}
}

func mergeMetadata(base map[string]any, extra map[string]any) map[string]any {
	out := make(map[string]any, len(base)+1)
	for key, value := range base {
		out[key] = value
	}
	if len(extra) > 0 {
		out["extra"] = extra
	}
	return out
}

// RawResult 把结果序列化为 JSON，便于 Dispatcher 适配。
func (r Result) RawResult() (json.RawMessage, error) {
	return json.Marshal(r)
}
