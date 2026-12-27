// Package domain は、仕訳、請求書、突き合わせの決まりを持つ。
package domain

import "time"

// Account は勘定科目。
type Account string

const (
	ProviderReceivable Account = "provider_receivable" // 決済代行会社が持っている、モールへの未収のお金
	ShopDeposit        Account = "shop_deposit"        // 出店者に渡すために預かっているお金
	CommissionRevenue  Account = "commission_revenue"  // 販売手数料の収入。税抜き
	ConsumptionTax     Account = "consumption_tax"     // 販売手数料に含まれる、預かった消費税
	PromotionExpense   Account = "promotion_expense"   // モールが負担した、クーポンの値引きとポイント
)

// AccountNames は、帳簿に書く名前。
var AccountNames = map[Account]string{
	ProviderReceivable: "未収入金", ShopDeposit: "預り金", CommissionRevenue: "販売手数料", ConsumptionTax: "仮受消費税", PromotionExpense: "販売促進費",
}

// JournalKind は仕訳の種類。
type JournalKind string

const (
	KindSale              JournalKind = "sale"
	KindRefund            JournalKind = "refund"
	KindCommission        JournalKind = "commission"
	KindPayout            JournalKind = "payout"
	KindPromotion         JournalKind = "promotion"
	KindPromotionReversal JournalKind = "promotion_reversal"
)

// KindNames は、帳簿に書く名前。
var KindNames = map[JournalKind]string{
	KindSale: "売上", KindRefund: "返金", KindCommission: "手数料", KindPayout: "支払い",
	KindPromotion: "販促の負担", KindPromotionReversal: "販促の負担の戻し",
}

// Entry は仕訳の1行。借方と貸方に同じ額を入れる。
type Entry struct {
	ID            string
	Kind          JournalKind
	Debit, Credit Account
	Amount        int64
	ShopID        string
	Reference     string // もとになった取引のID
	TransactionID string // payment の決済、返金、送金のID。お金の動かない仕訳では空
	At            time.Time
}

// Sale は、お客さまがカードで支払った額を、出店者からの預かりとして記録する。
func Sale(shopID, sellerOrderID, paymentID string, amount int64, at time.Time) []Entry {
	return entries(Entry{Kind: KindSale, Debit: ProviderReceivable, Credit: ShopDeposit, Amount: amount, ShopID: shopID, Reference: sellerOrderID, TransactionID: paymentID, At: at})
}

// Promotion は、モールのクーポンと、使われたポイントの分を、モールの費用で預かりに加える。出店者には、値引きの前の売上を渡すため。
func Promotion(shopID, sellerOrderID string, amount int64, at time.Time) []Entry {
	return entries(Entry{Kind: KindPromotion, Debit: PromotionExpense, Credit: ShopDeposit, Amount: amount, ShopID: shopID, Reference: sellerOrderID, At: at})
}

// PromotionReversal は、取消か返品で、モールの負担がなくなったことを記録する。reference は、店舗別注文か返品のID。
func PromotionReversal(shopID, reference string, amount int64, at time.Time) []Entry {
	return entries(Entry{Kind: KindPromotionReversal, Debit: ShopDeposit, Credit: PromotionExpense, Amount: amount, ShopID: shopID, Reference: reference, At: at})
}

// Refund は、お客さまへの返金を記録する。
func Refund(shopID, refundID string, amount int64, at time.Time) []Entry {
	return entries(Entry{Kind: KindRefund, Debit: ShopDeposit, Credit: ProviderReceivable, Amount: amount, ShopID: shopID, Reference: refundID, TransactionID: refundID, At: at})
}

// Commission は、預かりから手数料を受け取ったことを、税抜きの収入と消費税に分けて記録する。
// 手数料を戻すほうが多い締めでは、額が負の数になり、借方と貸方が入れ替わる。
func Commission(shopID, settlementID string, amount, tax int64, at time.Time) []Entry {
	e := Entry{Kind: KindCommission, Debit: ShopDeposit, ShopID: shopID, Reference: settlementID, At: at}
	revenue, vat := e, e
	revenue.Credit, revenue.Amount = CommissionRevenue, amount-tax
	vat.Credit, vat.Amount = ConsumptionTax, tax
	return entries(revenue, vat)
}

// Payout は、出店者への送金を記録する。
func Payout(shopID, payoutID string, amount int64, at time.Time) []Entry {
	return entries(Entry{Kind: KindPayout, Debit: ShopDeposit, Credit: ProviderReceivable, Amount: amount, ShopID: shopID, Reference: payoutID, TransactionID: payoutID, At: at})
}

// entries は、0円の行を除き、負の数の行では借方と貸方を入れ替える。
func entries(list ...Entry) []Entry {
	var res []Entry
	for _, e := range list {
		if e.Amount < 0 {
			e.Amount, e.Debit, e.Credit = -e.Amount, e.Credit, e.Debit
		}
		if e.Amount > 0 {
			res = append(res, e)
		}
	}
	return res
}

// Delta は、この仕訳で増える残高を返す。未収入金と販売促進費は借方で、ほかの科目は貸方で増える。
func (e Entry) Delta() map[Account]int64 {
	sign := func(a Account, debit bool) int64 {
		if debit == (a == ProviderReceivable || a == PromotionExpense) {
			return e.Amount
		}
		return -e.Amount
	}
	return map[Account]int64{e.Debit: sign(e.Debit, true), e.Credit: sign(e.Credit, false)}
}

// Balance は、勘定科目と店舗ごとの残高。
type Balance struct {
	Account Account
	ShopID  string
	Amount  int64
}
