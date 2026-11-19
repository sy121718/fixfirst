package memory

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"mygo-seo/internal/localvec"
)

// OpenSQLite 使用嵌入式 SQLite 存储记忆；legacyPath 存在时导入旧 JSON。
func OpenSQLite(db *sql.DB, legacyPath string) (*Store, error) {
	store := &Store{db: db}
	if legacyPath != "" {
		if err := store.importLegacy(legacyPath); err != nil {
			return nil, err
		}
	}
	store.backfillVectors()
	return store, nil
}

func (s *Store) importLegacy(path string) error {
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM memory_entries`).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var payload struct {
		Entries []Entry `json:"entries"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return fmt.Errorf("导入旧记忆失败: %w", err)
	}
	for _, entry := range payload.Entries {
		if err := s.insertSQL(entry); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) addSQL(entry Entry) (Entry, bool, error) {
	if strings.HasPrefix(entry.Source, "task:") {
		var exists int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM memory_entries WHERE source=?`, entry.Source).Scan(&exists); err != nil {
			return Entry{}, false, err
		}
		if exists > 0 {
			var existing Entry
			row := s.db.QueryRow(`SELECT id,kind,title,text,source,created_at,vector FROM memory_entries WHERE source=? LIMIT 1`, entry.Source)
			if err := scanEntry(row, &existing); err == nil {
				return existing, false, nil
			}
		}
	}
	if entry.ID == "" {
		entry.ID = fmt.Sprintf("%d", timeNowNano())
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = timeNowUTC()
	}
	if entry.Kind == "" {
		entry.Kind = "note"
	}
	if err := s.insertSQL(entry); err != nil {
		return Entry{}, false, err
	}
	return entry, true, nil
}

func (s *Store) insertSQL(entry Entry) error {
	vector := localvec.Vector(entry.Title + "\n" + entry.Text)
	_, err := s.db.Exec(`INSERT OR IGNORE INTO memory_entries(id,kind,title,text,source,created_at,vector,vector_space) VALUES(?,?,?,?,?,?,?,?)`,
		entry.ID, entry.Kind, entry.Title, entry.Text, entry.Source, entry.CreatedAt.UnixNano(), localvec.Encode(vector), localvec.Space)
	return err
}

// seedSQL 幂等写入内置知识；更新正文但不改首次创建时间。
func (s *Store) seedSQL(entries []Entry) (int, error) {
	added := 0
	for _, entry := range entries {
		if strings.TrimSpace(entry.ID) == "" || strings.TrimSpace(entry.Text) == "" {
			continue
		}
		var exists int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM memory_entries WHERE id=?`, entry.ID).Scan(&exists); err != nil {
			return added, err
		}
		if entry.Kind == "" {
			entry.Kind = "note"
		}
		created := entry.CreatedAt
		if created.IsZero() {
			created = timeNowUTC()
		}
		vector := localvec.Encode(localvec.Vector(entry.Title + "\n" + entry.Text))
		if _, err := s.db.Exec(`INSERT INTO memory_entries(id,kind,title,text,source,created_at,vector,vector_space)
			VALUES(?,?,?,?,?,?,?,?)
			ON CONFLICT(id) DO UPDATE SET kind=excluded.kind,title=excluded.title,text=excluded.text,
				source=excluded.source,vector=excluded.vector,vector_space=excluded.vector_space`,
			entry.ID, entry.Kind, entry.Title, entry.Text, entry.Source, created.UnixNano(), vector, localvec.Space); err != nil {
			return added, err
		}
		if exists == 0 {
			added++
		}
	}
	return added, nil
}

func (s *Store) recentSQL(limit int) []Entry {
	query := `SELECT id,kind,title,text,source,created_at,vector FROM memory_entries ORDER BY created_at DESC`
	if limit > 0 {
		query += fmt.Sprintf(" LIMIT %d", limit)
	}
	rows, err := s.db.Query(query)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		var entry Entry
		if scanEntry(rows, &entry) == nil {
			out = append(out, entry)
		}
	}
	return out
}

func (s *Store) allSQL() []Entry { return s.recentSQL(0) }

type scanner interface{ Scan(dest ...any) error }

func scanEntry(row scanner, entry *Entry) error {
	var created int64
	var vector []byte
	if err := row.Scan(&entry.ID, &entry.Kind, &entry.Title, &entry.Text, &entry.Source, &created, &vector); err != nil {
		return err
	}
	entry.CreatedAt = timeFromNano(created)
	entry.vector = localvec.Decode(vector)
	return nil
}

// backfillVectors 为旧数据补齐本地特征向量。
func (s *Store) backfillVectors() {
	rows, err := s.db.Query(`SELECT id,title,text FROM memory_entries WHERE vector IS NULL OR length(vector)=0`)
	if err != nil {
		return
	}
	type item struct{ id, title, text string }
	var items []item
	for rows.Next() {
		var current item
		if rows.Scan(&current.id, &current.title, &current.text) == nil {
			items = append(items, current)
		}
	}
	rows.Close()
	for _, current := range items {
		_, _ = s.db.Exec(`UPDATE memory_entries SET vector=?, vector_space=? WHERE id=?`,
			localvec.Encode(localvec.Vector(current.title+"\n"+current.text)), localvec.Space, current.id)
	}
}

func timeNowNano() int64             { return time.Now().UnixNano() }
func timeNowUTC() time.Time          { return time.Now().UTC() }
func timeFromNano(n int64) time.Time { return time.Unix(0, n).UTC() }
