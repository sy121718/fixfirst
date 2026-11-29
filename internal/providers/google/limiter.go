package google

import (
	"context"
	"errors"
	"sync"
	"time"
)

// ErrLimited 表示出站请求超过当前资源的配额窗口。
var ErrLimited = errors.New("gsc: 请求超出配额窗口")

// Limiter 是按资源键隔离的滑动窗口限流器。
// 用于 GSC 出站请求：同一站点共享配额，不同站点互不干扰。
type Limiter struct {
	mu     sync.Mutex
	limit  int
	window time.Duration
	now    func() time.Time
	keys   map[string][]time.Time
}

// NewLimiter 创建限流器。limit 为窗口内允许的最大请求数。
func NewLimiter(limit int, window time.Duration, now func() time.Time) *Limiter {
	if now == nil {
		now = time.Now
	}
	return &Limiter{
		limit:  limit,
		window: window,
		now:    now,
		keys:   make(map[string][]time.Time),
	}
}

// Acquire 尝试为资源键获取一个配额位。context 取消时立即返回。
func (l *Limiter) Acquire(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	cutoff := now.Add(-l.window)
	times := l.keys[key]
	kept := times[:0]
	for _, t := range times {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= l.limit {
		l.keys[key] = kept
		return ErrLimited
	}
	l.keys[key] = append(kept, now)
	return nil
}

// call 是一次进行中的调用。
type call[T any] struct {
	done chan struct{}
	val  T
	err  error
}

// CallGroup 合并相同键的并发调用，避免重复打上游 API。
type CallGroup[T any] struct {
	mu    sync.Mutex
	calls map[string]*call[T]
}

// NewCallGroup 创建并发调用合并器。
func NewCallGroup[T any]() *CallGroup[T] {
	return &CallGroup[T]{calls: make(map[string]*call[T])}
}

// Do 保证相同键的并发调用只执行一次 fn，所有调用方共享结果。
func (g *CallGroup[T]) Do(key string, fn func() (T, error)) (T, error) {
	g.mu.Lock()
	if existing, ok := g.calls[key]; ok {
		g.mu.Unlock()
		<-existing.done
		return existing.val, existing.err
	}
	c := &call[T]{done: make(chan struct{})}
	g.calls[key] = c
	g.mu.Unlock()

	c.val, c.err = fn()

	g.mu.Lock()
	delete(g.calls, key)
	g.mu.Unlock()
	close(c.done)
	return c.val, c.err
}
