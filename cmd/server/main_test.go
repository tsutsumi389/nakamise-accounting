package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	accountingv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/accounting/v1"
	"github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/accounting/v1/accountingv1connect"
	catalogv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/catalog/v1"
	fulfillmentv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/fulfillment/v1"
	orderv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/order/v1"
	paymentv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/payment/v1"
	settlementv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/settlement/v1"
	"github.com/tsutsumi389/nakamise-service-kit/app"
	"github.com/tsutsumi389/nakamise-service-kit/authn"
	"github.com/tsutsumi389/nakamise-service-kit/event"
	"github.com/tsutsumi389/nakamise-service-kit/postgres"
	"github.com/tsutsumi389/nakamise-service-kit/testkit"
	"google.golang.org/protobuf/proto"

	"github.com/tsutsumi389/nakamise-accounting/db"
	accountpg "github.com/tsutsumi389/nakamise-accounting/internal/adapter/postgres"
	"github.com/tsutsumi389/nakamise-accounting/internal/domain"
	"github.com/tsutsumi389/nakamise-accounting/internal/usecase"
)

// fake は、seller と payment の代わり。
type fake struct {
	mu        sync.Mutex
	down      bool
	movements []domain.Movement
}

func (f *fake) Issuer(_ context.Context, shopID string) (domain.Issuer, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return domain.Issuer{}, errors.New("つながりません")
	}
	return domain.Issuer{LegalName: "株式会社" + shopID, Address: "東京都", RegistrationNumber: "T1234567890123"}, nil
}

func (f *fake) Movements(context.Context, time.Time, time.Time) ([]domain.Movement, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.movements, nil
}

func (f *fake) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

type env struct {
	t     *testing.T
	app   *app.App
	url   string
	fake  *fake
	staff accountingv1connect.AccountingServiceClient // 経理の担当
	sent  int
}

func start(t *testing.T) *env {
	e := &env{t: t, fake: &fake{}}
	e.app, e.url = testkit.Serve(t, db.Migrations(), func(a *app.App) error { return setup(a, e.fake, time.Hour, time.Minute) })
	e.staff = e.as(authn.Principal{Subject: "staff", Kind: authn.KindStaff, Roles: []string{"accountant"}})
	return e
}

func (e *env) as(p authn.Principal) accountingv1connect.AccountingServiceClient {
	return accountingv1connect.NewAccountingServiceClient(http.DefaultClient, e.url, testkit.As(p))
}

func (e *env) publish(shop string, at time.Time, m proto.Message) {
	e.t.Helper()
	e.sent++
	if err := postgres.InTx(e.t.Context(), e.app.DB, func(tx pgx.Tx) error {
		return event.NewOutbox("other").Add(e.t.Context(), tx, shop, at, m)
	}); err != nil {
		e.t.Fatal(err)
	}
}

// settle は、届けたイベントがすべて処理されるのを待つ。
func (e *env) settle() {
	e.t.Helper()
	testkit.Eventually(e.t, "イベントの処理", func() bool { return e.count(`SELECT count(*) FROM kit.inbox`) == e.sent })
}

