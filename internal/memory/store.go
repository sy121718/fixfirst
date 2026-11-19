// Package memory 实现本机资料与任务记忆的关键词召回。
// 没有向量索引时明确按关键词检索，不冒充语义检索。
package memory

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"mygo-seo/internal/localvec"
)

// Entry 是一条资料或记忆。
type Entry struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"` // doc / memory / note
	Title     string    `json:"title"`
	Text      string    `json:"text"`
	Source    string    `json:"source"`
	CreatedAt time.Time `json:"createdAt"`

	vector []float32
}

// Hit 是一次召回结果。
type Hit struct {
	Entry   Entry
	Score   int
	Snippet string
}

// Store 是本地记忆存储。
type Store struct {
	mu      sync.Mutex
	path    string
	db      *sql.DB
	entries []Entry
}

// Open 读取本地记忆文件；不存在时返回空存储。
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
		Entries []Entry `json:"entries"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("解析本地记忆失败: %w", err)
	}
	store.entries = payload.Entries
	return store, nil
}

// saveLocked 原子写入；调用方必须持有锁。
func (s *Store) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	payload := struct {
		Entries []Entry `json:"entries"`
	}{Entries: s.entries}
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

// Add 新增一条记忆；source 已存在时不重复写入。
func (s *Store) Add(entry Entry) (Entry, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		return s.addSQL(entry)
	}
	if strings.HasPrefix(entry.Source, "task:") {
		for _, existing := range s.entries {
			if existing.Source == entry.Source {
				return existing, false, nil
			}
		}
	}
	entry.ID = fmt.Sprintf("%d", time.Now().UnixNano())
	entry.CreatedAt = time.Now().UTC()
	if entry.Kind == "" {
		entry.Kind = "note"
	}
	s.entries = append(s.entries, entry)
	if err := s.saveLocked(); err != nil {
		s.entries = s.entries[:len(s.entries)-1]
		return Entry{}, false, err
	}
	return entry, true, nil
}

// Seed 幂等写入内置知识条目；相同 ID 更新正文但保留首次创建时间。
// 返回本次新增的条目数。
func (s *Store) Seed(entries []Entry) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		return s.seedSQL(entries)
	}
	added := 0
	for _, entry := range entries {
		if strings.TrimSpace(entry.ID) == "" || strings.TrimSpace(entry.Text) == "" {
			continue
		}
		found := false
		for index := range s.entries {
			if s.entries[index].ID != entry.ID {
				continue
			}
			s.entries[index].Kind = entry.Kind
			s.entries[index].Title = entry.Title
			s.entries[index].Text = entry.Text
			s.entries[index].Source = entry.Source
			s.entries[index].vector = localvec.Vector(entry.Title + "\n" + entry.Text)
			found = true
			break
		}
		if found {
			continue
		}
		if entry.Kind == "" {
			entry.Kind = "note"
		}
		entry.CreatedAt = time.Now().UTC()
		entry.vector = localvec.Vector(entry.Title + "\n" + entry.Text)
		s.entries = append(s.entries, entry)
		added++
	}
	if added > 0 {
		if err := s.saveLocked(); err != nil {
			s.entries = s.entries[:len(s.entries)-added]
			return 0, err
		}
	}
	return added, nil
}

// Recent 返回最近的条目。
func (s *Store) Recent(limit int) []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		return s.recentSQL(limit)
	}
	out := append([]Entry(nil), s.entries...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// Search 按关键词召回；空查询返回最近条目。
func (s *Store) Search(query string, limit int) []Hit {
	s.mu.Lock()
	if s.db != nil {
		entries := s.allSQL()
		s.mu.Unlock()
		return searchEntries(entries, query, limit)
	}
	s.mu.Unlock()
	entries := s.Recent(0)
	return searchEntries(entries, query, limit)
}

func searchEntries(entries []Entry, query string, limit int) []Hit {
	query = strings.TrimSpace(query)
	if query == "" {
		hits := make([]Hit, 0, len(entries))
		for _, entry := range entries {
			hits = append(hits, Hit{Entry: entry, Snippet: localvec.Snippet(entry.Text, nil, 160)})
			if limit > 0 && len(hits) >= limit {
				break
			}
		}
		return hits
	}
	terms := localvec.Terms(query)
	if len(terms) == 0 {
		return nil
	}
	queryVector := localvec.Vector(query)
	var hits []Hit
	for _, entry := range entries {
		title := strings.ToLower(entry.Title)
		text := strings.ToLower(entry.Text)
		keywordScore := 0
		for _, term := range terms {
			keywordScore += strings.Count(title, term)*4 + strings.Count(text, term)
		}
		vectorScore := 0
		if len(queryVector) > 0 && len(entry.vector) == len(queryVector) {
			if similarity := localvec.Cosine(queryVector, entry.vector); similarity > 0.25 {
				vectorScore = int(math.Round(similarity * 6))
			}
		}
		if keywordScore+vectorScore == 0 {
			continue
		}
		hits = append(hits, Hit{
			Entry: entry, Score: keywordScore + vectorScore,
			Snippet: localvec.Snippet(entry.Text, terms, 180),
		})
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].Entry.CreatedAt.After(hits[j].Entry.CreatedAt)
	})
	if limit > 0 && len(hits) > limit {
		hits = hits[:limit]
	}
	return hits
}
