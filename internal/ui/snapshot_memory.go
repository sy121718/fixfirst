package ui

import (
	"context"
	"strings"
	"time"

	"mygo-seo/internal/memory"
)

const (
	// memoryHitLimit 是一次召回取回的条数上限，与界面一屏展示数量一致。
	memoryHitLimit = 30
	// memoryDebounce 是记忆搜索的输入防抖窗口：连续击键只产生最后一次召回。
	memoryDebounce = 150 * time.Millisecond
)

// memorySnapshot 是按当前查询词召回的记忆条目。
type memorySnapshot struct {
	hits []memory.Hit
}

// memorySearchKey 把查询词编码成快照 key。
//
// 只取去空白后的词：多敲一个空格不该触发一次 SQLite 召回，也不该把已经在
// 显示的同一份结果清空重来。
func memorySearchKey(query string) string {
	return "q:" + strings.TrimSpace(query)
}

// loadMemory 在后台召回本地记忆，不碰 *ui.Context。
//
// 防抖只作用于非空查询：空查询是"刚打开面板"，不是击键，立即给出结果；
// 非空查询先等一个静默窗口，把连续输入合并成最后一次召回。
func (s *Shell) loadMemory(ctx context.Context, key, query string) (memorySnapshot, error) {
	if query != "" {
		select {
		case <-time.After(memoryDebounce):
		case <-ctx.Done():
			return memorySnapshot{}, ctx.Err()
		}
		// 静默窗口结束时查询又变了：这次召回已经没有意义。回包本来就会被代际
		// 令牌丢弃，这里提前返回只是让下一帧立刻用新 key 重新加载，不去白跑
		// 一次本地检索。
		if !s.memoryKeyIs(key) {
			return memorySnapshot{}, nil
		}
	}
	if s.dep.Memory == nil {
		return memorySnapshot{}, nil
	}
	return memorySnapshot{hits: s.dep.Memory.Search(query, memoryHitLimit)}, nil
}

// memoryKeyIs 报告快照当前 key 是否仍是这一个（同包直接读快照字段）。
func (s *Shell) memoryKeyIs(key string) bool {
	s.memSnap.mu.Lock()
	defer s.memSnap.mu.Unlock()
	return s.memSnap.key == key
}
