package usecase

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/tsutsumi389/nakamise-service-kit/authn"

	"github.com/tsutsumi389/nakamise-accounting/internal/domain"
)

const (
	issueInterval = 5 * time.Second
	issueBatch    = 100
)

// Invoice は請求書を発行し、注文した人と店舗に見せる。
type Invoice struct {
	Store    Store
	Services Services
	Log      *slog.Logger
}

// Get は請求書を返す。会員には、自分の注文のものだけを見せる。
func (u Invoice) Get(ctx context.Context, sellerOrderID string) (*domain.Invoice, error) {
	if err := authn.RequireKind(ctx, authn.KindMember, authn.KindSeller, authn.KindStaff); err != nil {
		return nil, err
	}
	v, err := u.Store.GetInvoice(ctx, sellerOrderID)
	if err != nil {
		return nil, err
	}
	if me, _ := authn.FromContext(ctx); me.Kind == authn.KindMember {
		if me.Subject != v.Buyer {
			return nil, domain.ErrInvoiceNotFound
		}
		return v, nil
	}
	return v, authn.RequireShopOrStaff(ctx, v.ShopID, "accountant", "support", "admin")
}

// Run は、発送した注文の請求書を ctx が終わるまで発行し続ける。複数台で動かしてもよい。
func (u Invoice) Run(ctx context.Context) error {
	for {
		if err := u.IssueAll(ctx); err != nil && ctx.Err() == nil {
			u.Log.ErrorContext(ctx, "請求書を発行できませんでした。後でやり直します", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(issueInterval):
		}
	}
}

// IssueAll は、待っている請求書を発行する。1つで失敗しても、残りは発行する。
func (u Invoice) IssueAll(ctx context.Context) error {
	list, err := u.Store.InvoicesToIssue(ctx, issueBatch)
	if err != nil {
		return err
	}
	var errs []error
	for _, v := range list {
		by, err := u.Services.Issuer(ctx, v.ShopID)
		if err == nil {
			v.Issue(by)
			err = u.Store.SaveIssued(ctx, v)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("店舗別注文 %s: %w", v.SellerOrderID, err))
		}
	}
	return errors.Join(errs...)
}
