package sitefile

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

const searchTable = `CREATE TABLE IF NOT EXISTS site_search_snapshots (
	workspace_id INTEGER NOT NULL, account TEXT NOT NULL, property TEXT NOT NULL,
	dimension TEXT NOT NULL, filter_dimension TEXT NOT NULL, filter_value TEXT NOT NULL,
	end_date TEXT NOT NULL, start_date TEXT NOT NULL, fetched_ns INTEGER NOT NULL,
	partial INTEGER NOT NULL, note TEXT NOT NULL, rows_json BLOB NOT NULL,
	PRIMARY KEY(workspace_id, account, property, dimension, filter_dimension, filter_value, end_date, start_date)
) WITHOUT ROWID`

// CachedSearch 只读本机数据库，优先完整快照；无当期结果时只向过去找同天数、同范围的快照。
// 冷启动空库按未命中处理，不为了浏览而建表。
func CachedSearch(ctx context.Context, db *sql.DB, key SearchKey) (SearchSnapshot, bool, error) {
	if err := key.validate(); err != nil {
		return SearchSnapshot{}, false, err
	}
	var exists bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE name='site_search_snapshots' AND type='table')`).Scan(&exists); err != nil || !exists {
		return SearchSnapshot{}, false, err
	}
	return cachedSearch(ctx, db, key)
}

func cachedSearch(ctx context.Context, db *sql.DB, key SearchKey) (SearchSnapshot, bool, error) {
	var snap SearchSnapshot
	var ns int64
	var rows []byte
	err := db.QueryRowContext(ctx, `SELECT start_date,end_date,fetched_ns,partial,note,rows_json FROM site_search_snapshots
		WHERE workspace_id=? AND account=? AND property=? AND dimension=? AND filter_dimension=? AND filter_value=?
		AND end_date<=? AND julianday(end_date)-julianday(start_date)=julianday(?)-julianday(?)
		ORDER BY partial ASC, end_date DESC LIMIT 1`, key.WorkspaceID, key.Account, key.Site, key.Dimension, key.FilterDimension, key.Filter,
		key.End, key.End, key.Start).Scan(&snap.Start, &snap.End, &ns, &snap.Partial, &snap.Note, &rows)
	if errors.Is(err, sql.ErrNoRows) {
		return SearchSnapshot{}, false, nil
	}
	if err != nil {
		return SearchSnapshot{}, false, err
	}
	if err := json.Unmarshal(rows, &snap.Rows); err != nil {
		return SearchSnapshot{}, false, fmt.Errorf("本机搜索明细快照无法读取: %w", err)
	}
	snap.FetchedAt = time.Unix(0, ns).UTC()
	return snap, true, nil
}

// PublishSearch 用单条条件写入原子发布整份快照：截断结果不能替换完整结果，同窗口迟到结果不能覆盖较新结果。
// 返回该请求现在应展示的快照，可能是原先保存的完整窗口，而非传入的部分结果。
func PublishSearch(ctx context.Context, db *sql.DB, key SearchKey, snap SearchSnapshot) (SearchSnapshot, error) {
	if err := key.validate(); err != nil {
		return SearchSnapshot{}, err
	}
	if snap.Start != key.Start || snap.End != key.End || snap.FetchedAt.IsZero() {
		return SearchSnapshot{}, fmt.Errorf("搜索明细缺少采集时间或实际日期与缓存键不符")
	}
	rows, err := json.Marshal(snap.Rows)
	if err != nil {
		return SearchSnapshot{}, err
	}
	if _, err := db.ExecContext(ctx, searchTable); err != nil {
		return SearchSnapshot{}, err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO site_search_snapshots
		(workspace_id,account,property,dimension,filter_dimension,filter_value,end_date,start_date,fetched_ns,partial,note,rows_json)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT DO UPDATE SET
		fetched_ns=excluded.fetched_ns,partial=excluded.partial,note=excluded.note,rows_json=excluded.rows_json
		WHERE excluded.partial<partial OR (excluded.partial=partial AND excluded.fetched_ns>fetched_ns)`,
		key.WorkspaceID, key.Account, key.Site, key.Dimension, key.FilterDimension, key.Filter, key.End, key.Start,
		snap.FetchedAt.UnixNano(), snap.Partial, snap.Note, rows)
	if err != nil {
		return SearchSnapshot{}, err
	}
	visible, ok, err := cachedSearch(ctx, db, key)
	if !ok && err == nil {
		err = fmt.Errorf("本机搜索明细写入后未能读回")
	}
	return visible, err
}
