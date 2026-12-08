package ui

import (
	"context"
	"fmt"
	"sync"

	"github.com/egoist/mygo/ui"
)

// snapshotState 是面板只读数据的通用异步快照容器。
//
// 之所以需要它：Shell.Render 每帧都会跑一遍 render* 入口，任何一次同步
// SQLite 查询、读盘或大对象 json.Unmarshal 都会直接变成帧时间。快照把
// "取数"整体搬到后台 goroutine，界面线程只做一次加锁拷贝。
//
// 并发契约：
//   - 界面线程只经 peek/busy 读取，零 I/O、零查询；
//   - 后台 goroutine 由 snapshotRefresh 驱动，全程不持有 *ui.Context，
//     结束时只调用 c.Invalidate() 请求重绘；
//   - 所有字段由 mu 保护，界面线程与后台 goroutine 可同时访问；
//   - token 是代际令牌，任何"更晚的决定"（换 key、手动失效）都会递增它，
//     在飞的旧回包比对失败即被丢弃，永不写回。
type snapshotState[T any] struct {
	mu      sync.Mutex
	value   T
	status  LoadStatus
	errText string
	token   uint64
	loading bool
	loaded  bool
	key     string
}

// peek 返回当前快照：故意不返回最新数据，只返回"已经就绪的那一份"。
//
// 语义：
//   - 已成功加载过：返回上次结果与状态，第三项可能带"上次刷新失败"的原因
//     （保留旧值的同时不隐藏错误）；
//   - 从未成功且有错误：返回 StatusError 与错误文本；
//   - 其余（首次加载中、刚失效）：返回 StatusLoading。
//
// 返回值里的 T 在切站后为零值，面板应把"零值 + StatusLoading"当作加载态。
func (st *snapshotState[T]) peek() (T, LoadStatus, string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.loaded {
		return st.value, st.status, st.errText
	}
	if st.errText != "" {
		return st.value, StatusError, st.errText
	}
	return st.value, StatusLoading, ""
}

// busy 报告是否有后台加载在飞，用于"有旧值先展示旧值 + 刷新提示"。
func (st *snapshotState[T]) busy() bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.loading
}

// invalidate 使快照失效：下一次 snapshotRefresh 会重新后台加载。
//
// 已加载的值保留下来继续显示（stale-while-revalidate），但 loaded 复位并
// 递增代际令牌：失效之前发出的回包即使后到，也写不回这份被作废的状态。
func (st *snapshotState[T]) invalidate() {
	st.mu.Lock()
	st.loaded = false
	st.token++
	st.mu.Unlock()
}

// snapshotRefresh 在需要时启动至多一个后台加载。
//
// 触发条件：从未加载成功，或 key 变化（例如切站/切知识库）。手动失效后再
// 进入面板同样命中（invalidate 把 loaded 复位）。已有加载在飞时绝不重复
// 启动，只更新 key 并作废旧代际。
//
// 这是包级泛型函数而不是 *Shell 方法：Go 的方法不能自带类型参数。
// s 目前只用于入口自检（nil 安全）；所有可变状态都在 st 内，便于单测直接
// 构造 snapshotState 而不必搭整个 Shell。
func snapshotRefresh[T any](s *Shell, c *ui.Context, st *snapshotState[T], key string, load func(context.Context) (T, error)) {
	if s == nil || st == nil || load == nil {
		return
	}

	st.mu.Lock()
	keyChanged := st.key != key
	if keyChanged {
		// 换 key：旧快照不属于新作用域，立刻丢弃，避免切站后闪出上一站数据。
		var zero T
		st.value = zero
		st.loaded = false
		st.errText = ""
		st.status = StatusLoading
		st.key = key
		st.token++ // 作废在飞的旧代际
	}
	if st.loading {
		// 已有加载在飞：不得重复启动。若刚才换了 key，旧回包会因令牌不匹配
		// 被丢弃，它收尾时调用的 Invalidate 会让下一帧用新 key 重新加载。
		st.mu.Unlock()
		return
	}
	if !keyChanged && st.loaded {
		st.mu.Unlock()
		return
	}
	st.token++
	token := st.token
	st.loading = true
	st.status = StatusLoading
	st.mu.Unlock()

	go func() {
		var (
			value T
			err   error
		)
		// 单独一层 recover：load 内部 panic 既不能带崩进程，也不能让 loading
		// 永久卡在 true（那等于该面板此后永远不再刷新）。
		func() {
			defer func() {
				if r := recover(); r != nil {
					err = fmt.Errorf("快照加载 panic: %v", r)
				}
			}()
			value, err = load(context.Background())
		}()

		st.mu.Lock()
		// 只有代际令牌未被更新时才写回：迟到的回包不得覆盖新站点/新视图。
		if st.token == token {
			if err != nil {
				// 失败不静默：错误留在快照里，已就绪的旧值继续展示。
				st.errText = err.Error()
				st.status = StatusError
			} else {
				st.value = value
				st.loaded = true
				st.errText = ""
				st.status = StatusReady
			}
		}
		// 同一时刻至多一个 goroutine 在飞（loading 门控），所以这里无条件复位
		// 只会复位自己这一次加载；被作废的代际也必须复位，否则面板永久卡住。
		st.loading = false
		st.mu.Unlock()

		if c != nil {
			c.Invalidate()
		}
	}()
}

