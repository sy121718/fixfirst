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
	"unicode"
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
			hits = append(hits, Hit{Entry: entry, Snippet: snippet(entry.Text, nil, 160)})
			if limit > 0 && len(hits) >= limit {
				break
			}
		}
		return hits
	}
	terms := queryTerms(query)
	if len(terms) == 0 {
		return nil
	}
	queryVector := featureVector(query)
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
			if similarity := cosine(queryVector, entry.vector); similarity > 0.25 {
				vectorScore = int(math.Round(similarity * 6))
			}
		}
		if keywordScore+vectorScore == 0 {
			continue
		}
		hits = append(hits, Hit{
			Entry: entry, Score: keywordScore + vectorScore,
			Snippet: snippet(entry.Text, terms, 180),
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

// queryTerms 把查询拆成拉丁词与中文双字词，便于本地召回。
func queryTerms(query string) []string {
	query = strings.ToLower(query)
	seen := map[string]bool{}
	var terms []string
	add := func(term string) {
		if term == "" || seen[term] {
			return
		}
		seen[term] = true
		terms = append(terms, term)
	}
	var latin, cjk []rune
	flushLatin := func() {
		if len(latin) > 1 {
			add(string(latin))
		}
		latin = latin[:0]
	}
	flushCJK := func() {
		if len(cjk) == 1 {
			add(string(cjk))
		}
		for i := 0; i+1 < len(cjk); i++ {
			add(string(cjk[i : i+2]))
		}
		cjk = cjk[:0]
	}
	for _, r := range query {
		switch {
		case unicode.IsLetter(r) && r < 128 || unicode.IsDigit(r):
			flushCJK()
			latin = append(latin, r)
		case unicode.Is(unicode.Han, r):
			flushLatin()
			cjk = append(cjk, r)
		default:
			flushLatin()
			flushCJK()
		}
	}
	flushLatin()
	flushCJK()
	return terms
}

// snippet 截取包含关键词的上下文。
func snippet(text string, terms []string, limit int) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return ""
	}
	runes := []rune(trimmed)
	at := 0
	lower := strings.ToLower(trimmed)
	for _, term := range terms {
		if index := strings.Index(lower, term); index >= 0 {
			at = len([]rune(lower[:index]))
			break
		}
	}
	start := at - limit/3
	if start < 0 {
		start = 0
	}
	end := start + limit
	if end > len(runes) {
		end = len(runes)
	}
	result := string(runes[start:end])
	if start > 0 {
		result = "…" + result
	}
	if end < len(runes) {
		result += "…"
	}
	return result
}