func (e *env) count(q string, args ...any) (n int) {
	e.t.Helper()
	if err := e.app.DB.QueryRow(e.t.Context(), q, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func newID() string { return uuid.NewV7().String() }

func confirmed(payment, a, b string) *orderv1.OrderConfirmed {
	return &orderv1.OrderConfirmed{OrderId: newID(), OrderNumber: "N-1", BuyerSubject: "buyer", PaymentId: payment, SellerOrders: []*orderv1.SellerOrder{
		{
			Id: a, ShopId: "a", ShopName: "うつわ屋", ShippingFeeYen: 500, TotalYen: 2660,
			Lines: []*orderv1.OrderLine{{SkuId: "s", ProductName: "茶", UnitPriceYen: 1000, Quantity: 2, OptionsYen: 160, AmountYen: 2160, TaxCategory: catalogv1.TaxCategory_TAX_CATEGORY_REDUCED}},
			Taxes: []*orderv1.TaxSummary{
				{TaxCategory: catalogv1.TaxCategory_TAX_CATEGORY_STANDARD, RateBps: 1000, TaxableYen: 500, TaxYen: 45},
				{TaxCategory: catalogv1.TaxCategory_TAX_CATEGORY_REDUCED, RateBps: 800, TaxableYen: 2160, TaxYen: 160},
			},
		},
		{Id: b, ShopId: "b", TotalYen: 1000},
	}}
}

func wantCode(t *testing.T, what string, err error, want connect.Code) {
	t.Helper()
	if err == nil || connect.CodeOf(err) != want {
		t.Fatalf("%s: got %v, want %v", what, err, want)
	}
}

func (e *env) balances(receivable, deposit, revenue, tax int64) {
	e.t.Helper()
	r, err := e.staff.GetBalances(e.t.Context(), connect.NewRequest(&accountingv1.GetBalancesRequest{}))
	if err != nil {
		e.t.Fatal(err)
	}
	b := r.Msg
	if b.GetProviderReceivableYen() != receivable || b.GetShopDepositYen() != deposit || b.GetCommissionRevenueYen() != revenue || b.GetConsumptionTaxYen() != tax {
		e.t.Fatalf("got %v", b)
	}
}

// 売上から支払いまでを記録する。同じイベントの中身が2回届いても、1回だけ数える。
func TestJournal(t *testing.T) {
	e := start(t)
	ctx := t.Context()
	at := time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC) // 日本時間の12月1日
	order := confirmed("p1", newID(), newID())
	for range 2 {
		e.publish("", at, order)
		e.publish("a", at.Add(-time.Second), &paymentv1.PaymentRefunded{RefundId: "r1", AmountYen: 660})
	}
	e.settle()
	e.balances(3000, 3000, 0, 0)
	e.publish("a", at, &settlementv1.SettlementClosed{SettlementId: "s1", CommissionYen: 200, CommissionTaxYen: 18})
	e.publish("a", at, &paymentv1.PayoutSucceeded{PayoutId: "o1", SettlementId: "s1", Attempt: 1, AmountYen: 1800})
	e.publish("b", at, &settlementv1.SettlementClosed{SettlementId: "s2", CommissionYen: -100, CommissionTaxYen: -9})
	e.settle()
	e.balances(1200, 1100, 182-91, 18-9)
	r, err := e.staff.GetBalances(ctx, connect.NewRequest(&accountingv1.GetBalancesRequest{}))
	if err != nil || len(r.Msg.GetShops()) != 1 || r.Msg.GetShops()[0].GetShopId() != "b" { // a の預り金は残っていない
		t.Fatalf("got %v %v", r, err)
	}

	var got int
	token := ""
	for {
		r, err := e.staff.ListJournal(ctx, connect.NewRequest(&accountingv1.ListJournalRequest{Month: "2026-12", PageSize: 3, PageToken: token}))
		if err != nil {
			t.Fatal(err)
		}
		got += len(r.Msg.GetEntries())
		if token = r.Msg.GetNextPageToken(); token == "" {
			break
		}
	}
	if got != 7 { // 売上2、手数料4、支払い1。返金は11月
		t.Fatalf("12月の仕訳が %d 行です", got)
	}
	x, err := e.staff.ExportJournal(ctx, connect.NewRequest(&accountingv1.ExportJournalRequest{Month: "2026-11"}))
	if want := "取引日,種類,借方勘定科目,貸方勘定科目,金額,店舗ID,取引ID\n2026/11/30,返金,預り金,未収入金,660,a,r1\n"; err != nil || x.Msg.GetCsv() != want {
		t.Fatalf("got %v %v", x, err)
	}
	_, err = e.staff.ListJournal(ctx, connect.NewRequest(&accountingv1.ListJournalRequest{Month: "12月"}))
	wantCode(t, "月の形", err, connect.CodeInvalidArgument)

	for _, q := range []string{`UPDATE journal SET amount_yen = 1`, `DELETE FROM journal`} {
		if _, err := e.app.DB.Exec(ctx, q); err == nil || !strings.Contains(err.Error(), "仕訳は") {
			t.Fatalf("仕訳を変えられました: %s %v", q, err)
		}
	}
}

// モールが負担するクーポンとポイントは費用にし、出店者には値引きの前の売上を渡す。
func TestPromotion(t *testing.T) {
	e := start(t)
	at, a, b := time.Now(), newID(), newID()
	order := confirmed("p1", a, b)
	order.SellerOrders[0].MallDiscountYen, order.SellerOrders[0].Points = 60, 600
	order.SellerOrders[1].Points = 1000 // カードでは何も支払わない店舗
	returned := &orderv1.ReturnCompleted{ReturnId: newID(), SellerOrderId: a, Points: 400, MallDiscountYen: 20}
	for range 2 {
		e.publish("", at, order)
		e.publish("b", at, &orderv1.SellerOrderCanceled{SellerOrderId: b, Points: 1000})
		e.publish("a", at, returned)
	}
	e.settle()
	e.balances(2000, 2000+660-420, 0, 0)
	r, err := e.staff.GetBalances(t.Context(), connect.NewRequest(&accountingv1.GetBalancesRequest{}))
	if err != nil || r.Msg.GetPromotionExpenseYen() != 240 {
		t.Fatalf("got %v %v", r, err)
	}
	if n := e.count(`SELECT amount_yen FROM credit_notes`); n != 420 {
		t.Fatalf("返品の明細が %d 円です", n)
	}
}

func TestInvoice(t *testing.T) {
	e := start(t)
	ctx, at := t.Context(), time.Now().Add(-time.Hour).Truncate(time.Microsecond)
	id, other := newID(), newID()
	get := func(p authn.Principal) (*accountingv1.Invoice, error) {
		r, err := e.as(p).GetInvoice(ctx, connect.NewRequest(&accountingv1.GetInvoiceRequest{SellerOrderId: id}))
		if err != nil {
			return nil, err
		}
		return r.Msg.GetInvoice(), nil
	}
	buyer := authn.Principal{Subject: "buyer", Kind: authn.KindMember}
	issue := usecase.Invoice{Store: accountpg.NewStore(e.app.DB), Services: e.fake, Log: e.app.Log}

	// 発送の知らせが、注文の成立より先に届くこともある。
	e.publish("a", at, &fulfillmentv1.ShipmentShipped{SellerOrderId: id})
	e.settle()
	e.fake.set(func() { e.fake.down = true })
	order := confirmed("p1", id, other)
	order.SellerOrders[0].MallDiscountYen, order.SellerOrders[0].Points = 60, 100
	e.publish("", at.Add(-time.Hour), order)
	e.settle()
	if err := issue.IssueAll(ctx); err == nil {
		t.Fatal("販売業者の情報が取れないのに発行しました")
	}
	_, err := get(buyer)
	wantCode(t, "発行の前", err, connect.CodeNotFound)
	e.fake.set(func() { e.fake.down = false })
	for range 2 {
		if err := issue.IssueAll(ctx); err != nil {
			t.Fatal(err)
		}
	}
	e.publish("a", at.Add(time.Minute), &orderv1.ReturnCompleted{ReturnId: newID(), SellerOrderId: id, RefundYen: 1080, Taxes: []*orderv1.TaxSummary{
		{TaxCategory: catalogv1.TaxCategory_TAX_CATEGORY_REDUCED, RateBps: 800, TaxableYen: 1080, TaxYen: 80},
	}})
	e.settle()
	for name, p := range map[string]authn.Principal{
		"注文した人": buyer, "店舗": {Subject: "x", Kind: authn.KindSeller, ShopIDs: []string{"a"}}, "運営": {Subject: "x", Kind: authn.KindStaff, Roles: []string{"support"}},
	} {
		v, err := get(p)
		if err != nil {
			t.Fatal(name, err)
		}
		if v.GetNumber() != "N-1-1" || v.GetLegalName() != "株式会社a" || v.GetRegistrationNumber() != "T1234567890123" || v.GetTotalYen() != 2660 || v.GetMallDiscountYen() != 60 || v.GetPoints() != 100 ||
			!v.GetIssuedAt().AsTime().Equal(at) || len(v.GetLines()) != 1 || v.GetLines()[0].GetOptionsYen() != 160 || v.GetTaxes()[1].GetTaxYen() != 160 {
			t.Fatalf("%s: got %v", name, v)
		}
		if c := v.GetCredits(); len(c) != 1 || c[0].GetNumber() != "N-1-1-R1" || c[0].GetTaxes()[0].GetTaxYen() != 80 {
			t.Fatalf("%s: got %v", name, c)
		}
	}
	_, err = get(authn.Principal{Subject: "other", Kind: authn.KindMember})
	wantCode(t, "他の人の請求書", err, connect.CodeNotFound)
	_, err = get(authn.Principal{Subject: "x", Kind: authn.KindSeller, ShopIDs: []string{"b"}})
	wantCode(t, "他の店舗の請求書", err, connect.CodePermissionDenied)
	_, err = get(authn.Principal{Subject: "x", Kind: authn.KindStaff, Roles: []string{"product_reviewer"}})
	wantCode(t, "担当でない運営", err, connect.CodePermissionDenied)
	_, err = get(authn.Principal{Subject: "buyer", Kind: authn.KindGuest})
	wantCode(t, "ログイン前", err, connect.CodePermissionDenied)
	id = other
	_, err = get(buyer)
	wantCode(t, "発送していない注文", err, connect.CodeNotFound)
}

func TestReconcile(t *testing.T) {
	e := start(t)
	ctx, now := t.Context(), time.Now()
	at := now.Add(-time.Hour)
	list := func() *accountingv1.ListDiscrepanciesResponse {
		t.Helper()
		r, err := e.staff.ListDiscrepancies(ctx, connect.NewRequest(&accountingv1.ListDiscrepanciesRequest{}))
		if err != nil {
			t.Fatal(err)
		}
		return r.Msg
	}
	u := usecase.Reconcile{Store: accountpg.NewStore(e.app.DB), Services: e.fake, Delay: time.Minute, Log: e.app.Log}
	move := func(kind domain.JournalKind, id string, recorded, provider int64) domain.Movement {
		return domain.Movement{Transaction: domain.Transaction{Kind: kind, ID: id, Amount: recorded, At: at}, Provider: provider}
	}
	e.publish("", at, confirmed("p1", newID(), newID())) // 2店舗の合計で 3660 円
	e.publish("a", at, &paymentv1.PaymentRefunded{RefundId: "r1", AmountYen: 100})
	e.settle()
	e.fake.set(func() {
		e.fake.movements = []domain.Movement{move(domain.KindSale, "p1", 3660, 3660), move(domain.KindRefund, "r1", 100, 100)}
	})
	if err := u.Once(ctx, now); err != nil {
		t.Fatal(err)
	}
	if r := list(); len(r.GetDiscrepancies()) != 0 || r.GetCheckedAt() == nil {
		t.Fatalf("got %v", r)
	}

	e.fake.set(func() {
		e.fake.movements = []domain.Movement{move(domain.KindSale, "p1", 3660, 3000), move(domain.KindPayout, "o1", 500, 500)}
	})
	if err := u.Once(ctx, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := u.Once(ctx, now); err != nil { // 遅れて終わった前の回は、新しい結果を消さない
		t.Fatal(err)
	}
	got := map[string]accountingv1.DiscrepancyKind{}
	for _, d := range list().GetDiscrepancies() {
		got[d.GetReference()] = d.GetKind()
	}
	if len(got) != 3 || got["p1"] != accountingv1.DiscrepancyKind_DISCREPANCY_KIND_PROVIDER_AMOUNT ||
		got["o1"] != accountingv1.DiscrepancyKind_DISCREPANCY_KIND_NOT_IN_JOURNAL || got["r1"] != accountingv1.DiscrepancyKind_DISCREPANCY_KIND_ONLY_IN_JOURNAL {
		t.Fatalf("got %v", got)
	}
}

func TestOnlyAccountants(t *testing.T) {
	e := start(t)
	ctx := t.Context()
	for name, p := range map[string]authn.Principal{
		"店舗": {Subject: "x", Kind: authn.KindSeller, ShopIDs: []string{"a"}, Roles: []string{"admin"}}, "役割のない運営": {Subject: "x", Kind: authn.KindStaff, Roles: []string{"shop_reviewer"}},
		"会員": {Subject: "x", Kind: authn.KindMember}, "他のサービス": {Subject: "x", Kind: authn.KindService},
	} {
		c := e.as(p)
		_, err := c.GetBalances(ctx, connect.NewRequest(&accountingv1.GetBalancesRequest{}))
		wantCode(t, name+"の残高", err, connect.CodePermissionDenied)
		_, err = c.ListJournal(ctx, connect.NewRequest(&accountingv1.ListJournalRequest{Month: "2026-12"}))
		wantCode(t, name+"の仕訳", err, connect.CodePermissionDenied)
		_, err = c.ExportJournal(ctx, connect.NewRequest(&accountingv1.ExportJournalRequest{Month: "2026-12"}))
		wantCode(t, name+"の書き出し", err, connect.CodePermissionDenied)
		_, err = c.ListDiscrepancies(ctx, connect.NewRequest(&accountingv1.ListDiscrepanciesRequest{}))
		wantCode(t, name+"の突き合わせ", err, connect.CodePermissionDenied)
	}
}
