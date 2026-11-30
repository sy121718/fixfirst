package rank

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"time"
)

// OpenSQLite 使用嵌入式 SQLite 存储关键词与位置历史；legacyPath 存在时导入旧 JSON。
func OpenSQLite(db *sql.DB, legacyPath string) (*Store, error) {
	store := &Store{db: db}
	if legacyPath != "" {
		if err := store.importLegacy(legacyPath); err != nil {
			return nil, err
		}
	}
	return store, nil
}

func (s *Store) importLegacy(path string) error {
	var count int
	if err := s.db.QueryRow(`SELECT (SELECT COUNT(*) FROM rank_keywords) + (SELECT COUNT(*) FROM rank_checks)`).Scan(&count); err != nil {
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
		Keywords []Keyword `json:"keywords"`
		Checks   []Check   `json:"checks"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return fmt.Errorf("导入旧排名数据失败: %w", err)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, kw := range payload.Keywords {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO rank_keywords(id,site_key,site_label,domain,phrase,country,device,created_at) VALUES(?,?,?,?,?,?,?,?)`,
			kw.ID, kw.SiteKey, kw.SiteLabel, kw.Domain, kw.Phrase, kw.Country, kw.Device, kw.CreatedAt.UnixNano()); err != nil {
			return err
		}
	}
	for _, check := range payload.Checks {
		found := 0
		if check.Found {
			found = 1
		}
		if _, err := tx.Exec(`INSERT INTO rank_checks(keyword_id,at,position,url,found,cost) VALUES(?,?,?,?,?,?)`,
			check.KeywordID, check.At.UnixNano(), check.Position, check.URL, found, check.Cost); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) addKeywordSQL(kw Keyword) (Keyword, bool, error) {
	if kw.Country == "" {
		kw.Country = "us"
	}
	if kw.Device == "" {
		kw.Device = "mobile"
	}
	var existing Keyword
	row := s.db.QueryRow(`SELECT id,site_key,site_label,domain,phrase,country,device,created_at FROM rank_keywords
		WHERE site_key=? AND phrase=? AND country=? AND device=? LIMIT 1`,
		kw.SiteKey, kw.Phrase, kw.Country, kw.Device)
	if err := scanKeyword(row, &existing); err == nil {
		return existing, false, nil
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
	_, err := s.db.Exec(`INSERT INTO rank_keywords(id,site_key,site_label,domain,phrase,country,device,created_at) VALUES(?,?,?,?,?,?,?,?)`,
		kw.ID, kw.SiteKey, kw.SiteLabel, kw.Domain, kw.Phrase, kw.Country, kw.Device, kw.CreatedAt.UnixNano())
	if err != nil {
		return Keyword{}, false, err
	}
	return kw, true, nil
}

func (s *Store) listKeywordsSQL(siteKey string) []Keyword {
	rows, err := s.db.Query(`SELECT id,site_key,site_label,domain,phrase,country,device,created_at FROM rank_keywords WHERE site_key=? ORDER BY created_at ASC`, siteKey)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []Keyword
	for rows.Next() {
		var kw Keyword
		if scanKeyword(rows, &kw) == nil {
			out = append(out, kw)
		}
	}
	return out
}

func (s *Store) removeKeywordSQL(id string) bool {
	tx, err := s.db.Begin()
	if err != nil {
		return false
	}
	defer tx.Rollback()
	result, err := tx.Exec(`DELETE FROM rank_keywords WHERE id=?`, id)
	if err != nil {
		return false
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		return false
	}
	_, _ = tx.Exec(`DELETE FROM rank_checks WHERE keyword_id=?`, id)
	return tx.Commit() == nil
}

func (s *Store) latestCheckSQL(keywordID string) (Check, bool) {
	check, ok, _ := s.checkAtSQL(keywordID, 0)
	return check, ok
}

func (s *Store) previousCheckSQL(keywordID string) (Check, bool) {
	check, ok, _ := s.checkAtSQL(keywordID, 1)
	return check, ok
}

func (s *Store) checkAtSQL(keywordID string, offset int) (Check, bool, error) {
	row := s.db.QueryRow(`SELECT keyword_id,at,position,url,found,cost FROM rank_checks
		WHERE keyword_id=? ORDER BY at DESC LIMIT 1 OFFSET ?`, keywordID, offset)
	var check Check
	var at int64
	var found int
	if err := row.Scan(&check.KeywordID, &at, &check.Position, &check.URL, &found, &check.Cost); err != nil {
		return Check{}, false, err
	}
	check.At = time.Unix(0, at).UTC()
	check.Found = found != 0
	return check, true, nil
}

// recentPairsSQL 一次查询取该站所有关键词最近两次检查，替代对每个关键词
// 各查 Latest/Previous 的 N+1 模式。rank_checks_keyword 索引覆盖排序。
func (s *Store) recentPairsSQL(siteKey string) map[string][2]Check {
	keywordIDs := s.keywordIDsForSiteSQL(siteKey)
	out := make(map[string][2]Check, len(keywordIDs))
	if len(keywordIDs) == 0 {
		return out
	}
	query := `SELECT keyword_id,at,position,url,found,cost,rn FROM (
		SELECT keyword_id,at,position,url,found,cost,
			ROW_NUMBER() OVER (PARTITION BY keyword_id ORDER BY at DESC) AS rn
		FROM rank_checks WHERE keyword_id IN (` + placeholders(len(keywordIDs)) + `)) WHERE rn<=2`
	args := make([]any, len(keywordIDs))
	for i, id := range keywordIDs {
		args[i] = id
	}
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var check Check
		var at int64
		var found int
		var rn int
		if rows.Scan(&check.KeywordID, &at, &check.Position, &check.URL, &found, &check.Cost, &rn) != nil {
			continue
		}
		check.At = time.Unix(0, at).UTC()
		check.Found = found != 0
		pair := out[check.KeywordID]
		if rn == 1 {
			pair[0] = check
		} else {
			pair[1] = check
		}
		out[check.KeywordID] = pair
	}
	return out
}

