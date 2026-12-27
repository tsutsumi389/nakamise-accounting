package usecase

import (
	"context"
	"encoding/csv"
	"strconv"
	"strings"
	"time"

	"github.com/tsutsumi389/nakamise-service-kit/authn"

	"github.com/tsutsumi389/nakamise-accounting/internal/domain"
)

// Read は、経理の担当に会計の記録を見せる。
type Read struct{ Store Store }

func requireAccountant(ctx context.Context) error {
	return authn.RequireStaffRole(ctx, "accountant", "admin")
}

func (u Read) Balances(ctx context.Context) ([]domain.Balance, error) {
	if err := requireAccountant(ctx); err != nil {
		return nil, err
	}
	return u.Store.Balances(ctx)
}

func (u Read) Journal(ctx context.Context, month, before string, limit int) ([]domain.Entry, error) {
	if err := requireAccountant(ctx); err != nil {
		return nil, err
	}
	from, to, err := domain.Month(month)
	if err != nil {
		return nil, err
	}
	return u.Store.Journal(ctx, from, to, before, limit)
}

// Export は、1か月分の仕訳を CSV にする。
func (u Read) Export(ctx context.Context, month string) (string, error) {
	if err := requireAccountant(ctx); err != nil {
		return "", err
	}
	from, to, err := domain.Month(month)
	if err != nil {
		return "", err
	}
	list, err := u.Store.FullJournal(ctx, from, to)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	w := csv.NewWriter(&b)
	_ = w.Write([]string{"取引日", "種類", "借方勘定科目", "貸方勘定科目", "金額", "店舗ID", "取引ID"})
	for _, e := range list {
		_ = w.Write([]string{
			e.At.In(domain.JST).Format("2006/01/02"), domain.KindNames[e.Kind], domain.AccountNames[e.Debit], domain.AccountNames[e.Credit],
			strconv.FormatInt(e.Amount, 10), e.ShopID, e.Reference,
		})
	}
	w.Flush()
	return b.String(), w.Error()
}

func (u Read) Discrepancies(ctx context.Context) (time.Time, []domain.Discrepancy, error) {
	if err := requireAccountant(ctx); err != nil {
		return time.Time{}, nil, err
	}
	return u.Store.Reconciliation(ctx)
}
