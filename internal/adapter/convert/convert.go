// Package convert は、業務の言葉とAPIの型を置き換える。
package convert

import (
	accountingv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/accounting/v1"
	catalogv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/catalog/v1"
	orderv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/order/v1"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/tsutsumi389/nakamise-accounting/internal/domain"
)

var (
	toCategory = map[domain.TaxCategory]catalogv1.TaxCategory{
		domain.TaxStandard: catalogv1.TaxCategory_TAX_CATEGORY_STANDARD, domain.TaxReduced: catalogv1.TaxCategory_TAX_CATEGORY_REDUCED,
	}
	fromCategory = map[catalogv1.TaxCategory]domain.TaxCategory{
		catalogv1.TaxCategory_TAX_CATEGORY_STANDARD: domain.TaxStandard, catalogv1.TaxCategory_TAX_CATEGORY_REDUCED: domain.TaxReduced,
	}
)

// Lines は、成立した注文の明細を請求書の行にする。
func Lines(list []*orderv1.OrderLine) []domain.Line {
	res := make([]domain.Line, len(list))
	for i, l := range list {
		res[i] = domain.Line{
			SKUID: l.GetSkuId(), ProductID: l.GetProductId(), ProductName: l.GetProductName(), SKUName: l.GetSkuName(), ImageURL: l.GetImageUrl(),
			UnitPrice: l.GetUnitPriceYen(), Quantity: l.GetQuantity(), Options: l.GetOptionsYen(), Amount: l.GetAmountYen(), Tax: fromCategory[l.GetTaxCategory()],
		}
	}
	return res
}

func Taxes(list []*orderv1.TaxSummary) []domain.Tax {
	res := make([]domain.Tax, len(list))
	for i, t := range list {
		res[i] = domain.Tax{Category: fromCategory[t.GetTaxCategory()], RateBps: t.GetRateBps(), Taxable: t.GetTaxableYen(), Amount: t.GetTaxYen()}
	}
	return res
}

func taxes(list []domain.Tax) []*orderv1.TaxSummary {
	res := make([]*orderv1.TaxSummary, len(list))
	for i, t := range list {
		res[i] = &orderv1.TaxSummary{TaxCategory: toCategory[t.Category], RateBps: t.RateBps, TaxableYen: t.Taxable, TaxYen: t.Amount}
	}
	return res
}

func Invoice(v *domain.Invoice) *accountingv1.Invoice {
	res := &accountingv1.Invoice{
		Number: v.Number, SellerOrderId: v.SellerOrderID, OrderNumber: v.OrderNumber, ShopName: v.ShopName, LegalName: v.Issuer.LegalName,
		Address: v.Issuer.Address, RegistrationNumber: v.Issuer.RegistrationNumber, ShippingFeeYen: v.ShippingFee, TotalYen: v.Total,
		DiscountYen: v.Discount, MallDiscountYen: v.MallDiscount, Points: v.Points,
		Taxes: taxes(v.Taxes), IssuedAt: timestamppb.New(v.ShippedAt),
	}
	for _, l := range v.Lines {
		res.Lines = append(res.Lines, &orderv1.OrderLine{
			SkuId: l.SKUID, ProductId: l.ProductID, ProductName: l.ProductName, SkuName: l.SKUName, ImageUrl: l.ImageURL,
			UnitPriceYen: l.UnitPrice, Quantity: l.Quantity, OptionsYen: l.Options, AmountYen: l.Amount, TaxCategory: toCategory[l.Tax],
		})
	}
	for i, c := range v.Credits {
		res.Credits = append(res.Credits, &accountingv1.CreditNote{
			Number: v.CreditNumber(i), ReturnId: c.ReturnID, AmountYen: c.Amount, Taxes: taxes(c.Taxes), IssuedAt: timestamppb.New(c.IssuedAt),
		})
	}
	return res
}

var accounts = map[domain.Account]accountingv1.Account{
	domain.ProviderReceivable: accountingv1.Account_ACCOUNT_PROVIDER_RECEIVABLE,
	domain.ShopDeposit:        accountingv1.Account_ACCOUNT_SHOP_DEPOSIT,
	domain.CommissionRevenue:  accountingv1.Account_ACCOUNT_COMMISSION_REVENUE,
	domain.ConsumptionTax:     accountingv1.Account_ACCOUNT_CONSUMPTION_TAX,
	domain.PromotionExpense:   accountingv1.Account_ACCOUNT_PROMOTION_EXPENSE,
}

var journalKinds = map[domain.JournalKind]accountingv1.JournalKind{
	domain.KindSale:              accountingv1.JournalKind_JOURNAL_KIND_SALE,
	domain.KindRefund:            accountingv1.JournalKind_JOURNAL_KIND_REFUND,
	domain.KindCommission:        accountingv1.JournalKind_JOURNAL_KIND_COMMISSION,
	domain.KindPayout:            accountingv1.JournalKind_JOURNAL_KIND_PAYOUT,
	domain.KindPromotion:         accountingv1.JournalKind_JOURNAL_KIND_PROMOTION,
	domain.KindPromotionReversal: accountingv1.JournalKind_JOURNAL_KIND_PROMOTION_REVERSAL,
}

func Entry(e domain.Entry) *accountingv1.JournalEntry {
	return &accountingv1.JournalEntry{
		Id: e.ID, Kind: journalKinds[e.Kind], Debit: accounts[e.Debit], Credit: accounts[e.Credit], AmountYen: e.Amount,
		ShopId: e.ShopID, Reference: e.Reference, OccurredAt: timestamppb.New(e.At),
	}
}

var discrepancyKinds = map[domain.DiscrepancyKind]accountingv1.DiscrepancyKind{
	domain.MissingAtProvider: accountingv1.DiscrepancyKind_DISCREPANCY_KIND_MISSING_AT_PROVIDER,
	domain.UnknownAtProvider: accountingv1.DiscrepancyKind_DISCREPANCY_KIND_UNKNOWN_AT_PROVIDER,
	domain.ProviderAmount:    accountingv1.DiscrepancyKind_DISCREPANCY_KIND_PROVIDER_AMOUNT,
	domain.NotInJournal:      accountingv1.DiscrepancyKind_DISCREPANCY_KIND_NOT_IN_JOURNAL,
	domain.JournalAmount:     accountingv1.DiscrepancyKind_DISCREPANCY_KIND_JOURNAL_AMOUNT,
	domain.OnlyInJournal:     accountingv1.DiscrepancyKind_DISCREPANCY_KIND_ONLY_IN_JOURNAL,
}

func Discrepancy(d domain.Discrepancy) *accountingv1.Discrepancy {
	return &accountingv1.Discrepancy{Kind: discrepancyKinds[d.Kind], Reference: d.ID, RecordedYen: d.Recorded, OtherYen: d.Other, OccurredAt: timestamppb.New(d.At)}
}
