package ui

import (
	"sync"
	"time"
)

// panelCache 缓存面板的只读快照：进入面板时失效，面板内重绘复用，
// 超过 TTL 后重读。读取在后台 goroutine 中进行，UI 线程只做有界等待，
// 因此慢磁盘不会冻结窗口；跨线程访问由 mu 保护。
type panelCache[T any] struct {
	mu     sync.Mutex
	value  T
	at     time.Time
	loaded bool
	status LoadStatus
	err    error
	// loading 表示已有后台读取在途；token 使 invalidate 之后的迟到回包失效。
	// waited 记录本轮加载是否已在 UI 线程上等待过：只有触发加载的那一帧
	// 有界等待一次，之后的重绘只做非阻塞收取，避免每帧再等 panelFirstWait。
	loading bool
	waited  bool
	token   uint64
	wait    chan struct{}
}

// panelCacheTTL 是本机只读数据的重读周期；面板内交互不会比这更频繁地改变磁盘内容。
const panelCacheTTL = 15 * time.Second

// panelFirstWait 是首帧/失效后在 UI 线程上的最长等待。
// 本机快照通常在毫秒级完成，短等待让第一帧就有内容；超过上限即转后台，
// 由重绘回调刷新，窗口线程不再等磁盘。
const panelFirstWait = 200 * time.Millisecond

// panelSnapshot 是一次面板读取的结果。HasValue=false 表示从未取得过快照，
// 调用方应显示加载态或错误态，而不是把零值当作真实数据。
type panelSnapshot[T any] struct {
	Value    T
	Status   LoadStatus
	Err      error
	HasValue bool
	Stale    bool // 快照已过期或正在后台刷新。
}

// get 在缓存有效时直接返回，否则同步调用 load 读取一次。
// 面板渲染走 load；get 保留给必须同步取值的调用点与测试。
func (p *panelCache[T]) get(now time.Time, load func() (T, LoadStatus, error)) (T, LoadStatus, error) {
	p.mu.Lock()
	if p.loaded && now.Sub(p.at) < panelCacheTTL {
		value, status, err := p.value, p.status, p.err
		p.mu.Unlock()
		return value, status, err
	}
	p.mu.Unlock()
	value, status, err := load()
	p.mu.Lock()
	p.value, p.at, p.loaded = value, now, true
	p.status, p.err = status, err
	p.mu.Unlock()
	return value, status, err
}

// load 返回当前快照，并在缓存失效时于后台刷新。
// 有旧值时先展示旧值并标记 Stale；没有旧值时由调用方展示加载态，
// 刷新失败时快照带着错误返回，不会被伪装成空数据。
func (p *panelCache[T]) load(now time.Time, fetch func() (T, LoadStatus, error), done func()) panelSnapshot[T] {
	p.mu.Lock()
	if p.loaded && now.Sub(p.at) < panelCacheTTL {
		snapshot := p.snapshotLocked(now)
		p.mu.Unlock()
		return snapshot
	}
	// stale-while-revalidate：已有旧值时立即返回旧值，刷新完全交给后台。
	hasValue := p.loaded
	if !p.loading {
		p.token++
		token := p.token
		wait := make(chan struct{})
		p.loading, p.wait, p.waited = true, wait, false
		go func() {
			value, status, err := fetch()
			p.mu.Lock()
			// invalidate 之后到达的回包不得覆盖新一轮读取。
			if token == p.token {
				p.value, p.at, p.loaded = value, time.Now(), true
				p.status, p.err = status, err
			}
			p.loading = false
			p.mu.Unlock()
			close(wait)
			if done != nil {
				done()
			}
		}()
	}
	wait := p.wait
	// 只有"没有旧值 + 本轮还没等过"的那一帧才在 UI 线程上有界等待。
	shouldWait := !hasValue && !p.waited
	if shouldWait {
		p.waited = true
	}
	p.mu.Unlock()

	if shouldWait {
		// 首帧有界等待：命中本机快照时第一帧即完整，超出上限就交给后台重绘。
		timer := time.NewTimer(panelFirstWait)
		defer timer.Stop()
		select {
		case <-wait:
		case <-timer.C:
		}
	} else {
		// 非阻塞收取：加载已完成就顺手用上，否则立即返回加载态/旧值。
		select {
		case <-wait:
		default:
		}
	}
	p.mu.Lock()
	snapshot := p.snapshotLocked(time.Now())
	p.mu.Unlock()
	return snapshot
}

// snapshotLocked 组装当前快照；调用方必须持有 p.mu。
func (p *panelCache[T]) snapshotLocked(now time.Time) panelSnapshot[T] {
	snapshot := panelSnapshot[T]{Value: p.value, Status: p.status, Err: p.err, HasValue: p.loaded}
	if p.loaded && now.Sub(p.at) >= panelCacheTTL {
		snapshot.Stale = true
	}
	if p.loading {
		snapshot.Stale = true
	}
	return snapshot
}

// invalidate 作废当前快照与在途读取，让下一次绘制重新读取。
func (p *panelCache[T]) invalidate() {
	p.mu.Lock()
	p.loaded, p.loading, p.wait, p.waited = false, false, nil, false
	p.token++
	p.mu.Unlock()
}
