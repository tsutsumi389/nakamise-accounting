// Package event は、他のサービスのイベントを受けて、仕訳と請求書のもとを残す。
package event

import (
	"context"

	"github.com/jackc/pgx/v5"
	fulfillmentv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/fulfillment/v1"
	orderv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/order/v1"
	paymentv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/payment/v1"
	settlementv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/settlement/v1"
	"github.com/tsutsumi389/nakamise-service-kit/event"

	"github.com/tsutsumi389/nakamise-accounting/internal/adapter/convert"
	"github.com/tsutsumi389/nakamise-accounting/internal/adapter/postgres"
	"github.com/tsutsumi389/nakamise-accounting/internal/domain"
)

// Subscribe は、売上、発送、返品、返金、手数料、支払いを受ける処理を登録する。
func Subscribe(s *event.Subscriber) {
	event.On(s, func(ctx context.Context, tx pgx.Tx, m event.Meta, e *orderv1.OrderConfirmed) error {
		for i, so := range e.GetSellerOrders() {
			if err := postgres.Record(ctx, tx, domain.Sale(so.GetShopId(), so.GetId(), e.GetPaymentId(), so.GetTotalYen(), m.OccurredAt)); err != nil {
				return err
			}
			if err := postgres.PutInvoiceOrder(ctx, tx, &domain.Invoice{
				SellerOrderID: so.GetId(), ShopID: so.GetShopId(), Buyer: e.GetBuyerSubject(), OrderNumber: e.GetOrderNumber(), Position: i + 1,
				ShopName: so.GetShopName(), Lines: convert.Lines(so.GetLines()), ShippingFee: so.GetShippingFeeYen(), Total: so.GetTotalYen(),
				Taxes: convert.Taxes(so.GetTaxes()),
			}); err != nil {
				return err
			}
		}
		return nil
	})
	event.On(s, func(ctx context.Context, tx pgx.Tx, m event.Meta, e *fulfillmentv1.ShipmentShipped) error {
		return postgres.PutInvoiceShipped(ctx, tx, m.ShopID, e.GetSellerOrderId(), m.OccurredAt)
	})
	event.On(s, func(ctx context.Context, tx pgx.Tx, m event.Meta, e *orderv1.ReturnCompleted) error {
		if e.GetRefundYen() == 0 { // 返品を受け入れなかった
			return nil
		}
		return postgres.AddCreditNote(ctx, tx, domain.CreditNote{
			ReturnID: e.GetReturnId(), ShopID: m.ShopID, SellerOrderID: e.GetSellerOrderId(), Amount: e.GetRefundYen(),
			Taxes: convert.Taxes(e.GetTaxes()), IssuedAt: m.OccurredAt,
		})
	})
	event.On(s, func(ctx context.Context, tx pgx.Tx, m event.Meta, e *paymentv1.PaymentRefunded) error {
		return postgres.Record(ctx, tx, domain.Refund(m.ShopID, e.GetRefundId(), e.GetAmountYen(), m.OccurredAt))
	})
	event.On(s, func(ctx context.Context, tx pgx.Tx, m event.Meta, e *settlementv1.SettlementClosed) error {
		return postgres.Record(ctx, tx, domain.Commission(m.ShopID, e.GetSettlementId(), e.GetCommissionYen(), e.GetCommissionTaxYen(), m.OccurredAt))
	})
	event.On(s, func(ctx context.Context, tx pgx.Tx, m event.Meta, e *paymentv1.PayoutSucceeded) error {
		return postgres.Record(ctx, tx, domain.Payout(m.ShopID, e.GetPayoutId(), e.GetAmountYen(), m.OccurredAt))
	})
}
