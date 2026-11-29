package localdb

import (
	"database/sql"
	"time"
)

// ChangeEvent 是一条跨报告变更事件。
type ChangeEvent struct {
	ID         int64
	SiteKey    string
	Kind       string
	RefID      string
	DetectedAt int64
	Detail     string
}

// RecordInspection 累加某站点当天的 URL Inspection 用量。
func RecordInspection(db *sql.DB, siteKey, day string, n int) error {
	_, err := db.Exec(`INSERT INTO gsc_quota(site_key, day, used)
		VALUES(?, ?, ?)
		ON CONFLICT(site_key, day) DO UPDATE SET used = used + excluded.used`, siteKey, day, n)
	return err
}

// InspectQuota 返回某站点某天已用的 Inspection 次数。
func InspectQuota(db *sql.DB, siteKey, day string) (int, error) {
	var used int
	err := db.QueryRow(`SELECT used FROM gsc_quota WHERE site_key=? AND day=?`, siteKey, day).Scan(&used)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return used, err
}

// MarkQuotaExhausted 记录当日配额耗尽时间。
func MarkQuotaExhausted(db *sql.DB, siteKey, day string) error {
	_, err := db.Exec(`UPDATE gsc_quota SET exhausted_at=? WHERE site_key=? AND day=?`,
		time.Now().Unix(), siteKey, day)
	return err
}

// AppendChange 追加一条变更事件。首次采集不写入即可实现基线静默。
func AppendChange(db *sql.DB, siteKey, kind, refID string, detectedAt int64, detail string) error {
	_, err := db.Exec(`INSERT INTO change_log(site_key, kind, ref_id, detected_at, detail)
		VALUES(?, ?, ?, ?, ?)`, siteKey, kind, refID, detectedAt, detail)
	return err
}

// ListChanges 按类型列出变更事件，kind 为空表示全部，按检测时间倒序。
func ListChanges(db *sql.DB, siteKey, kind string, limit int) ([]ChangeEvent, error) {
	query := `SELECT id, site_key, kind, ref_id, detected_at, detail FROM change_log WHERE site_key=?`
	args := []any{siteKey}
	if kind != "" {
		query += ` AND kind=?`
		args = append(args, kind)
	}
	query += ` ORDER BY detected_at DESC, id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ChangeEvent
	for rows.Next() {
		var e ChangeEvent
		if err := rows.Scan(&e.ID, &e.SiteKey, &e.Kind, &e.RefID, &e.DetectedAt, &e.Detail); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
