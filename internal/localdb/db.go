// Package localdb 打开桌面单机版的嵌入式 SQLite 数据库。
// 使用纯 Go 驱动，不要求用户安装 SQLite，也不依赖 cgo。
package localdb

import (
	"database/sql"
	_ "embed"
	"fmt"
	"os"
	"strings"
	"sync"

	_ "modernc.org/sqlite"

	"mygo-seo/internal/localcfg"
)

var (
	defaultOnce sync.Once
	defaultDB   *sql.DB
	defaultErr  error

	readOnlyOnce sync.Once
	readOnlyDB   *sql.DB
	readOnlyErr  error
)

// Open 打开并初始化一个 SQLite 数据库。
func Open(path string) (*sql.DB, error) {
	dsn := "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// 单进程内串行化写入；跨进程由 SQLite 的 WAL 与 busy_timeout 处理。
	db.SetMaxOpenConns(1)
	if err := migrate(db); err != nil {
		db.Close()
		return nil, err
	}
	chmodFiles(path)
	return db, nil
}

// OpenDefault 打开本机配置目录下的 mygo-seo.db。
func OpenDefault() (*sql.DB, error) {
	defaultOnce.Do(func() {
		storeCfg, err := localcfg.Open()
		if err != nil {
			defaultErr = err
			return
		}
		defaultDB, defaultErr = Open(storeCfg.Path("mygo-seo.db"))
	})
	if defaultErr != nil {
		return nil, defaultErr
	}
	return defaultDB, nil
}

// OpenReadOnly 打开一个只读 SQLite 连接池，供 UI 等读路径与写事务并行查询。
// 只读池建立前会确保表迁移已完成，读路径不会因表缺失而失败。
func OpenReadOnly(path string) (*sql.DB, error) {
	if err := ensureMigrated(path); err != nil {
		return nil, err
	}
	dsn := "file:" + path + "?_pragma=query_only(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// 读路径允许并发；写路径仍走 Open 的单连接池串行执行。
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)
	chmodFiles(path)
	return db, nil
}

// OpenReadOnlyDefault 打开本机配置目录下数据库的只读连接池。
// 先经 OpenDefault 完成单例初始化与迁移，只读池直接复用已建好的表结构。
func OpenReadOnlyDefault() (*sql.DB, error) {
	if _, err := OpenDefault(); err != nil {
		return nil, err
	}
	readOnlyOnce.Do(func() {
		storeCfg, err := localcfg.Open()
		if err != nil {
			readOnlyErr = err
			return
		}
		readOnlyDB, readOnlyErr = OpenReadOnly(storeCfg.Path("mygo-seo.db"))
	})
	if readOnlyErr != nil {
		return nil, readOnlyErr
	}
	return readOnlyDB, nil
}

//go:embed articles.sql
var articleSchema string

// localTables 是 migrate 负责创建、且只读池依赖的表。
var localTables = []string{
	"automation_tasks", "automation_schedules", "memory_entries",
	"rank_keywords", "rank_checks",
	"knowledge_documents", "knowledge_bases", "knowledge_versions",
	"knowledge_chunks", "knowledge_embeddings", "knowledge_runs", "knowledge_hits", "knowledge_reference_metadata",
	"api_cache", "gsc_quota", "change_log",
	"research_runs", "research_rows", "research_tasks", "research_projects", "research_batches",
	"articles", "article_runs", "article_run_stages", "article_reviews", "article_variants", "article_products",
	"skill_snapshots", "article_skill_reads", "site_policies", "publish_channels", "publish_targets", "publish_attempts", "publish_preparations",
}

// ensureMigrated 在只读池建立前确认表已就绪；缺表时用临时写连接复用 migrate 建表。
func ensureMigrated(path string) error {
	probe, err := sql.Open("sqlite", "file:"+path+"?_pragma=query_only(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		return err
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(localTables)), ",")
	args := make([]any, len(localTables))
	for i, name := range localTables {
		args[i] = name
	}
	var count int
	scanErr := probe.QueryRow(
		`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN (`+placeholders+`)`, args...,
	).Scan(&count)
	probe.Close()
	if scanErr == nil && count == len(localTables) {
		return nil
	}
	writer, err := Open(path)
	if err != nil {
		return err
	}
	return writer.Close()
}

