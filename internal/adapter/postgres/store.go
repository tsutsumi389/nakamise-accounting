// Package postgres は会計の記録と請求書を PostgreSQL に保存する。
package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	kitpg "github.com/tsutsumi389/nakamise-service-kit/postgres"

	"github.com/tsutsumi389/nakamise-accounting/internal/adapter/postgres/sqlcgen"
	"github.com/tsutsumi389/nakamise-accounting/internal/domain"
)

// Store は usecase.Store の実装。
type Store struct{ pool *pgxpool.Pool }

func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

func (s *Store) q() *sqlcgen.Queries { return sqlcgen.New(s.pool) }

// Record は仕訳を足し、残高を変える。すでにある仕訳は数えない。
func Record(ctx context.Context, tx pgx.Tx, list []domain.Entry) error {
	q := sqlcgen.New(tx)
	for _, e := range list {
		n, err := q.InsertEntry(ctx, sqlcgen.InsertEntryParams{
			ID: uuid.NewV7().String(), Kind: string(e.Kind), Debit: string(e.Debit), Credit: string(e.Credit), AmountYen: e.Amount,
			ShopID: e.ShopID, Reference: e.Reference, TransactionID: e.TransactionID, OccurredAt: e.At,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			continue
		}
		delta := e.Delta()
		// 同時に動く処理が互いを待ち続けないよう、いつも同じ順で占有する。
		for _, a := range []domain.Account{domain.CommissionRevenue, domain.ConsumptionTax, domain.PromotionExpense, domain.ProviderReceivable, domain.ShopDeposit} {
			if d, ok := delta[a]; ok {
				if err := q.AddBalance(ctx, sqlcgen.AddBalanceParams{Account: string(a), ShopID: e.ShopID, AmountYen: d}); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// PutInvoiceOrder は、成立した注文の中身を請求書のために残す。
func PutInvoiceOrder(ctx context.Context, tx pgx.Tx, v *domain.Invoice) error {
	lines, err := json.Marshal(v.Lines)
	if err != nil {
		return err
	}
	taxes, err := json.Marshal(v.Taxes)
	if err != nil {
		return err
	}
	return sqlcgen.New(tx).PutInvoiceOrder(ctx, sqlcgen.PutInvoiceOrderParams{
		SellerOrderID: v.SellerOrderID, ShopID: v.ShopID, Buyer: v.Buyer, OrderNumber: v.OrderNumber, Position: int32(v.Position),
		ShopName: v.ShopName, Lines: lines, ShippingFeeYen: v.ShippingFee, TotalYen: v.Total, Taxes: taxes,
		DiscountYen: v.Discount, MallDiscountYen: v.MallDiscount, Points: v.Points,
	})
}

// PutInvoiceShipped は、発送した時刻を残す。
func PutInvoiceShipped(ctx context.Context, tx pgx.Tx, shopID, sellerOrderID string, at time.Time) error {
	return sqlcgen.New(tx).PutInvoiceShipped(ctx, sqlcgen.PutInvoiceShippedParams{
		SellerOrderID: sellerOrderID, ShopID: shopID, ShippedAt: pgtype.Timestamptz{Time: at, Valid: true},
	})
}

// AddCreditNote は、返品の明細を残す。
func AddCreditNote(ctx context.Context, tx pgx.Tx, c domain.CreditNote) error {
	taxes, err := json.Marshal(c.Taxes)
	if err != nil {
		return err
	}
	return sqlcgen.New(tx).InsertCreditNote(ctx, sqlcgen.InsertCreditNoteParams{
		ReturnID: c.ReturnID, ShopID: c.ShopID, SellerOrderID: c.SellerOrderID, AmountYen: c.Amount, Taxes: taxes, IssuedAt: c.IssuedAt,
	})
}

func (s *Store) Balances(ctx context.Context) ([]domain.Balance, error) {
	rows, err := s.q().ListBalances(ctx)
	if err != nil {
		return nil, err
	}
	res := make([]domain.Balance, len(rows))
	for i, r := range rows {
		res[i] = domain.Balance{Account: domain.Account(r.Account), ShopID: r.ShopID, Amount: r.AmountYen}
	}
	return res, nil
}

func (s *Store) Journal(ctx context.Context, from, to time.Time, before string, limit int) ([]domain.Entry, error) {
	return entries(s.q().ListJournal(ctx, sqlcgen.ListJournalParams{Since: from, Until: to, Before: before, MaxRows: int32(limit)}))
}

func (s *Store) FullJournal(ctx context.Context, from, to time.Time) ([]domain.Entry, error) {
	return entries(s.q().ExportJournal(ctx, sqlcgen.ExportJournalParams{Since: from, Until: to}))
}

func entries(rows []sqlcgen.Journal, err error) ([]domain.Entry, error) {
	if err != nil {
		return nil, err
	}
	res := make([]domain.Entry, len(rows))
	for i, r := range rows {
		res[i] = domain.Entry{
			ID: r.ID, Kind: domain.JournalKind(r.Kind), Debit: domain.Account(r.Debit), Credit: domain.Account(r.Credit), Amount: r.AmountYen,
			ShopID: r.ShopID, Reference: r.Reference, TransactionID: r.TransactionID, At: r.OccurredAt,
		}
	}
	return res, nil
}

func (s *Store) GetInvoice(ctx context.Context, sellerOrderID string) (*domain.Invoice, error) {
	row, err := s.q().GetInvoice(ctx, sellerOrderID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrInvoiceNotFound
	}
	if err != nil {
		return nil, err
	}
	v, err := invoice(row)
	if err != nil {
		return nil, err
	}
	notes, err := s.q().ListCreditNotes(ctx, sellerOrderID)
	if err != nil {
		return nil, err
	}
	for _, n := range notes {
		c := domain.CreditNote{ReturnID: n.ReturnID, ShopID: n.ShopID, SellerOrderID: n.SellerOrderID, Amount: n.AmountYen, IssuedAt: n.IssuedAt}
		if err := json.Unmarshal(n.Taxes, &c.Taxes); err != nil {
			return nil, err
		}
		v.Credits = append(v.Credits, c)
	}
	return v, nil
}

func (s *Store) InvoicesToIssue(ctx context.Context, limit int) ([]*domain.Invoice, error) {
	rows, err := s.q().ListInvoicesToIssue(ctx, int32(limit))
	if err != nil {
		return nil, err
	}
	res := make([]*domain.Invoice, len(rows))
	for i, r := range rows {
		if res[i], err = invoice(r); err != nil {
			return nil, err
		}
	}
	return res, nil
}

func (s *Store) SaveIssued(ctx context.Context, v *domain.Invoice) error {
	return s.q().IssueInvoice(ctx, sqlcgen.IssueInvoiceParams{
		SellerOrderID: v.SellerOrderID, Number: v.Number, LegalName: v.Issuer.LegalName, Address: v.Issuer.Address, RegistrationNumber: v.Issuer.RegistrationNumber,
	})
}

func invoice(r sqlcgen.Invoice) (*domain.Invoice, error) {
	v := &domain.Invoice{
		SellerOrderID: r.SellerOrderID, ShopID: r.ShopID, Buyer: r.Buyer, OrderNumber: r.OrderNumber, Position: int(r.Position), ShopName: r.ShopName,
		ShippingFee: r.ShippingFeeYen, Total: r.TotalYen, Discount: r.DiscountYen, MallDiscount: r.MallDiscountYen, Points: r.Points, ShippedAt: r.ShippedAt.Time, Number: r.Number,
		Issuer: domain.Issuer{LegalName: r.LegalName, Address: r.Address, RegistrationNumber: r.RegistrationNumber},
	}
	return v, errors.Join(json.Unmarshal(r.Lines, &v.Lines), json.Unmarshal(r.Taxes, &v.Taxes))
}

func (s *Store) Transactions(ctx context.Context, from, to time.Time, ids []string) ([]domain.Transaction, error) {
	rows, err := s.q().ListTransactions(ctx, sqlcgen.ListTransactionsParams{Since: from, Until: to, Ids: ids})
	if err != nil {
		return nil, err
	}
	res := make([]domain.Transaction, len(rows))
	for i, r := range rows {
		res[i] = domain.Transaction{Kind: domain.JournalKind(r.Kind), ID: r.TransactionID, Amount: r.AmountYen, At: r.OccurredAt}
	}
	return res, nil
}

func (s *Store) SaveReconciliation(ctx context.Context, at time.Time, list []domain.Discrepancy) error {
	return kitpg.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		if last, err := q.LockReconciliation(ctx); err != nil || last.Time.After(at) { // 別の1台が、後から始めて先に終えた
			return err
		}
		if err := q.ClearDiscrepancies(ctx); err != nil {
			return err
		}
		rows := make([]sqlcgen.InsertDiscrepanciesParams, len(list))
		for i, d := range list {
			rows[i] = sqlcgen.InsertDiscrepanciesParams{
				Position: int32(i), Kind: string(d.Kind), Reference: d.ID, RecordedYen: d.Recorded, OtherYen: d.Other, OccurredAt: d.At,
			}
		}
		if _, err := q.InsertDiscrepancies(ctx, rows); err != nil {
			return err
		}
		return q.SetCheckedAt(ctx, pgtype.Timestamptz{Time: at, Valid: true})
	})
}

func (s *Store) Reconciliation(ctx context.Context) (at time.Time, list []domain.Discrepancy, err error) {
	err = pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		checked, err := q.GetCheckedAt(ctx)
		if err != nil {
			return err
		}
		at = checked.Time
		rows, err := q.ListDiscrepancies(ctx)
		for _, r := range rows {
			list = append(list, domain.Discrepancy{Kind: domain.DiscrepancyKind(r.Kind), ID: r.Reference, Recorded: r.RecordedYen, Other: r.OtherYen, At: r.OccurredAt})
		}
		return err
	})
	return at, list, err
}
