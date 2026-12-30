package domain

import (
	"errors"
	"fmt"
	"time"
)

var ErrInvoiceNotFound = errors.New("請求書がありません。請求書は、発送すると発行されます")

// TaxCategory は消費税の区分。
type TaxCategory string

const (
	TaxStandard TaxCategory = "standard"
	TaxReduced  TaxCategory = "reduced"
)

// Line は、請求書の1行。
type Line struct {
	SKUID       string      `json:"sku_id"`
	ProductID   string      `json:"product_id"`
	ProductName string      `json:"product_name"`
	SKUName     string      `json:"sku_name"`
	ImageURL    string      `json:"image_url"`
	UnitPrice   int64       `json:"unit_price"`
	Quantity    int64       `json:"quantity"`
	Options     int64       `json:"options,omitempty"` // 包装や名入れなどの追加の料金。Amount に含む
	Amount      int64       `json:"amount"`
	Tax         TaxCategory `json:"tax"`
}

// Tax は、税率ごとの内訳。端数は order が決めた額をそのまま使い、計算し直さない。
type Tax struct {
	Category TaxCategory `json:"category"`
	RateBps  int32       `json:"rate_bps"`
	Taxable  int64       `json:"taxable"`
	Amount   int64       `json:"amount"`
}

// Issuer は、請求書を出す販売業者。
type Issuer struct {
	LegalName          string
	Address            string
	RegistrationNumber string // 未登録なら空
}

// Invoice は、店舗別注文の請求書。モールが、販売業者の名前と登録番号で代わりに発行する（代理交付）。
type Invoice struct {
	SellerOrderID string
	ShopID        string
	Buyer         string // 注文した人のID
	OrderNumber   string
	Position      int // 1つの注文の中での、店舗別注文の順番。1から始まる
	ShopName      string
	Lines         []Line
	ShippingFee   int64
	Discount      int64 // 店舗のクーポンの値引き。Total は引いた後の額
	Total         int64
	MallDiscount  int64 // Total のうち、モールのクーポンで支払った額
	Points        int64 // Total のうち、ポイントで支払った額
	Taxes         []Tax
	ShippedAt     time.Time
	Number        string // 発行するまで空
	Issuer        Issuer
	Credits       []CreditNote
}

// CreditNote は、返品した商品の額の明細。ポイントで戻した分と、モールのクーポンの分も含む。
type CreditNote struct {
	ReturnID      string
	ShopID        string
	SellerOrderID string
	Amount        int64
	Taxes         []Tax
	IssuedAt      time.Time
}

// Issue は番号を付けて発行する。販売業者の情報は、このときの写しを残す。
func (v *Invoice) Issue(by Issuer) {
	v.Number, v.Issuer = fmt.Sprintf("%s-%d", v.OrderNumber, v.Position), by
}

// CreditNumber は、i 番目（0から）の返品の明細の番号。
func (v *Invoice) CreditNumber(i int) string { return fmt.Sprintf("%s-R%d", v.Number, i+1) }
