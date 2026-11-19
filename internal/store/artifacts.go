package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"mygo-seo/internal/contracts"
)

// Artifact 是可追溯的证据附件记录。
type Artifact struct {
	ID          int64
	WorkspaceID int64
	SiteID      int64
	Kind        string
	SHA256      string
	URI         string
	Location    string
	ObservedAt  time.Time
}

// CreateArtifact 追加证据记录；修订生成新行，不覆盖历史事实。
func (s *Store) CreateArtifact(ctx context.Context, scope contracts.Scope, kind, sha256, uri, location string, observedAt time.Time) (int64, error) {
	if err := requireSiteScope(scope); err != nil {
		return 0, err
	}
	if observedAt.IsZero() {
		observedAt = time.Now().UTC()
	}
	var id int64
	err := s.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			INSERT INTO artifacts(workspace_id, site_id, kind, sha256, uri, location, observed_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			RETURNING id
		`, scope.WorkspaceID, scope.SiteID, kind, sha256, uri, location, observedAt).Scan(&id)
	})
	if err != nil {
		return 0, err
	}
	return id, nil
}

// GetArtifact 读取证据记录。
func (s *Store) GetArtifact(ctx context.Context, scope contracts.Scope, id int64) (Artifact, error) {
	if err := requireSiteScope(scope); err != nil {
		return Artifact{}, err
	}
	var artifact Artifact
	err := s.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT id, workspace_id, site_id, kind, sha256, uri, location, observed_at
			FROM artifacts WHERE id = $1
		`, id).Scan(
			&artifact.ID, &artifact.WorkspaceID, &artifact.SiteID,
			&artifact.Kind, &artifact.SHA256, &artifact.URI,
			&artifact.Location, &artifact.ObservedAt,
		)
	})
	if err != nil {
		return Artifact{}, err
	}
	return artifact, nil
}