// 后续面板接入示例（以排名页为例；字段由各面板自己的 snapshot_*.go 填充）。
//
// 注意：示意里的数据源调用一律照抄真实接口签名，不要写成"带 ctx 返回 error"
// 的假想形态——本项目里多数只读源是同步的、无 ctx、单返回值（例如
// RankSource.ListKeywords(siteKey string) []rank.Keyword、
// MemorySource.Search(query string, limit int) []memory.Hit）。它们之所以能
// 留在项目里，正因为被搬到本骨架的后台 goroutine 执行，而不是在 render 里同步跑；
// 需要 ctx 的源（如 DocumentSource.List(ctx, siteKey, kbID, category)）直接
// 使用 load 拿到的 ctx。
//
//	// loadRankings 只做取数：不碰 *ui.Context，也不读写界面状态。
//	func (s *Shell) loadRankings(ctx context.Context, siteKey string) (rankingsSnapshot, error) {
//		keywords := s.dep.Rankings.ListKeywords(siteKey) // 同步接口，允许在这里阻塞
//		var pairs map[string][2]rank.Check
//		if src, ok := s.dep.Rankings.(RankPairsSource); ok {
//			pairs = src.RecentPairs(siteKey)
//		}
//		return rankingsSnapshot{keywords: keywords, pairs: pairs}, nil
//	}
//
//	// renderRankings：零 I/O。首帧触发一次后台加载，之后每帧只读内存。
//	siteKey := s.currentSite.Key
//	snapshotRefresh(s, c, &s.rankingsSnap, siteKey, func(ctx context.Context) (rankingsSnapshot, error) {
//		return s.loadRankings(ctx, siteKey)
//	})
//	v, st, errText := s.rankingsSnap.peek()
//	switch st {
//	case StatusLoading:
//		emptyState(c, t, StatusLoading, "正在读取关键词", "后台读取完成后自动更新。", nil)
//		return
//	case StatusError:
//		emptyState(c, t, StatusError, "关键词加载失败", errText, func() {
//			if ui.Button(c, "重试").Clicked() {
//				s.rankingsSnap.invalidate()
//			}
//		})
//		return
//	}
//	renderRankTable(c, s, t, v.keywords, v.pairs) // 真实签名：整表一次绘制
//	if s.rankingsSnap.busy() {
//		ui.Text(c, "正在刷新…").FontSize(11).TextColor(t.TextMuted)
//	}
//
//	// 写操作（新增/删除关键词、付费检查完成）之后使其失效，下一帧自动重载：
//	s.rankingsSnap.invalidate()
//
// 其余面板同理，只需换 key 与 load：
//   - 站点组合页：key = currentOverviewGrant()（授权/账号隔离），load 读 Sites.ListSites。
//   - 自动化/警报页：key 取站点授权串，load 里调 Automation.Presets/List/ListSchedules。
//   - 知识库页：key = siteKey+"|"+kbID，load 里调 Documents.List(ctx, ...) 与 Wiki(ctx, ...)。
//   - 记忆页：key = memoryQuery，load 里调 Memory.Search(query, 30)。
