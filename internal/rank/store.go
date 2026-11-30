// Package rank 实现独立关键词的排名跟踪：关键词、位置历史与 SERP 检查。
package rank

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// Site 是排名跟踪的站点标识。
type Site struct {
	Key    string
	Domain string
	Label  string
}

// Keyword 是一个被跟踪的关键词。
type Keyword struct {
	ID        string    `json:"id"`
	SiteKey   string    `json:"siteKey"`
	SiteLabel string    `json:"siteLabel"`
	Domain    string    `json:"domain"`
	Phrase    string    `json:"phrase"`
	Country   string    `json:"country"`
	Device    string    `json:"device"`
	CreatedAt time.Time `json:"createdAt"`
}

// Check 是一次位置检查。
type Check struct {
	KeywordID string    `json:"keywordId"`
	At        time.Time `json:"at"`
	Position  int       `json:"position,omitempty"` // 0 表示未找到
	URL       string    `json:"url,omitempty"`
	Found     bool      `json:"found"`
	Cost      string    `json:"cost,omitempty"`
}

// Store 是本地排名跟踪存储。
type Store struct {
	mu       sync.Mutex
	path     string
	db       *sql.DB
	keywords []Keyword
	checks   []Check
	seq      int
}

// Open 读取排名跟踪文件。
func Open(path string) (*Store, error) {
	store := &Store{path: path}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return store, nil
		}
		return nil, err
	}
	var payload struct {
		Keywords []Keyword `json:"keywords"`
		Checks   []Check   `json:"checks"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("解析排名跟踪失败: %w", err)
	}
	store.keywords, store.checks = payload.Keywords, payload.Checks
	return store, nil
}

func (s *Store) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	payload := struct {
		Keywords []Keyword `json:"keywords"`
		Checks   []Check   `json:"checks"`
	}{Keywords: s.keywords, Checks: s.checks}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	temp := s.path + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(temp, s.path)
}

// AddKeyword 新增关键词；同站点、同短语、同市场与设备不重复。
func (s *Store) AddKeyword(kw Keyword) (Keyword, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		return s.addKeywordSQL(kw)
	}
	for _, existing := range s.keywords {
		if existing.SiteKey == kw.SiteKey && existing.Phrase == kw.Phrase &&
			existing.Country == kw.Country && existing.Device == kw.Device {
			return existing, false, nil
		}
	}
	s.seq++
	kw.ID = fmt.Sprintf("kw-%d-%d", time.Now().UnixNano(), s.seq)
	kw.CreatedAt = time.Now().UTC()
	if kw.Country == "" {
		kw.Country = "us"
	}
	if kw.Device == "" {
		kw.Device = "mobile"
	}
	s.keywords = append(s.keywords, kw)
	if err := s.saveLocked(); err != nil {
		s.keywords = s.keywords[:len(s.keywords)-1]
		return Keyword{}, false, err
	}
	return kw, true, nil
}

// ListKeywords 返回站点关键词。
func (s *Store) ListKeywords(siteKey string) []Keyword {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		return s.listKeywordsSQL(siteKey)
	}
	var out []Keyword
	for _, kw := range s.keywords {
		if kw.SiteKey == siteKey {
			out = append(out, kw)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

// RemoveKeyword 删除关键词及其历史。
func (s *Store) RemoveKeyword(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		return s.removeKeywordSQL(id)
	}
	for i, kw := range s.keywords {
		if kw.ID != id {
			continue
		}
		s.keywords = append(s.keywords[:i], s.keywords[i+1:]...)
		kept := s.checks[:0]
		for _, check := range s.checks {
			if check.KeywordID != id {
				kept = append(kept, check)
			}
		}
		s.checks = kept
		_ = s.saveLocked()
		return true
	}
	return false
}

// Latest 返回关键词最近一次检查。
func (s *Store) Latest(keywordID string) (Check, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		return s.latestCheckSQL(keywordID)
	}
	var latest Check
	for _, check := range s.checks {
		if check.KeywordID == keywordID && check.At.After(latest.At) {
			latest = check
		}
	}
	return latest, !latest.At.IsZero()
}

// Previous 返回上一次检查（用于变化）。
func (s *Store) Previous(keywordID string) (Check, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		return s.previousCheckSQL(keywordID)
	}
	var latest, previous Check
	for _, check := range s.checks {
		if check.KeywordID != keywordID {
			continue
		}
		if check.At.After(latest.At) {
			previous = latest
			latest = check
		} else if check.At.After(previous.At) {
			previous = check
		}
	}
	return previous, !previous.At.IsZero()
}

// RecentPairs 一次返回该站每个关键词最近两次检查（最新、上次）。
// 文件存储按检查时间归并；数据库存储用窗口查询替代逐词 N+1。
func (s *Store) RecentPairs(siteKey string) map[string][2]Check {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		return s.recentPairsSQL(siteKey)
	}
	ids := make(map[string]bool)
	for _, kw := range s.keywords {
		if kw.SiteKey == siteKey {
			ids[kw.ID] = true
		}
	}
	byID := make(map[string][]Check)
	for _, check := range s.checks {
		if ids[check.KeywordID] {
			byID[check.KeywordID] = append(byID[check.KeywordID], check)
		}
	}
	out := make(map[string][2]Check, len(ids))
	for id, checks := range byID {
		sort.SliceStable(checks, func(i, j int) bool { return checks[i].At.After(checks[j].At) })
		pair := [2]Check{checks[0], Check{}}
		if len(checks) > 1 {
			pair[1] = checks[1]
		}
		out[id] = pair
	}
	return out
}

// History 返回关键词最近 n 次检查，最新在前。
func (s *Store) History(keywordID string, n int) []Check {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		return s.historySQL(keywordID, n)
	}
	var out []Check
	for _, check := range s.checks {
		if check.KeywordID == keywordID {
			out = append(out, check)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	if n > 0 && len(out) > n {
		out = out[:n]
	}
	return out
}

// AddChecks 追加检查结果并持久化。
func (s *Store) AddChecks(checks []Check) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		return s.addChecksSQL(checks)
	}
	s.checks = append(s.checks, checks...)
	return s.saveLocked()
}
