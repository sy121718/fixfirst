package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/store"
)

// 审核相关错误码。
const (
	// CodeWriterCannotAudit 表示 writer 试图写入自己的审核结论。
	CodeWriterCannotAudit = "writer_cannot_audit"
	// CodeReviewerRoleRequired 表示只有 reviewer 角色能记录结论。
	CodeReviewerRoleRequired = "reviewer_role_required"
	// CodeVerdictInvalid 表示结论字段不合法或代签他人。
	CodeVerdictInvalid = "verdict_invalid"
	// CodeArtifactNotFound 表示验收对象或结论不存在。
	CodeArtifactNotFound = "artifact_not_found"
)

// VerdictDecision 是审核结论取值。
type VerdictDecision string

const (
	// VerdictPass 表示证据充分，可推进。
	VerdictPass VerdictDecision = "pass"
	// VerdictRevise 表示需要修改后重审。
	VerdictRevise VerdictDecision = "revise"
	// VerdictReject 表示拒绝。
	VerdictReject VerdictDecision = "reject"
	// VerdictBlocked 表示被外部依赖阻塞。
	VerdictBlocked VerdictDecision = "blocked"
)

// Verdict 是独立验收结论。Writer 与 Reviewer 必须分离。
type Verdict struct {
	// ArtifactID 是验收对象。
	ArtifactID int64 `json:"artifactId"`
	// Writer 是产出方标识。
	Writer string `json:"writer"`
	// Reviewer 是审核方标识，不能等于 Writer。
	Reviewer string `json:"reviewer"`
	// Decision 是结论。
	Decision VerdictDecision `json:"decision"`
	// Findings 是验收发现。
	Findings []string `json:"findings,omitempty"`
	// Evidence 指向验收证据。
	Evidence []contracts.EvidenceRef `json:"evidence,omitempty"`
	// CreatedAt 是记录时间。
	CreatedAt time.Time `json:"createdAt"`
}

// VerdictStore 持久化审核结论。结论按站点作用域隔离。
type VerdictStore interface {
	Save(ctx context.Context, scope contracts.Scope, verdict Verdict) error
	Get(ctx context.Context, scope contracts.Scope, artifactID int64) (Verdict, error)
}

// Reviewer 是独立验收角色。它使用独立上下文，不继承 writer 的期望结论。
type Reviewer struct {
	actor     Actor
	store     VerdictStore
	artifacts *store.Store
	mu        sync.Mutex
}

// NewReviewer 创建 reviewer；非 reviewer 角色直接失败。
// artifacts 可为 nil，表示无法核对证据对象是否存在。
func NewReviewer(actor Actor, verdicts VerdictStore, artifacts *store.Store) (*Reviewer, error) {
	if actor.Role != RoleReviewer {
		return nil, &contracts.Error{
			Code:    CodeReviewerRoleRequired,
			Message: "只有 reviewer 角色可以独立验收",
			Details: mustRaw(map[string]string{"role": string(actor.Role)}),
		}
	}
	if verdicts == nil {
		return nil, &contracts.Error{Code: CodeVerdictInvalid, Message: "缺少结论存储"}
	}
	return &Reviewer{actor: actor, store: verdicts, artifacts: artifacts}, nil
}

// Verify 读取指定证据对象的当前结论；无结论时返回明确错误。
func (r *Reviewer) Verify(ctx context.Context, scope contracts.Scope, artifactID int64) (Verdict, error) {
	if err := scope.Validate(); err != nil {
		return Verdict{}, err
	}
	if artifactID <= 0 {
		return Verdict{}, &contracts.Error{Code: CodeVerdictInvalid, Message: "artifactID 必须为正数"}
	}
	if r.artifacts != nil {
		if _, err := r.artifacts.GetArtifact(ctx, scope, artifactID); err != nil {
			return Verdict{}, &contracts.Error{
				Code:    CodeArtifactNotFound,
				Message: "验收对象不存在或不在当前站点",
				Details: mustRaw(map[string]any{"artifactId": artifactID}),
			}
		}
	}
	return r.store.Get(ctx, scope, artifactID)
}

