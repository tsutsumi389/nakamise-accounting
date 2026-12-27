// Package services は、seller と payment のAPIを呼ぶ。
package services

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"connectrpc.com/connect"
	paymentv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/payment/v1"
	"github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/payment/v1/paymentv1connect"
	sellerv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/seller/v1"
	"github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/seller/v1/sellerv1connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/tsutsumi389/nakamise-accounting/internal/domain"
)

// movementsTimeout は、期間の長い突き合わせを待つ長さ。
const movementsTimeout = 30 * time.Second

// Services は usecase.Services の実装。
type Services struct {
	seller  sellerv1connect.SellerServiceClient
	payment paymentv1connect.PaymentServiceClient
}

func New(c *http.Client, url string, opts connect.ClientOption) *Services {
	return &Services{seller: sellerv1connect.NewSellerServiceClient(c, url, opts), payment: paymentv1connect.NewPaymentServiceClient(c, url, opts)}
}

func (s *Services) Issuer(ctx context.Context, shopID string) (domain.Issuer, error) {
	r, err := s.seller.GetShop(ctx, connect.NewRequest(&sellerv1.GetShopRequest{ShopId: shopID}))
	if err != nil {
		return domain.Issuer{}, err
	}
	p := r.Msg.GetShop().GetProfile()
	return domain.Issuer{LegalName: p.GetLegalName(), Address: p.GetAddress(), RegistrationNumber: p.GetInvoiceRegistrationNumber()}, nil
}

var kinds = map[paymentv1.MovementKind]domain.JournalKind{
	paymentv1.MovementKind_MOVEMENT_KIND_CHARGE: domain.KindSale,
	paymentv1.MovementKind_MOVEMENT_KIND_REFUND: domain.KindRefund,
	paymentv1.MovementKind_MOVEMENT_KIND_PAYOUT: domain.KindPayout,
}

func (s *Services) Movements(ctx context.Context, from, to time.Time) ([]domain.Movement, error) {
	ctx, cancel := context.WithTimeout(ctx, movementsTimeout)
	defer cancel()
	r, err := s.payment.ListMovements(ctx, connect.NewRequest(&paymentv1.ListMovementsRequest{From: timestamppb.New(from), To: timestamppb.New(to)}))
	if err != nil {
		return nil, err
	}
	res := make([]domain.Movement, len(r.Msg.GetMovements()))
	for i, m := range r.Msg.GetMovements() {
		kind, ok := kinds[m.GetKind()]
		if !ok {
			return nil, fmt.Errorf("知らない種類のお金の動きです: %v", m.GetKind())
		}
		res[i] = domain.Movement{
			Transaction: domain.Transaction{Kind: kind, ID: m.GetId(), Amount: m.GetRecordedYen(), At: m.GetOccurredAt().AsTime()}, Provider: m.GetProviderYen(),
		}
	}
	return res, nil
}
