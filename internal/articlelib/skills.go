package articlelib

import (
	"context"
	"fmt"
	"time"

	"mygo-seo/internal/skills"
)

// RecordSkillRead 固定技能包与本次注入内容，并按运行和文章关联。
func (s *Store) RecordSkillRead(ctx context.Context, runID, articleID string, pkg skills.SkillPackage, read skills.TextRead) error {
	if len(pkg.Hash) != 64 || read.Path == "" || len(read.SHA256) != 64 || read.Start < 0 || read.End-read.Start != len(read.Content) {
		return fmt.Errorf("无效的技能注入快照")
	}
	version := pkg.Version
	if version == "" {
		version = pkg.Hash[:8]
	}
	now := time.Now().UnixMilli()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO skill_snapshots(pkg_hash,skill_name,manifest_version,skill_md,created_at) VALUES (?,?,?,?,?) ON CONFLICT(pkg_hash) DO NOTHING`, pkg.Hash, pkg.Name, version, pkg.SKILL, now); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO article_skill_reads(run_id,article_id,pkg_hash,file_path,file_sha256,injected_range,content_snapshot,created_at) VALUES (?,?,?,?,?,?,?,?)`, runID, articleID, pkg.Hash, read.Path, read.SHA256, fmt.Sprintf("%d:%d", read.Start, read.End), read.Content, now)
	if err != nil {
		return err
	}
	return tx.Commit()
}
