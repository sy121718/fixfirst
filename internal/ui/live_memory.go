package ui

import (
	"sync"

	"mygo-seo/internal/automation"
	"mygo-seo/internal/knowledgepack"
	"mygo-seo/internal/localcfg"
	"mygo-seo/internal/localdb"
	"mygo-seo/internal/memory"
)

// LiveMemory 使用本机 memory.json 做资料与任务记忆召回。
type LiveMemory struct {
	mu    sync.Mutex
	store *memory.Store
	err   error
	// 读路径用独立只读池，写路径仍走单写连接。
	readStore *memory.Store
	readErr   error
}

// NewLiveMemory 创建本地记忆来源。
func NewLiveMemory() *LiveMemory { return &LiveMemory{} }

func (l *LiveMemory) storeOrError() (*memory.Store, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.store != nil {
		return l.store, nil
	}
	if l.err != nil {
		return nil, l.err
	}
	storeCfg, err := localcfg.Open()
	if err != nil {
		l.err = err
		return nil, err
	}
	db, err := localdb.OpenDefault()
	if err != nil {
		l.err = err
		return nil, err
	}
	store, err := memory.OpenSQLite(db, storeCfg.Path("memory.json"))
	if err != nil {
		l.err = err
		return nil, err
	}
	// 内置 SEO 规范幂等写入记忆库；失败不阻塞用户自己的笔记。
	_, _ = store.Seed(knowledgepack.Entries())
	l.store = store
	return store, nil
}

// readStoreOrError 返回只读记忆句柄；显式注入的 store 优先，不得越过它开默认库。
func (l *LiveMemory) readStoreOrError() (*memory.Store, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.store != nil {
		return l.store, nil
	}
	if l.readStore != nil {
		return l.readStore, nil
	}
	if l.readErr != nil {
		return nil, l.readErr
	}
	db, err := localdb.OpenReadOnlyDefault()
	if err != nil {
		l.readErr = err
		return nil, err
	}
	// 只读池上跳过旧 JSON 导入；向量回填内部吞掉写入失败，不影响召回。
	store, err := memory.OpenSQLite(db, "")
	if err != nil {
		l.readErr = err
		return nil, err
	}
	l.readStore = store
	return store, nil
}

// Search 按关键词召回。
func (l *LiveMemory) Search(query string, limit int) []memory.Hit {
	store, err := l.readStoreOrError()
	if err != nil {
		return nil
	}
	return store.Search(query, limit)
}

// Add 新增一条记忆。
func (l *LiveMemory) Add(entry memory.Entry) (memory.Entry, bool, error) {
	store, err := l.storeOrError()
	if err != nil {
		return memory.Entry{}, false, err
	}
	return store.Add(entry)
}

// SyncTasks 把已完成任务沉淀为记忆。
func (l *LiveMemory) SyncTasks(tasks []automation.Task) (int, error) {
	store, err := l.storeOrError()
	if err != nil {
		return 0, err
	}
	added := 0
	for _, task := range tasks {
		entry, ok := memory.EntryFromTask(task)
		if !ok {
			continue
		}
		if _, created, err := store.Add(entry); err != nil {
			return added, err
		} else if created {
			added++
		}
	}
	return added, nil
}
