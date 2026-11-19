package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/policy"
)

// CheckApproval 校验审批绑定的操作、对象、参数哈希与有效期。
func (s *Store) CheckApproval(ctx context.Context, request contracts.Request) error {
	if request.ApprovalID == "" {
		return &contracts.Error{
			Code:    contracts.CodeApprovalRequired,
			Message: "该操作需要审批",
			Details: mustJSON(map[string]string{"operation": request.Operation}),
		}
	}
	if err := request.Scope.Validate(); err != nil {
		return err
	}
	paramsHash, err := policy.HashParams(request.Params)
	if err != nil {
		return &contracts.Error{Code: contracts.CodeInvalidParams, Message: err.Error()}
	}
	target := policy.Target(request.Params)

	var operation, approvedTarget, approvedHash, status string
	var expiresAt time.Time
	err = s.WithScope(ctx, request.Scope, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT operation, target, params_hash, status, expires_at
			FROM approvals
			WHERE id = $1::uuid
		`, request.ApprovalID).Scan(&operation, &approvedTarget, &approvedHash, &status, &expiresAt)
	})
	if isNotFound(err) {
		return approvalMismatch(request, "审批不存在或不在当前站点")
	}
	if err != nil {
		return fmt.Errorf("读取审批失败: %w", err)
	}
	if status != "approved" {
		return approvalMismatch(request, "审批未批准")
	}
	if !time.Now().Before(expiresAt) {
		return &contracts.Error{
			Code:    contracts.CodeApprovalExpired,
			Message: "审批已过期",
			Details: mustJSON(map[string]string{"approvalId": request.ApprovalID}),
		}
	}
	if operation != request.Operation {
		return approvalMismatch(request, "审批操作与请求不一致")
	}
	if approvedHash != paramsHash {
		return approvalMismatch(request, "审批参数哈希与请求不一致")
	}
	if approvedTarget != target {
		return approvalMismatch(request, "审批对象与请求不一致")
	}
	return nil
}

func approvalMismatch(request contracts.Request, message string) *contracts.Error {
	return &contracts.Error{
		Code:    contracts.CodeApprovalMismatch,
		Message: message,
		Details: mustJSON(map[string]string{
			"operation":  request.Operation,
			"approvalId": request.ApprovalID,
		}),
	}
}
