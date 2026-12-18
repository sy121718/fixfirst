package imbot

import (
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"time"
)

// HistoryEntry 是一条精简后的 IM 对话记录。
type HistoryEntry struct {
	Role      string
	Content   string
	CreatedAt time.Time
}

const maxHistoryContentRunes = 4000

// HistoryStore 管理每个 IM 会话的当前活动站点和最近对话历史。
// 传入 nil db 时退化为纯内存存储，便于测试和无库降级。
type HistoryStore struct {
	db      *sql.DB
	mu      sync.RWMutex
	sites   map[string]string
	msgs    map[string][]HistoryEntry
	maxKeep int
}

// OpenHistoryStore 初始化 IM 会话存储；db 可为 nil。
func OpenHistoryStore(db *sql.DB) (*HistoryStore, error) {
	s := &HistoryStore{
		db:      db,
		sites:   make(map[string]string),
		msgs:    make(map[string][]HistoryEntry),
		maxKeep: 40,
	}
	if db != nil {
		stmts := []string{
			`CREATE TABLE IF NOT EXISTS imbot_sessions (
				session_key TEXT PRIMARY KEY,
				active_site TEXT NOT NULL DEFAULT '',
				updated_at INTEGER NOT NULL
			)`,
			`CREATE TABLE IF NOT EXISTS imbot_messages (
				id INTEGER PRIMARY KEY AUTOINCREMENT,
				session_key TEXT NOT NULL,
				role TEXT NOT NULL,
				content TEXT NOT NULL,
				created_at INTEGER NOT NULL
			)`,
			`CREATE INDEX IF NOT EXISTS imbot_messages_session ON imbot_messages(session_key, id DESC)`,
		}
		for _, stmt := range stmts {
			if _, err := db.Exec(stmt); err != nil {
				return nil, fmt.Errorf("初始化机器人会话表失败: %w", err)
			}
		}
	}
	return s, nil
}

// SessionKey 返回稳定的平台+会话键。
func SessionKey(platform Platform, chatID string) string {
	return string(platform) + ":" + strings.TrimSpace(chatID)
}

// GetActiveSite 读取会话绑定的当前站点。
func (s *HistoryStore) GetActiveSite(sessionKey string) string {
	if s == nil || sessionKey == "" {
		return ""
	}
	if s.db == nil {
		s.mu.RLock()
		defer s.mu.RUnlock()
		return s.sites[sessionKey]
	}
	var site string
	err := s.db.QueryRow(`SELECT active_site FROM imbot_sessions WHERE session_key = ?`, sessionKey).Scan(&site)
	if err != nil {
		return ""
	}
	return site
}

// SetActiveSite 保存会话的活动站点。
func (s *HistoryStore) SetActiveSite(sessionKey, site string) error {
	if s == nil || sessionKey == "" {
		return nil
	}
	site = strings.TrimSpace(site)
	if s.db == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.sites[sessionKey] = site
		return nil
	}
	_, err := s.db.Exec(
		`INSERT INTO imbot_sessions(session_key, active_site, updated_at) VALUES(?, ?, ?)
		 ON CONFLICT(session_key) DO UPDATE SET active_site = excluded.active_site, updated_at = excluded.updated_at`,
		sessionKey, site, time.Now().UTC().Unix(),
	)
	return err
}

// Append 追加一条消息记录。
func (s *HistoryStore) Append(sessionKey, role, content string) error {
	if s == nil || sessionKey == "" {
		return nil
	}
	content = clipRunes(strings.TrimSpace(content), maxHistoryContentRunes)
	if content == "" {
		return nil
	}
	now := time.Now().UTC()
	if s.db == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		list := append(s.msgs[sessionKey], HistoryEntry{Role: role, Content: content, CreatedAt: now})
		if len(list) > s.maxKeep {
			list = list[len(list)-s.maxKeep:]
		}
		s.msgs[sessionKey] = list
		return nil
	}
	_, err := s.db.Exec(
		`INSERT INTO imbot_messages(session_key, role, content, created_at) VALUES(?, ?, ?, ?)`,
		sessionKey, role, content, now.Unix(),
	)
	if err != nil {
		return err
	}
	_, _ = s.db.Exec(
		`DELETE FROM imbot_messages WHERE session_key = ? AND id NOT IN (
			SELECT id FROM imbot_messages WHERE session_key = ? ORDER BY id DESC LIMIT ?
		)`,
		sessionKey, sessionKey, s.maxKeep,
	)
	return nil
}

// Recent 按时间正序返回最近 limit 条对话消息。
func (s *HistoryStore) Recent(sessionKey string, limit int) []HistoryEntry {
	if s == nil || sessionKey == "" || limit <= 0 {
		return nil
	}
	if s.db == nil {
		s.mu.RLock()
		defer s.mu.RUnlock()
		list := s.msgs[sessionKey]
		if len(list) > limit {
			list = list[len(list)-limit:]
		}
		out := make([]HistoryEntry, len(list))
		copy(out, list)
		return out
	}
	rows, err := s.db.Query(
		`SELECT role, content, created_at FROM imbot_messages WHERE session_key = ? ORDER BY id DESC LIMIT ?`,
		sessionKey, limit,
	)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var rev []HistoryEntry
	for rows.Next() {
		var role, content string
		var ts int64
		if err := rows.Scan(&role, &content, &ts); err != nil {
			continue
		}
		rev = append(rev, HistoryEntry{
			Role:      role,
			Content:   content,
			CreatedAt: time.Unix(ts, 0).UTC(),
		})
	}
	out := make([]HistoryEntry, len(rev))
	for i := range rev {
		out[i] = rev[len(rev)-1-i]
	}
	return out
}

// Clear 清空指定会话的对话历史（保留当前选中站点）。
func (s *HistoryStore) Clear(sessionKey string) error {
	if s == nil || sessionKey == "" {
		return nil
	}
	if s.db == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.msgs, sessionKey)
		return nil
	}
	_, err := s.db.Exec(`DELETE FROM imbot_messages WHERE session_key = ?`, sessionKey)
	return err
}

func clipRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max-1]) + "…"
}