// DBPath 返回本机数据库路径，供设置页展示。
func DBPath() (string, error) {
	storeCfg, err := localcfg.Open()
	if err != nil {
		return "", err
	}
	return storeCfg.Path("mygo-seo.db"), nil
}

// migrate 创建全部本地表。
func migrate(db *sql.DB) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS automation_tasks (
			id TEXT PRIMARY KEY,
			payload TEXT NOT NULL,
			status TEXT NOT NULL,
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS automation_tasks_created ON automation_tasks(created_at DESC)`,
		`CREATE TABLE IF NOT EXISTS automation_schedules (
			id TEXT PRIMARY KEY,
			payload TEXT NOT NULL,
			enabled INTEGER NOT NULL,
			next_run INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS automation_schedules_due ON automation_schedules(enabled, next_run)`,
		`CREATE TABLE IF NOT EXISTS memory_entries (
			id TEXT PRIMARY KEY,
			kind TEXT NOT NULL,
			title TEXT NOT NULL,
			text TEXT NOT NULL,
			source TEXT NOT NULL,
			created_at INTEGER NOT NULL,
			vector BLOB,
			vector_space TEXT
		)`,
		`CREATE INDEX IF NOT EXISTS memory_entries_created ON memory_entries(created_at DESC)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS memory_entries_task_source ON memory_entries(source) WHERE source LIKE 'task:%'`,
		`CREATE TABLE IF NOT EXISTS rank_keywords (
			id TEXT PRIMARY KEY,
			site_key TEXT NOT NULL,
			site_label TEXT NOT NULL,
			domain TEXT NOT NULL,
			phrase TEXT NOT NULL,
			country TEXT NOT NULL,
			device TEXT NOT NULL,
			created_at INTEGER NOT NULL
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS rank_keywords_unique ON rank_keywords(site_key, phrase, country, device)`,
		`CREATE TABLE IF NOT EXISTS rank_checks (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			keyword_id TEXT NOT NULL,
			at INTEGER NOT NULL,
			position INTEGER NOT NULL,
			url TEXT NOT NULL,
			found INTEGER NOT NULL,
			cost TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS rank_checks_keyword ON rank_checks(keyword_id, at DESC)`,
		`CREATE TABLE IF NOT EXISTS knowledge_documents (
			id TEXT PRIMARY KEY,
			site_key TEXT NOT NULL,
			title TEXT NOT NULL,
			source TEXT NOT NULL,
			source_url TEXT NOT NULL,
			kind TEXT NOT NULL,
			category TEXT NOT NULL DEFAULT 'uncategorized',
			tags TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'active',
			kb_id TEXT NOT NULL DEFAULT '',
			current_version_id TEXT NOT NULL,
			version_no INTEGER NOT NULL,
			sha256 TEXT NOT NULL,
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL,
			deleted_at INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE INDEX IF NOT EXISTS knowledge_documents_site ON knowledge_documents(site_key, deleted_at)`,
		`CREATE TABLE IF NOT EXISTS knowledge_bases (
			id TEXT PRIMARY KEY,
			site_key TEXT NOT NULL,
			name TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			deleted_at INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE INDEX IF NOT EXISTS knowledge_bases_site ON knowledge_bases(site_key, deleted_at)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS knowledge_bases_site_name ON knowledge_bases(site_key, name) WHERE deleted_at=0`,
		// source 唯一性已由 docbase 按知识库（site_key, kb_id, source）建立；
		// 这里仅保留普通索引，避免跨知识库同名 source 时重建唯一索引失败。
		`CREATE INDEX IF NOT EXISTS knowledge_documents_source ON knowledge_documents(site_key, source) WHERE source <> '' AND deleted_at=0`,
		`CREATE TABLE IF NOT EXISTS knowledge_versions (
			id TEXT PRIMARY KEY,
			document_id TEXT NOT NULL,
			version_no INTEGER NOT NULL,
			content TEXT NOT NULL,
			sha256 TEXT NOT NULL,
			created_at INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS knowledge_versions_doc ON knowledge_versions(document_id, version_no)`,
		`CREATE TABLE IF NOT EXISTS knowledge_chunks (
			id TEXT PRIMARY KEY,
			document_id TEXT NOT NULL,
			version_id TEXT NOT NULL,
			chunk_no INTEGER NOT NULL,
			text TEXT NOT NULL,
			start_offset INTEGER NOT NULL,
			end_offset INTEGER NOT NULL,
			vector BLOB,
			vector_space TEXT
		)`,
		`CREATE INDEX IF NOT EXISTS knowledge_chunks_version ON knowledge_chunks(version_id, chunk_no)`,
		`CREATE TABLE IF NOT EXISTS knowledge_embeddings (
			chunk_id TEXT NOT NULL,
			space TEXT NOT NULL,
			dim INTEGER NOT NULL,
			vector BLOB NOT NULL,
			created_at INTEGER NOT NULL,
			PRIMARY KEY(chunk_id, space)
		)`,
		`CREATE INDEX IF NOT EXISTS knowledge_embeddings_space ON knowledge_embeddings(space)`,
		`CREATE TABLE IF NOT EXISTS knowledge_runs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			site_key TEXT NOT NULL,
			query TEXT NOT NULL,
			created_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS knowledge_hits (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			run_id INTEGER NOT NULL,
			chunk_id TEXT NOT NULL,
			score REAL NOT NULL,
			keyword_score REAL NOT NULL,
			vector_score REAL NOT NULL,
			semantic_score REAL NOT NULL DEFAULT 0
		)`,
		`CREATE INDEX IF NOT EXISTS knowledge_hits_run ON knowledge_hits(run_id)`,
		`CREATE TABLE IF NOT EXISTS knowledge_reference_metadata (
			document_id TEXT PRIMARY KEY REFERENCES knowledge_documents(id),
			content_sha256 TEXT NOT NULL,
			reference_id TEXT NOT NULL,
			market TEXT NOT NULL,
			fact_class TEXT NOT NULL,
			source_grade TEXT NOT NULL,
			last_verified TEXT NOT NULL,
			ttl_days INTEGER NOT NULL,
			expires_at TEXT NOT NULL,
			freshness TEXT NOT NULL,
			snapshot_sha256 TEXT NOT NULL,
			quarantined INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE TABLE IF NOT EXISTS api_cache (
			key TEXT PRIMARY KEY,
			payload BLOB NOT NULL,
			fetched_at INTEGER NOT NULL
		)`,
		// gsc_quota 记录每个站点每天的 URL Inspection 用量，供检查器在本地熔断。
		`CREATE TABLE IF NOT EXISTS gsc_quota (
			site_key TEXT NOT NULL,
			day TEXT NOT NULL,
			used INTEGER NOT NULL DEFAULT 0,
			exhausted_at INTEGER,
			PRIMARY KEY(site_key, day)
		)`,
		// change_log 是跨报告的变更事件流，基线静默由调用方在首次采集时不写事件来保证。
		`CREATE TABLE IF NOT EXISTS change_log (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			site_key TEXT NOT NULL,
			kind TEXT NOT NULL,
			ref_id TEXT NOT NULL DEFAULT '',
			detected_at INTEGER NOT NULL,
			detail TEXT NOT NULL DEFAULT '{}'
		)`,
		`CREATE INDEX IF NOT EXISTS change_log_site_kind ON change_log(site_key, kind, detected_at DESC)`,
		`CREATE TABLE IF NOT EXISTS research_runs (
			workspace_id INTEGER NOT NULL,
			site_key TEXT NOT NULL,
			id TEXT NOT NULL,
			batch_id TEXT NOT NULL DEFAULT '',
			view TEXT NOT NULL DEFAULT '',
			provider TEXT NOT NULL,
			action TEXT NOT NULL,
			target TEXT NOT NULL DEFAULT '',
			target_domain TEXT NOT NULL DEFAULT '',
			scope_mode TEXT NOT NULL DEFAULT '',
			country TEXT NOT NULL DEFAULT '',
			language TEXT NOT NULL DEFAULT '',
			device TEXT NOT NULL DEFAULT '',
			depth INTEGER NOT NULL DEFAULT 0,
			row_limit INTEGER NOT NULL DEFAULT 0,
			params_json TEXT NOT NULL DEFAULT '{}',
			request_hash TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL,
			partial INTEGER NOT NULL DEFAULT 0,
			rows_count INTEGER NOT NULL DEFAULT 0,
			cost_estimated TEXT NOT NULL DEFAULT '',
			cost_actual TEXT NOT NULL DEFAULT '',
			cost_currency TEXT NOT NULL DEFAULT 'USD',
			cost_source TEXT NOT NULL DEFAULT 'unknown',
			missing_json TEXT NOT NULL DEFAULT '[]',
			warnings_json TEXT NOT NULL DEFAULT '[]',
			note TEXT NOT NULL DEFAULT '',
			kb_status TEXT NOT NULL DEFAULT '',
			kb_doc_id TEXT NOT NULL DEFAULT '',
			kb_version_no INTEGER NOT NULL DEFAULT 0,
			kb_error TEXT NOT NULL DEFAULT '',
			task_id TEXT NOT NULL DEFAULT '',
			started_at INTEGER NOT NULL,
			finished_at INTEGER,
			PRIMARY KEY(workspace_id, site_key, id)
		)`,
		`CREATE INDEX IF NOT EXISTS research_runs_time ON research_runs(workspace_id, site_key, started_at DESC, id DESC)`,
		`CREATE INDEX IF NOT EXISTS research_runs_action ON research_runs(workspace_id, site_key, action, started_at DESC)`,
		`CREATE INDEX IF NOT EXISTS research_runs_hash ON research_runs(workspace_id, site_key, request_hash, started_at DESC)`,
		`CREATE TABLE IF NOT EXISTS research_rows (
			workspace_id INTEGER NOT NULL,
			site_key TEXT NOT NULL,
			run_id TEXT NOT NULL,
			row_no INTEGER NOT NULL,
			action TEXT NOT NULL,
			entity_key TEXT NOT NULL,
			keyword TEXT NOT NULL DEFAULT '',
			url TEXT NOT NULL DEFAULT '',
			domain TEXT NOT NULL DEFAULT '',
			position INTEGER,
			volume INTEGER,
			data_json TEXT NOT NULL DEFAULT '{}',
			PRIMARY KEY(workspace_id, site_key, run_id, row_no),
			FOREIGN KEY (workspace_id, site_key, run_id) REFERENCES research_runs(workspace_id, site_key, id)
		)`,
		`CREATE INDEX IF NOT EXISTS research_rows_entity ON research_rows(workspace_id, site_key, run_id, entity_key)`,
		`CREATE INDEX IF NOT EXISTS research_rows_keyword ON research_rows(workspace_id, site_key, keyword, run_id)`,
		`CREATE INDEX IF NOT EXISTS research_rows_url ON research_rows(workspace_id, site_key, url, run_id)`,
		`CREATE INDEX IF NOT EXISTS research_rows_domain ON research_rows(workspace_id, site_key, domain, run_id)`,
		`CREATE TABLE IF NOT EXISTS research_tasks (
			workspace_id INTEGER NOT NULL,
			site_key TEXT NOT NULL,
			run_id TEXT NOT NULL,
			task_id TEXT NOT NULL,
			question TEXT NOT NULL DEFAULT '',
			poll_path TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'pending',
			cost TEXT NOT NULL DEFAULT '',
			error TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL,
			PRIMARY KEY(workspace_id, site_key, run_id, task_id),
			FOREIGN KEY (workspace_id, site_key, run_id) REFERENCES research_runs(workspace_id, site_key, id)
		)`,
		`CREATE TABLE IF NOT EXISTS research_projects (
			id TEXT PRIMARY KEY,
			workspace_id INTEGER NOT NULL,
			domain TEXT NOT NULL,
			site_key TEXT NOT NULL,
			label TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			last_used_at INTEGER NOT NULL,
			UNIQUE(workspace_id, domain)
		)`,
		`CREATE INDEX IF NOT EXISTS research_projects_recent ON research_projects(workspace_id, last_used_at DESC, id DESC)`,
		`CREATE TABLE IF NOT EXISTS research_batches (
			id TEXT PRIMARY KEY,
			workspace_id INTEGER NOT NULL,
			site_key TEXT NOT NULL,
			title TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL,
			actions_json TEXT NOT NULL DEFAULT '[]',
			plan_json TEXT NOT NULL DEFAULT '{}',
			cost_estimated TEXT NOT NULL DEFAULT '',
			cost_actual TEXT NOT NULL DEFAULT '',
			cost_currency TEXT NOT NULL DEFAULT 'USD',
			note TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			finished_at INTEGER
		)`,
		`CREATE INDEX IF NOT EXISTS research_batches_recent ON research_batches(workspace_id, site_key, created_at DESC, id DESC)`,
		`CREATE TABLE IF NOT EXISTS ai_chat_sessions (
			id TEXT PRIMARY KEY,
			workspace_id INTEGER NOT NULL,
			site_key TEXT NOT NULL,
			title TEXT NOT NULL,
			profile_id TEXT NOT NULL,
			created_at INTEGER NOT NULL,
			updated_at INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS ai_chat_sessions_site ON ai_chat_sessions(workspace_id, site_key, updated_at DESC, id DESC)`,
		`CREATE TABLE IF NOT EXISTS ai_chat_messages (
			id TEXT PRIMARY KEY,
			session_id TEXT NOT NULL,
			role TEXT NOT NULL,
			content TEXT NOT NULL DEFAULT '',
			model TEXT NOT NULL DEFAULT '',
			input_tokens INTEGER,
			output_tokens INTEGER,
			error TEXT NOT NULL DEFAULT '',
			refs_json TEXT NOT NULL DEFAULT '[]',
			created_at INTEGER NOT NULL,
			FOREIGN KEY(session_id) REFERENCES ai_chat_sessions(id)
		)`,
		`CREATE INDEX IF NOT EXISTS ai_chat_messages_session ON ai_chat_messages(session_id, created_at, id)`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			return fmt.Errorf("初始化本地数据库失败: %w", err)
		}
	}
	for _, statement := range []string{
		`ALTER TABLE research_runs ADD COLUMN batch_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE research_runs ADD COLUMN view TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE knowledge_documents ADD COLUMN category TEXT NOT NULL DEFAULT 'uncategorized'`,
		`ALTER TABLE knowledge_documents ADD COLUMN tags TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE knowledge_documents ADD COLUMN status TEXT NOT NULL DEFAULT 'active'`,
		`ALTER TABLE knowledge_documents ADD COLUMN kb_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE knowledge_hits ADD COLUMN semantic_score REAL NOT NULL DEFAULT 0`,
	} {
		if _, err := db.Exec(statement); err != nil && !strings.Contains(err.Error(), "duplicate column") {
			return fmt.Errorf("升级本地数据库失败: %w", err)
		}
	}
	if _, err := db.Exec(`CREATE INDEX IF NOT EXISTS research_runs_batch ON research_runs(workspace_id, site_key, batch_id, started_at DESC)`); err != nil {
		return fmt.Errorf("创建研究批次索引失败: %w", err)
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(articleSchema); err != nil {
		return fmt.Errorf("初始化文章库失败: %w", err)
	}
	return tx.Commit()
}

// chmodFiles 把数据库与 WAL 文件收紧到 0600。
func chmodFiles(path string) {
	for _, name := range []string{path, path + "-wal", path + "-shm"} {
		_ = os.Chmod(name, 0o600)
	}
}
