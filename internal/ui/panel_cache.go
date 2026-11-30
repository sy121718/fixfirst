package ui

import "time"

// panelCache 缓存面板的只读快照：进入面板时失效，面板内重绘复用，
// 超过 TTL 后重读。数据只在 UI 线程访问，不需要加锁。
type panelCache[T any] struct {
	value  T
	at     time.Time
	loaded bool
	status LoadStatus
	err    error
}

// panelCacheTTL 是本机只读数据的重读周期；面板内交互不会比这更频繁地改变磁盘内容。
const panelCacheTTL = 15 * time.Second

// get 在缓存有效时直接返回，否则调用 load 读取一次。
func (p *panelCache[T]) get(now time.Time, load func() (T, LoadStatus, error)) (T, LoadStatus, error) {
	if p.loaded && now.Sub(p.at) < panelCacheTTL {
		return p.value, p.status, p.err
	}
	value, status, err := load()
	p.value, p.at, p.loaded = value, now, true
	p.status, p.err = status, err
	return value, status, err
}

// invalidate 让下一次绘制重新读取。
func (p *panelCache[T]) invalidate() { p.loaded = false }
