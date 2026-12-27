// Package usecase は、操作と定期処理を1ファイルに1つずつ持つ。
package usecase

import (
	"context"
	"time"

	"github.com/tsutsumi389/nakamise-accounting/internal/domain"
)

// Store は会計の記録と請求書の保存先。実装は adapter/postgres にある。
type Store interface {
	Balances(ctx context.Context) ([]domain.Balance, error)
	// Journal は、from 以上、to 未満の仕訳を、before より前から新しい順に返す。
	Journal(ctx context.Context, from, to time.Time, before string, limit int) ([]domain.Entry, error)
	// FullJournal は、from 以上、to 未満のすべての仕訳を古い順に返す。
	FullJournal(ctx context.Context, from, to time.Time) ([]domain.Entry, error)

	// GetInvoice は、返品の明細も返す。発行していなければ domain.ErrInvoiceNotFound を返す。
	GetInvoice(ctx context.Context, sellerOrderID string) (*domain.Invoice, error)
	// InvoicesToIssue は、発送したのに発行していない請求書を、古い順に返す。
	InvoicesToIssue(ctx context.Context, limit int) ([]*domain.Invoice, error)
	// SaveIssued は、発行の内容を保存する。すでに発行していれば何もしない。
	SaveIssued(ctx context.Context, v *domain.Invoice) error

	// Transactions は、from 以上、to 未満の記録と、ids の記録を返す。
	Transactions(ctx context.Context, from, to time.Time, ids []string) ([]domain.Transaction, error)
	// SaveReconciliation は、前の突き合わせの結果を置き換える。
	SaveReconciliation(ctx context.Context, at time.Time, list []domain.Discrepancy) error
	// Reconciliation は、最後の突き合わせの結果を返す。まだなら at はゼロ値。
	Reconciliation(ctx context.Context) (at time.Time, list []domain.Discrepancy, err error)
}

// Services は、呼び出す他のサービス。実装は adapter/services にある。
type Services interface {
	Issuer(ctx context.Context, shopID string) (domain.Issuer, error)
	Movements(ctx context.Context, from, to time.Time) ([]domain.Movement, error)
}