func (s *Store) keywordIDsForSiteSQL(siteKey string) []string {
	rows, err := s.db.Query(`SELECT id FROM rank_keywords WHERE site_key=?`, siteKey)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			out = append(out, id)
		}
	}
	return out
}

func placeholders(n int) string {
	out := ""
	for i := 0; i < n; i++ {
		if i > 0 {
			out += ","
		}
		out += "?"
	}
	return out
}

func (s *Store) historySQL(keywordID string, n int) []Check {
	query := `SELECT keyword_id,at,position,url,found,cost FROM rank_checks WHERE keyword_id=? ORDER BY at DESC`
	if n > 0 {
		query += fmt.Sprintf(" LIMIT %d", n)
	}
	rows, err := s.db.Query(query, keywordID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []Check
	for rows.Next() {
		var check Check
		var at int64
		var found int
		if rows.Scan(&check.KeywordID, &at, &check.Position, &check.URL, &found, &check.Cost) == nil {
			check.At = time.Unix(0, at).UTC()
			check.Found = found != 0
			out = append(out, check)
		}
	}
	return out
}

func (s *Store) addChecksSQL(checks []Check) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, check := range checks {
		found := 0
		if check.Found {
			found = 1
		}
		if _, err := tx.Exec(`INSERT INTO rank_checks(keyword_id,at,position,url,found,cost) VALUES(?,?,?,?,?,?)`,
			check.KeywordID, check.At.UnixNano(), check.Position, check.URL, found, check.Cost); err != nil {
			return err
		}
	}
	return tx.Commit()
}

type keywordScanner interface{ Scan(dest ...any) error }

func scanKeyword(row keywordScanner, kw *Keyword) error {
	var created int64
	if err := row.Scan(&kw.ID, &kw.SiteKey, &kw.SiteLabel, &kw.Domain, &kw.Phrase, &kw.Country, &kw.Device, &created); err != nil {
		return err
	}
	kw.CreatedAt = time.Unix(0, created).UTC()
	return nil
}
