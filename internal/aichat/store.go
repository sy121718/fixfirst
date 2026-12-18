// Package aichat 保存桌面 AI 对话的会话与消息。
// 只存用户输入、模型回复和本地引用标签，不存原始 GSC/GA4 行或连接凭据。
package aichat

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Scope 是对话所属的工作区与完整站点属性。
type Scope struct {
	WorkspaceID int64
	SiteKey     string
}

// Valid 报告作用域是否可用。
func (s Scope) Valid() bool {
	return s.WorkspaceID > 0 && strings.TrimSpace(s.SiteKey) != ""
}

// Session 是一次本机对话。
type Session struct {
	ID          string
	WorkspaceID int64
	SiteKey     string
	Title       string
	ProfileID   string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Message 是一条对话消息；Token 缺失时保持 nil，不补 0。
type Message struct {
	ID           string
	SessionID    string
	Role         string
	Content      string
	Model        string
	InputTokens  *int
	OutputTokens *int
	Error        string
	Refs         []string
	CreatedAt    time.Time
}

const (
	// RoleUser 是用户消息。
	RoleUser = "user"
	// RoleAssistant 是模型回复或错误记录。
	RoleAssistant = "assistant"
	// DefaultTitle 是新对话的占位标题。
	DefaultTitle = "新对话"
)

const (
	maxContent = 32 * 1024
	maxRef     = 240
	maxRefs    = 16
)

var schema = []string{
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

// Store 是本机对话存储。
type Store struct{ db *sql.DB }

// Open 打开并确保对话表存在。
func Open(db *sql.DB) (*Store, error) {
	if db == nil {
		return nil, fmt.Errorf("对话数据库不能为空")
	}
	for _, statement := range schema {
		if _, err := db.Exec(statement); err != nil {
			return nil, fmt.Errorf("初始化对话表失败: %w", err)
		}
	}
	_, _ = db.Exec(`ALTER TABLE ai_chat_sessions ADD COLUMN archived INTEGER NOT NULL DEFAULT 0`)
	return &Store{db: db}, nil
}

// CreateSession 新建一次对话；标题在第一条用户消息后自动更新。
func (s *Store) CreateSession(ctx context.Context, scope Scope, profileID string) (Session, error) {
	if !scope.Valid() {
		return Session{}, fmt.Errorf("对话缺少工作区或站点")
	}
	profileID = strings.TrimSpace(profileID)
	if profileID == "" {
		return Session{}, fmt.Errorf("请选择模型连接")
	}
	now := time.Now().UTC()
	session := Session{
		ID: rand.Text(), WorkspaceID: scope.WorkspaceID, SiteKey: scope.SiteKey,
		Title: DefaultTitle, ProfileID: profileID, CreatedAt: now, UpdatedAt: now,
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO ai_chat_sessions
		(id,workspace_id,site_key,title,profile_id,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`,
		session.ID, session.WorkspaceID, session.SiteKey, session.Title, session.ProfileID,
		now.UnixNano(), now.UnixNano()); err != nil {
		return Session{}, fmt.Errorf("创建对话失败: %w", err)
	}
	return session, nil
}

// Sessions 返回站点最近的对话，按更新时间倒序。
func (s *Store) Sessions(ctx context.Context, scope Scope, limit int) ([]Session, error) {
	if !scope.Valid() {
		return nil, fmt.Errorf("对话缺少工作区或站点")
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,title,profile_id,created_at,updated_at
		FROM ai_chat_sessions WHERE workspace_id=? AND site_key=? AND archived=0 ORDER BY updated_at DESC, id DESC LIMIT ?`,
		scope.WorkspaceID, scope.SiteKey, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Session, 0)
	for rows.Next() {
		var session Session
		var created, updated int64
		if err := rows.Scan(&session.ID, &session.Title, &session.ProfileID, &created, &updated); err != nil {
			return nil, err
		}
		session.WorkspaceID, session.SiteKey = scope.WorkspaceID, scope.SiteKey
		session.CreatedAt = time.Unix(0, created).UTC()
		session.UpdatedAt = time.Unix(0, updated).UTC()
		out = append(out, session)
	}
	return out, rows.Err()
}

// ArchiveSession 归档指定对话，归档后不再出现在默认会话列表中。
func (s *Store) ArchiveSession(ctx context.Context, scope Scope, id string) error {
	if !scope.Valid() || strings.TrimSpace(id) == "" {
		return fmt.Errorf("归档对话缺少有效标识")
	}
	_, err := s.db.ExecContext(ctx, `UPDATE ai_chat_sessions SET archived=1, updated_at=? WHERE id=? AND workspace_id=? AND site_key=?`,
		time.Now().UTC().UnixNano(), id, scope.WorkspaceID, scope.SiteKey)
	return err
}

// Session 返回一次对话。
func (s *Store) Session(ctx context.Context, scope Scope, id string) (Session, error) {
	var session Session
	var created, updated int64
	err := s.db.QueryRowContext(ctx, `SELECT id,title,profile_id,created_at,updated_at
		FROM ai_chat_sessions WHERE workspace_id=? AND site_key=? AND id=?`,
		scope.WorkspaceID, scope.SiteKey, id).
		Scan(&session.ID, &session.Title, &session.ProfileID, &created, &updated)
	if err == sql.ErrNoRows {
		return Session{}, fmt.Errorf("找不到此站点下的对话")
	}
	if err != nil {
		return Session{}, err
	}
	session.WorkspaceID, session.SiteKey = scope.WorkspaceID, scope.SiteKey
	session.CreatedAt = time.Unix(0, created).UTC()
	session.UpdatedAt = time.Unix(0, updated).UTC()
	return session, nil
}

// UpdateProfile 修改对话后续消息使用的连接；历史消息的实际模型保持不变。
func (s *Store) UpdateProfile(ctx context.Context, scope Scope, id, profileID string) error {
	profileID = strings.TrimSpace(profileID)
	if profileID == "" {
		return fmt.Errorf("请选择模型连接")
	}
	result, err := s.db.ExecContext(ctx, `UPDATE ai_chat_sessions SET profile_id=?,updated_at=?
		WHERE workspace_id=? AND site_key=? AND id=?`, profileID, time.Now().UTC().UnixNano(),
		scope.WorkspaceID, scope.SiteKey, id)
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count != 1 {
		return fmt.Errorf("找不到此站点下的对话")
	}
	return nil
}

// Messages 返回一次对话的全部消息，按时间正序。
func (s *Store) Messages(ctx context.Context, scope Scope, sessionID string) ([]Message, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT m.id,m.session_id,m.role,m.content,m.model,m.input_tokens,m.output_tokens,m.error,m.refs_json,m.created_at
		FROM ai_chat_messages m JOIN ai_chat_sessions s ON s.id=m.session_id
		WHERE s.workspace_id=? AND s.site_key=? AND m.session_id=? ORDER BY m.created_at, m.id`,
		scope.WorkspaceID, scope.SiteKey, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Message, 0)
	for rows.Next() {
		var message Message
		var input, output sql.NullInt64
		var refs string
		var created int64
		if err := rows.Scan(&message.ID, &message.SessionID, &message.Role, &message.Content,
			&message.Model, &input, &output, &message.Error, &refs, &created); err != nil {
			return nil, err
		}
		if input.Valid {
			value := int(input.Int64)
			message.InputTokens = &value
		}
		if output.Valid {
			value := int(output.Int64)
			message.OutputTokens = &value
		}
		_ = json.Unmarshal([]byte(refs), &message.Refs)
		message.CreatedAt = time.Unix(0, created).UTC()
		out = append(out, message)
	}
	return out, rows.Err()
}

// Append 追加一条消息，并在第一条用户消息时更新会话标题。
func (s *Store) Append(ctx context.Context, scope Scope, sessionID string, message Message) (Message, error) {
	if !scope.Valid() {
		return Message{}, fmt.Errorf("对话缺少工作区或站点")
	}
	if message.Role != RoleUser && message.Role != RoleAssistant {
		return Message{}, fmt.Errorf("未知消息角色")
	}
	message.Content = capString(strings.TrimSpace(message.Content), maxContent)
	message.Error = capString(strings.TrimSpace(message.Error), 800)
	if message.Content == "" && message.Error == "" {
		return Message{}, fmt.Errorf("消息内容不能为空")
	}
	refs := make([]string, 0, len(message.Refs))
	for _, ref := range message.Refs {
		ref = capString(strings.TrimSpace(ref), maxRef)
		if ref != "" && len(refs) < maxRefs {
			refs = append(refs, ref)
		}
	}
	message.Refs = refs
	refJSON, _ := json.Marshal(refs)
	now := time.Now().UTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Message{}, err
	}
	defer tx.Rollback()
	var title string
	if err := tx.QueryRowContext(ctx, `SELECT title FROM ai_chat_sessions
		WHERE workspace_id=? AND site_key=? AND id=?`, scope.WorkspaceID, scope.SiteKey, sessionID).Scan(&title); err != nil {
		if err == sql.ErrNoRows {
			return Message{}, fmt.Errorf("找不到此站点下的对话")
		}
		return Message{}, err
	}
	message.ID = rand.Text()
	message.SessionID = sessionID
	message.CreatedAt = now
	if _, err := tx.ExecContext(ctx, `INSERT INTO ai_chat_messages
		(id,session_id,role,content,model,input_tokens,output_tokens,error,refs_json,created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?)`,
		message.ID, sessionID, message.Role, message.Content, capString(strings.TrimSpace(message.Model), 200),
		nullableInt(message.InputTokens), nullableInt(message.OutputTokens), message.Error, string(refJSON), now.UnixNano()); err != nil {
		return Message{}, err
	}
	if title == DefaultTitle && message.Role == RoleUser && message.Content != "" {
		title = sessionTitle(message.Content)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE ai_chat_sessions SET title=?,updated_at=? WHERE id=? AND workspace_id=? AND site_key=?`,
		title, now.UnixNano(), sessionID, scope.WorkspaceID, scope.SiteKey); err != nil {
		return Message{}, err
	}
	if err := tx.Commit(); err != nil {
		return Message{}, err
	}
	return message, nil
}

func sessionTitle(content string) string {
	content = strings.Join(strings.Fields(content), " ")
	if content == "" {
		return DefaultTitle
	}
	if utf8.RuneCountInString(content) > 24 {
		runes := []rune(content)
		return string(runes[:24]) + "…"
	}
	return content
}

func capString(value string, max int) string {
	if utf8.RuneCountInString(value) <= max {
		return value
	}
	runes := []rune(value)
	return string(runes[:max]) + "…"
}

func nullableInt(value *int) any {
	if value == nil {
		return nil
	}
	return *value
}
