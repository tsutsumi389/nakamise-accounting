// Package rpc は、APIの要求と返答を業務の言葉に置き換える。
package rpc

import (
	"context"
	"errors"
	"uuid"

	"connectrpc.com/connect"
	accountingv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/accounting/v1"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/tsutsumi389/nakamise-accounting/internal/adapter/convert"
	"github.com/tsutsumi389/nakamise-accounting/internal/domain"
	"github.com/tsutsumi389/nakamise-accounting/internal/usecase"
)

const (
	defaultPageSize = 50
	maxPageSize     = 100
)

// Handler は AccountingService の実装。
type Handler struct {
	Read    usecase.Read
	Invoice usecase.Invoice
}

func (h *Handler) GetInvoice(ctx context.Context, req *connect.Request[accountingv1.GetInvoiceRequest]) (*connect.Response[accountingv1.GetInvoiceResponse], error) {
	if !isID(req.Msg.GetSellerOrderId()) {
		return nil, invalid("IDの形式が正しくありません")
	}
	v, err := h.Invoice.Get(ctx, req.Msg.GetSellerOrderId())
	if err != nil {
		return nil, toError(err)
	}
	return connect.NewResponse(&accountingv1.GetInvoiceResponse{Invoice: convert.Invoice(v)}), nil
}

func (h *Handler) GetBalances(ctx context.Context, _ *connect.Request[accountingv1.GetBalancesRequest]) (*connect.Response[accountingv1.GetBalancesResponse], error) {
	list, err := h.Read.Balances(ctx)
	if err != nil {
		return nil, err
	}
	res := &accountingv1.GetBalancesResponse{}
	for _, b := range list {
		switch b.Account {
		case domain.ProviderReceivable:
			res.ProviderReceivableYen += b.Amount
		case domain.CommissionRevenue:
			res.CommissionRevenueYen += b.Amount
		case domain.PromotionExpense:
			res.PromotionExpenseYen += b.Amount
		case domain.ConsumptionTax:
			res.ConsumptionTaxYen += b.Amount
		case domain.ShopDeposit:
			res.ShopDepositYen += b.Amount
			res.Shops = append(res.Shops, &accountingv1.ShopDeposit{ShopId: b.ShopID, DepositYen: b.Amount})
		}
	}
	return connect.NewResponse(res), nil
}

func (h *Handler) ListJournal(ctx context.Context, req *connect.Request[accountingv1.ListJournalRequest]) (*connect.Response[accountingv1.ListJournalResponse], error) {
	before := req.Msg.GetPageToken()
	if before == "" {
		before = uuid.Max().String()
	} else if !isID(before) {
		return nil, invalid("page_token が正しくありません")
	}
	size := int(req.Msg.GetPageSize())
	if size <= 0 {
		size = defaultPageSize
	}
	size = min(size, maxPageSize)
	list, err := h.Read.Journal(ctx, req.Msg.GetMonth(), before, size+1)
	if err != nil {
		return nil, toError(err)
	}
	res := &accountingv1.ListJournalResponse{}
	if len(list) > size {
		list = list[:size]
		res.NextPageToken = list[size-1].ID
	}
	for _, e := range list {
		res.Entries = append(res.Entries, convert.Entry(e))
	}
	return connect.NewResponse(res), nil
}

func (h *Handler) ExportJournal(ctx context.Context, req *connect.Request[accountingv1.ExportJournalRequest]) (*connect.Response[accountingv1.ExportJournalResponse], error) {
	csv, err := h.Read.Export(ctx, req.Msg.GetMonth())
	if err != nil {
		return nil, toError(err)
	}
	return connect.NewResponse(&accountingv1.ExportJournalResponse{Csv: csv}), nil
}

func (h *Handler) ListDiscrepancies(ctx context.Context, _ *connect.Request[accountingv1.ListDiscrepanciesRequest]) (*connect.Response[accountingv1.ListDiscrepanciesResponse], error) {
	at, list, err := h.Read.Discrepancies(ctx)
	if err != nil {
		return nil, err
	}
	res := &accountingv1.ListDiscrepanciesResponse{}
	if !at.IsZero() {
		res.CheckedAt = timestamppb.New(at)
	}
	for _, d := range list {
		res.Discrepancies = append(res.Discrepancies, convert.Discrepancy(d))
	}
	return connect.NewResponse(res), nil
}

func isID(id string) bool {
	u, err := uuid.Parse(id)
	return err == nil && u.String() == id
}

func invalid(msg string) error { return connect.NewError(connect.CodeInvalidArgument, errors.New(msg)) }

// toError は業務のエラーをAPIのエラーに変える。それ以外はそのまま返し、server が中身を隠す。
func toError(err error) error {
	switch {
	case errors.Is(err, domain.ErrInvalidMonth):
		return connect.NewError(connect.CodeInvalidArgument, domain.ErrInvalidMonth)
	case errors.Is(err, domain.ErrInvoiceNotFound):
		return connect.NewError(connect.CodeNotFound, domain.ErrInvoiceNotFound)
	}
	return err
}
