package agent

import (
	"context"
	"fmt"
	"sync"
	"time"

	"mygo-seo/internal/contracts"
)

// 熔断冷却阶梯：首次故障冷却 1 分钟，第二次 5 分钟，之后固定 30 分钟。
// 限流通常很快恢复；持续失败的配置不应每一轮都被探测。
var defaultCooldownLadder = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute}

// softTripAfter 是连续瞬时故障触发熔断的阈值；确定性故障首次即熔断。
const softTripAfter = 3

// HealthState 是一个模型 profile 的熔断状态。
type HealthState struct {
	// Fails 是连续故障计数，成功调用后清零。
	Fails int
	// Trips 是累计熔断次数，用于选择冷却时长。
	Trips int
	// OpenUntil 是冷却结束时间；零值或已过期表示可用。
	OpenUntil time.Time
	// LastError 是最近一次故障摘要。
	LastError string
	// LastAt 是最近一次故障时间。
	LastAt time.Time
}

// Open 报告该配置是否仍在冷却中。
func (s HealthState) Open(now time.Time) bool {
	return now.Before(s.OpenUntil)
}

// HealthRegistry 是进程级熔断状态表，键为 profile ID。
// 它跨 Pool 实例存活，替换模型配置不会清空已经学到的故障事实。
type HealthRegistry struct {
	mu       sync.Mutex
	states   map[int64]*HealthState
	soft     int
	cooldown time.Duration
}

// NewHealthRegistry 创建空的健康状态表。
func NewHealthRegistry() *HealthRegistry {
	return &HealthRegistry{states: make(map[int64]*HealthState)}
}

// SetPolicy 覆盖阈值与固定冷却时长；0 表示使用内置默认。
func (r *HealthRegistry) SetPolicy(softTrip int, cooldown time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.soft = softTrip
	r.cooldown = cooldown
}

// IsOpen 报告配置是否在冷却中。
func (r *HealthRegistry) IsOpen(id int64) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	state := r.states[id]
	return state != nil && state.Open(time.Now())
}

// Pass 记录一次成功，清空该配置的故障计数。
func (r *HealthRegistry) Pass(id int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.states, id)
}

// Trip 记录一次故障；hard 表示确定性故障（凭据失效等），首次即熔断。
// 返回本次调用是否恰好打开了熔断。
func (r *HealthRegistry) Trip(id int64, message string, hard bool) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	state := r.states[id]
	if state == nil {
		state = &HealthState{}
		r.states[id] = state
	}
	state.Fails++
	state.LastError = message
	state.LastAt = time.Now()

	softTrip := r.soft
	if softTrip == 0 {
		softTrip = softTripAfter
	}
	tripped := false
	if hard || (softTrip > 0 && state.Fails >= softTrip) {
		state.Trips++
		state.OpenUntil = time.Now().Add(r.coolFor(state.Trips))
		state.Fails = 0
		tripped = true
	}
	return tripped
}

// Reset 立即清除一个配置的熔断状态。
func (r *HealthRegistry) Reset(id int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.states, id)
}

// Snapshot 返回全部状态的副本。
func (r *HealthRegistry) Snapshot() map[int64]HealthState {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[int64]HealthState, len(r.states))
	for id, state := range r.states {
		out[id] = *state
	}
	return out
}

// coolFor 返回第 trips 次熔断的冷却时长。
func (r *HealthRegistry) coolFor(trips int) time.Duration {
	if r.cooldown > 0 {
		return r.cooldown
	}
	if trips >= 1 && trips <= len(defaultCooldownLadder) {
		return defaultCooldownLadder[trips-1]
	}
	return defaultCooldownLadder[len(defaultCooldownLadder)-1]
}

// Pool 在有序 profile 链上做故障转移。成员在构造后不可变，并发安全。
//
// 一条硬规则：一旦已经有事件送达调用方，就不再换配置重发，否则会重复输出、
// 污染对话历史。可故障转移的故障（余额、鉴权、限流、5xx）都发生在响应体读取前，
// 因此总落在安全窗口内。
type Pool struct {
	members []Profile
	health  *HealthRegistry
	rr      int
	mu      sync.Mutex
}