// Record 写入一条独立验收结论。拒绝 writer 自审、非 reviewer 角色与代签。
func (r *Reviewer) Record(ctx context.Context, scope contracts.Scope, verdict Verdict) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if r.actor.Role != RoleReviewer {
		return &contracts.Error{
			Code:    CodeReviewerRoleRequired,
			Message: "只有 reviewer 角色可以记录验收结论",
			Details: mustRaw(map[string]string{"role": string(r.actor.Role)}),
		}
	}
	if verdict.Writer == "" {
		return &contracts.Error{Code: CodeVerdictInvalid, Message: "必须记录产出方 writer"}
	}
	// 自审优先判定：writer 与 reviewer 相同，或当前执行者就是 writer。
	if verdict.Writer == r.actor.ID || (verdict.Reviewer != "" && verdict.Writer == verdict.Reviewer) {
		return &contracts.Error{
			Code:    CodeWriterCannotAudit,
			Message: "writer 不能写入自己的审核结论",
			Details: mustRaw(map[string]string{"writer": verdict.Writer}),
		}
	}
	if verdict.Reviewer != "" && verdict.Reviewer != r.actor.ID {
		return &contracts.Error{
			Code:    CodeVerdictInvalid,
			Message: "reviewer 不能代签他人的结论",
			Details: mustRaw(map[string]string{"reviewer": verdict.Reviewer, "actor": r.actor.ID}),
		}
	}
	switch verdict.Decision {
	case VerdictPass, VerdictRevise, VerdictReject, VerdictBlocked:
	default:
		return &contracts.Error{
			Code:    CodeVerdictInvalid,
			Message: "未知的审核结论: " + string(verdict.Decision),
		}
	}
	if verdict.ArtifactID > 0 && r.artifacts != nil {
		if _, err := r.artifacts.GetArtifact(ctx, scope, verdict.ArtifactID); err != nil {
			return &contracts.Error{
				Code:    CodeArtifactNotFound,
				Message: "验收对象不存在或不在当前站点",
				Details: mustRaw(map[string]any{"artifactId": verdict.ArtifactID}),
			}
		}
	}
	verdict.Reviewer = r.actor.ID
	if verdict.CreatedAt.IsZero() {
		verdict.CreatedAt = time.Now().UTC()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.store.Save(ctx, scope, verdict)
}

// MemoryVerdictStore 是进程内的结论存储，用于测试与离线场景。
type MemoryVerdictStore struct {
	mu     sync.Mutex
	bySite map[string]map[int64]Verdict
}

// NewMemoryVerdictStore 创建进程内结论存储。
func NewMemoryVerdictStore() *MemoryVerdictStore {
	return &MemoryVerdictStore{bySite: make(map[string]map[int64]Verdict)}
}

// Save 写入结论；同一证据对象只保留最新结论。
func (m *MemoryVerdictStore) Save(_ context.Context, scope contracts.Scope, verdict Verdict) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := siteKey(scope)
	bucket := m.bySite[key]
	if bucket == nil {
		bucket = make(map[int64]Verdict)
		m.bySite[key] = bucket
	}
	bucket[verdict.ArtifactID] = verdict
	return nil
}

// Get 读取结论；不存在时返回明确错误。
func (m *MemoryVerdictStore) Get(_ context.Context, scope contracts.Scope, artifactID int64) (Verdict, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if verdict, ok := m.bySite[siteKey(scope)][artifactID]; ok {
		return verdict, nil
	}
	return Verdict{}, &contracts.Error{
		Code:    CodeArtifactNotFound,
		Message: "没有该证据对象的审核结论",
		Details: mustRaw(map[string]any{"artifactId": artifactID}),
	}
}

// siteKey 生成站点隔离键。
func siteKey(scope contracts.Scope) string {
	return fmt.Sprintf("%d/%d", scope.WorkspaceID, scope.SiteID)
}

// StoreVerdictStore 把审核结论作为追加证据持久化。
// 结论正文存入 artifacts 的 location 字段（JSON），每次验收追加新行，不覆盖历史。
// 表结构沿用 T02 的 artifacts，不新增迁移。
type StoreVerdictStore struct {
	store *store.Store
}

// NewStoreVerdictStore 创建基于 artifacts 的结论存储。
func NewStoreVerdictStore(st *store.Store) *StoreVerdictStore {
	return &StoreVerdictStore{store: st}
}

// Save 追加一条 review_verdict 证据行。
func (s *StoreVerdictStore) Save(ctx context.Context, scope contracts.Scope, verdict Verdict) error {
	body, err := json.Marshal(verdict)
	if err != nil {
		return &contracts.Error{Code: CodeVerdictInvalid, Message: "结论序列化失败: " + err.Error()}
	}
	if _, err := s.store.CreateArtifact(ctx, scope, "review_verdict", sha256Hex(body),
		fmt.Sprintf("verdict://artifact/%d", verdict.ArtifactID), string(body), verdict.CreatedAt); err != nil {
		return fmt.Errorf("保存审核结论失败: %w", err)
	}
	return nil
}

// Get 读取指定证据对象最新一条结论。
func (s *StoreVerdictStore) Get(ctx context.Context, scope contracts.Scope, artifactID int64) (Verdict, error) {
	var location string
	err := s.store.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT location FROM artifacts
			WHERE kind = 'review_verdict' AND uri = $1
			ORDER BY id DESC LIMIT 1
		`, fmt.Sprintf("verdict://artifact/%d", artifactID)).Scan(&location)
	})
	if err != nil {
		return Verdict{}, &contracts.Error{
			Code:    CodeArtifactNotFound,
			Message: "没有该证据对象的审核结论",
			Details: mustRaw(map[string]any{"artifactId": artifactID}),
		}
	}
	var verdict Verdict
	if err := json.Unmarshal([]byte(location), &verdict); err != nil {
		return Verdict{}, &contracts.Error{Code: CodeVerdictInvalid, Message: "审核结论无法解析: " + err.Error()}
	}
	return verdict, nil
}
