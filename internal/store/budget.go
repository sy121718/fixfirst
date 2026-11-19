package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"mygo-seo/internal/contracts"
	"mygo-seo/internal/policy"
)

// ReserveBudget 以 numeric 原子预留预算；余额不足时显式失败。
func (s *Store) ReserveBudget(ctx context.Context, scope contracts.Scope, currency, amount string) (string, error) {
	if err := requireSiteScope(scope); err != nil {
		return "", err
	}
	if err := policy.PositiveAmount(amount); err != nil {
		return "", &contracts.Error{
			Code:    contracts.CodeInvalidAmount,
			Message: err.Error(),
		}
	}
	var reservationID string
	err := s.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE budgets
			SET reserved_amount = reserved_amount + $3::numeric
			WHERE workspace_id = $1
			  AND site_id = $2
			  AND currency = $4
			  AND limit_amount - spent_amount - reserved_amount >= $3::numeric
		`, scope.WorkspaceID, scope.SiteID, amount, currency)
		if err != nil {
			return fmt.Errorf("预留预算失败: %w", err)
		}
		if tag.RowsAffected() == 0 {
			var exists bool
			if err := tx.QueryRow(ctx, `
				SELECT EXISTS(
					SELECT 1 FROM budgets WHERE workspace_id = $1 AND site_id = $2 AND currency = $3
				)`, scope.WorkspaceID, scope.SiteID, currency).Scan(&exists); err != nil {
				return fmt.Errorf("检查预算失败: %w", err)
			}
			if !exists {
				return &contracts.Error{
					Code:    contracts.CodeBudgetMissing,
					Message: "站点未配置预算",
					Details: mustJSON(map[string]any{"currency": currency}),
				}
			}
			return &contracts.Error{
				Code:    contracts.CodeBudgetExceeded,
				Message: "预算余额不足",
				Details: mustJSON(map[string]any{"currency": currency, "amount": amount}),
			}
		}
		return tx.QueryRow(ctx, `
			INSERT INTO budget_reservations(workspace_id, site_id, currency, amount)
			VALUES ($1, $2, $4, $3::numeric)
			RETURNING id::text
		`, scope.WorkspaceID, scope.SiteID, amount, currency).Scan(&reservationID)
	})
	if err != nil {
		return "", err
	}
	return reservationID, nil
}

// SettleBudget 结算预留：释放预留额度并记录实际费用。
func (s *Store) SettleBudget(ctx context.Context, scope contracts.Scope, reservationID, actual string) error {
	if err := requireSiteScope(scope); err != nil {
		return err
	}
	if err := policy.ValidateAmount(actual); err != nil {
		return &contracts.Error{Code: contracts.CodeInvalidAmount, Message: err.Error()}
	}
	return s.WithScope(ctx, scope, func(ctx context.Context, tx pgx.Tx) error {
		var currency, reserved string
		err := tx.QueryRow(ctx, `
			UPDATE budget_reservations
			SET status = 'settled', settled_at = now()
			WHERE id = $1::uuid
			  AND workspace_id = $2
			  AND site_id = $3
			  AND status = 'reserved'
			  AND amount >= $4::numeric
			RETURNING currency, amount::text
		`, reservationID, scope.WorkspaceID, scope.SiteID, actual).Scan(&currency, &reserved)
		if isNotFound(err) {
			var status string
			checkErr := tx.QueryRow(ctx, `
				SELECT status FROM budget_reservations
				WHERE id = $1::uuid AND workspace_id = $2 AND site_id = $3
			`, reservationID, scope.WorkspaceID, scope.SiteID).Scan(&status)
			if isNotFound(checkErr) {
				return &contracts.Error{
					Code:    contracts.CodeReservationNotFound,
					Message: "预算预留不存在",
					Details: mustJSON(map[string]string{"reservationId": reservationID}),
				}
			}
			if checkErr != nil {
				return checkErr
			}
			if status != "reserved" {
				return &contracts.Error{
					Code:    contracts.CodeReservationNotFound,
					Message: "预算预留不是可结算状态",
					Details: mustJSON(map[string]any{"reservationId": reservationID, "status": status}),
				}
			}
			return &contracts.Error{
				Code:    contracts.CodeInvalidAmount,
				Message: "实际费用不能超过预留金额",
				Details: mustJSON(map[string]any{"actual": actual, "status": status}),
			}
		}
		if err != nil {
			return fmt.Errorf("结算预留失败: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE budgets
			SET reserved_amount = reserved_amount - $3::numeric,
			    spent_amount = spent_amount + $4::numeric
			WHERE workspace_id = $1 AND site_id = $2 AND currency = $5
		`, scope.WorkspaceID, scope.SiteID, reserved, actual, currency); err != nil {
			return fmt.Errorf("更新预算余额失败: %w", err)
		}
		return nil
	})
}