// NewPool 按链序构造模型池；空链返回 nil。
func NewPool(members []Profile, health *HealthRegistry) *Pool {
	if len(members) == 0 {
		return nil
	}
	if health == nil {
		health = NewHealthRegistry()
	}
	return &Pool{members: append([]Profile(nil), members...), health: health}
}

// Members 返回链序副本。
func (p *Pool) Members() []Profile {
	return append([]Profile(nil), p.members...)
}

// Health 返回共享健康状态表。
func (p *Pool) Health() *HealthRegistry { return p.health }

// Stream 在池上执行一次流式调用，必要时故障转移。
func (p *Pool) Stream(ctx context.Context, req ModelRequest, emit func(ModelEvent) error) error {
	if p == nil {
		return &contracts.Error{Code: CodeProviderUnavailable, Message: "没有可用的模型配置"}
	}
	order := p.order()
	var lastErr error
	for i, member := range order {
		emitted := false
		var failure error
		wrappedEmit := func(event ModelEvent) error {
			if event.Kind == EventTextDelta || event.Kind == EventToolCall {
				emitted = true
			}
			return emit(event)
		}
		err := member.Provider.Stream(ctx, req, wrappedEmit)
		if err == nil {
			p.health.Pass(member.ID)
			return nil
		}
		if emitted || !Failover(err) {
			// 已产生输出，或不可故障转移（取消/请求错误）：原样返回，不污染健康状态。
			if !emitted {
				p.health.Pass(member.ID)
			}
			return err
		}
		failure = err
		lastErr = err
		hard := ClassOf(err) == ClassAuth
		p.health.Trip(member.ID, trimError(failure), hard)
		if i+1 < len(order) {
			continue
		}
	}
	if lastErr == nil {
		lastErr = &contracts.Error{Code: CodeProviderUnavailable, Message: "没有可用的模型配置"}
	}
	return &contracts.Error{
		Code:      CodeProviderUnavailable,
		Message:   "所有模型配置均不可用: " + trimError(lastErr),
		Retryable: true,
		Details:   mustRaw(map[string]string{"lastError": trimError(lastErr)}),
	}
}

// order 返回本次尝试顺序：跳过冷却中的配置，并按优先级分组轮转领跑。
func (p *Pool) order() []Profile {
	available := make([]Profile, 0, len(p.members))
	for _, member := range p.members {
		if member.Provider == nil {
			continue
		}
		if p.health.IsOpen(member.ID) {
			continue
		}
		available = append(available, member)
	}
	if len(available) == 0 {
		// 全部冷却时探测链首，而不是直接失败或无限等待。
		head := p.members[0]
		if head.Provider == nil {
			return nil
		}
		return []Profile{head}
	}
	p.mu.Lock()
	offset := p.rr
	p.rr++
	p.mu.Unlock()
	return rotateByPriority(available, offset)
}

// rotateByPriority 在每个同优先级分组内轮转，避免同权重配置长期独占。
func rotateByPriority(in []Profile, offset int) []Profile {
	out := make([]Profile, 0, len(in))
	for i := 0; i < len(in); {
		j := i + 1
		for j < len(in) && in[j].Priority == in[i].Priority {
			j++
		}
		group := in[i:j]
		if len(group) > 1 {
			start := offset % len(group)
			for k := range group {
				out = append(out, group[(k+start)%len(group)])
			}
		} else {
			out = append(out, group...)
		}
		i = j
	}
	return out
}

// trimError 截断错误文本，避免把上游长响应塞进日志与事件。
func trimError(err error) string {
	if err == nil {
		return ""
	}
	text := err.Error()
	if len(text) > 300 {
		return text[:300] + "…"
	}
	return text
}

// NewProfiles 把 profile 配置按优先级降序排序；同优先级保持输入顺序。
func NewProfiles(profiles []Profile) []Profile {
	out := append([]Profile(nil), profiles...)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].Priority > out[j-1].Priority; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// ResetHealth 清除某个配置的熔断状态，供界面“立即恢复”使用。
func (p *Pool) ResetHealth(id int64) { p.health.Reset(id) }

// String 返回池成员的简要描述，便于诊断。
func (p *Pool) String() string {
	if p == nil {
		return "agent.Pool(nil)"
	}
	return fmt.Sprintf("agent.Pool(%d 个配置)", len(p.members))
}
