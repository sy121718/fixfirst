// Package datacache 在本地 SQLite 中缓存官方接口返回的数据。
// 缓存内容以字节形式保存，调用方负责解释其中的格式（通常是 JSON）。
package datacache

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Store 基于 SQLite 的键值缓存。
type Store struct {
	db *sql.DB
}

// New 创建缓存存储。
func New(db *sql.DB) *Store {
	return &Store{db: db}
}

// Get 读取缓存。key 不存在时返回 ok=false，且 err 为 nil。
func (s *Store) Get(ctx context.Context, key string) (payload []byte, fetchedAt time.Time, ok bool, err error) {
	if key == "" {
		return nil, time.Time{}, false, errors.New("datacache: key 不能为空")
	}
	var nanos int64
	if err := s.db.QueryRowContext(ctx, `SELECT payload, fetched_at FROM api_cache WHERE key = ?`, key).Scan(&payload, &nanos); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, time.Time{}, false, nil
		}
		return nil, time.Time{}, false, fmt.Errorf("datacache: 读取缓存失败: %w", err)
	}
	return payload, time.Unix(0, nanos), true, nil
}

// Put 写入或覆盖缓存。fetched_at 以 UnixNano 保存。
func (s *Store) Put(ctx context.Context, key string, payload []byte, fetchedAt time.Time) error {
	if key == "" {
		return errors.New("datacache: key 不能为空")
	}
	if len(payload) == 0 {
		return errors.New("datacache: payload 不能为空")
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO api_cache (key, payload, fetched_at) VALUES (?, ?, ?)
		 ON CONFLICT(key) DO UPDATE SET payload = excluded.payload, fetched_at = excluded.fetched_at`,
		key, payload, fetchedAt.UnixNano()); err != nil {
		return fmt.Errorf("datacache: 写入缓存失败: %w", err)
	}
	return nil
}

// Delete 删除缓存。key 不存在时视为成功。
func (s *Store) Delete(ctx context.Context, key string) error {
	if key == "" {
		return errors.New("datacache: key 不能为空")
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM api_cache WHERE key = ?`, key); err != nil {
		return fmt.Errorf("datacache: 删除缓存失败: %w", err)
	}
	return nil
}

// GetInto 读取缓存并解码为 JSON。key 不存在或 payload 不是合法 JSON 时返回 ok=false。
func (s *Store) GetInto(ctx context.Context, key string, out any) (time.Time, bool, error) {
	if out == nil {
		return time.Time{}, false, errors.New("datacache: out 不能为空")
	}
	payload, fetchedAt, ok, err := s.Get(ctx, key)
	if err != nil || !ok {
		return fetchedAt, ok, err
	}
	if !json.Valid(payload) {
		return time.Time{}, false, fmt.Errorf("datacache: 缓存 %q 不是合法 JSON", key)
	}
	if err := json.Unmarshal(payload, out); err != nil {
		return time.Time{}, false, fmt.Errorf("datacache: 解码缓存失败: %w", err)
	}
	return fetchedAt, true, nil
}

// PutJSON 把 value 编码为 JSON 后写入缓存。
func (s *Store) PutJSON(ctx context.Context, key string, value any, fetchedAt time.Time) error {
	payload, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("datacache: 编码缓存失败: %w", err)
	}
	if !json.Valid(payload) {
		return errors.New("datacache: 编码结果不是合法 JSON")
	}
	return s.Put(ctx, key, payload, fetchedAt)
}
