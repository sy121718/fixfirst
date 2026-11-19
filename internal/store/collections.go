package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"mygo-seo/internal/contracts"
)

// Collection 是一次提供方读取的持久化元数据。
// 报告日期（RangeStart/RangeEnd）与采集时间（ObservedAt）分开保存。
type Collection struct {
	ID          int64
	WorkspaceID int64
	SiteID      int64
	Provider    string
	Kind        string
	Source      string
	Status      string
	RangeStart  time.Time
	RangeEnd    time.Time
	Dimensions  []string
	ObservedAt  time.Time
	Warnings    []string
}

// CollectionRow 是集合中的一行；Metrics 中缺失的键表示上游未返回，不能解释为 0。
type CollectionRow struct {
	Keys    []string
	Metrics map[string]float64
}

// SaveCollection 在 site 作用域内追加集合与行，按 scope 隔离。
func (s *Store) SaveCollection(ctx context.Context, scope contracts.Scope, collection Collection, rows []CollectionRow) (int64, error) {
	if err := requireSiteScope(scope); err != nil {
		return 0, err
	}
	if collection.ObservedAt.IsZero() {
		collection.ObservedAt = time.Now().UTC()
	}
	dimensions, err := json.Marshal(collection.Dimensions)
	if err != nil {
		return 0, fmt.Errorf("序列化维度失败: %w", err)
	}
	warnings, err := json.Marshal(collection.Warnings)
	if err != nil {
		return 0, fmt.Errorf("序列化警告失败: %w", err)
	}
	var id int64
	err = s.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		var rangeStart, rangeEnd any
		if !collection.RangeStart.IsZero() {
			rangeStart = collection.RangeStart
		}
		if !collection.RangeEnd.IsZero() {
			rangeEnd = collection.RangeEnd
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO collections(workspace_id, site_id, provider, kind, source, status,
			                        range_start, range_end, dimensions, observed_at, warnings, row_count)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::jsonb, $10, $11::jsonb, $12)
			RETURNING id
		`, scope.WorkspaceID, scope.SiteID, collection.Provider, collection.Kind, collection.Source,
			collection.Status, rangeStart, rangeEnd, string(dimensions), collection.ObservedAt,
			string(warnings), len(rows)).Scan(&id); err != nil {
			return fmt.Errorf("保存集合失败: %w", err)
		}
		for index, row := range rows {
			keys, err := json.Marshal(row.Keys)
			if err != nil {
				return fmt.Errorf("序列化行键失败: %w", err)
			}
			metrics, err := json.Marshal(row.Metrics)
			if err != nil {
				return fmt.Errorf("序列化行指标失败: %w", err)
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO collection_rows(workspace_id, site_id, collection_id, row_index, keys, metrics)
				VALUES ($1, $2, $3, $4, $5::jsonb, $6::jsonb)
			`, scope.WorkspaceID, scope.SiteID, id, index, string(keys), string(metrics)); err != nil {
				return fmt.Errorf("保存集合行失败: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return id, nil
}

// GetCollection 在 site 作用域内读取集合元数据；其他站点不可见。
func (s *Store) GetCollection(ctx context.Context, scope contracts.Scope, id int64) (Collection, error) {
	if err := requireSiteScope(scope); err != nil {
		return Collection{}, err
	}
	var collection Collection
	var dimensions, warnings []byte
	var rangeStart, rangeEnd *time.Time
	err := s.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT id, workspace_id, site_id, provider, kind, source, status,
			       range_start, range_end, dimensions, observed_at, warnings
			FROM collections WHERE id = $1
		`, id).Scan(
			&collection.ID, &collection.WorkspaceID, &collection.SiteID,
			&collection.Provider, &collection.Kind, &collection.Source, &collection.Status,
			&rangeStart, &rangeEnd, &dimensions, &collection.ObservedAt, &warnings,
		)
	})
	if isNotFound(err) {
		return Collection{}, &contracts.Error{
			Code:    contracts.CodeJobNotFound,
			Message: "集合不存在或不在当前站点",
			Details: mustJSON(map[string]int64{"collectionId": id}),
		}
	}
	if err != nil {
		return Collection{}, err
	}
	if rangeStart != nil {
		collection.RangeStart = *rangeStart
	}
	if rangeEnd != nil {
		collection.RangeEnd = *rangeEnd
	}
	if err := json.Unmarshal(dimensions, &collection.Dimensions); err != nil {
		return Collection{}, fmt.Errorf("解析维度失败: %w", err)
	}
	if err := json.Unmarshal(warnings, &collection.Warnings); err != nil {
		return Collection{}, fmt.Errorf("解析警告失败: %w", err)
	}
	return collection, nil
}
