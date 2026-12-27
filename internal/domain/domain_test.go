package domain

import (
	"errors"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 27, 12, 0, 0, 0, JST)

// 売上から支払いまでを記録すると、預り金はなくなり、手数料だけが未収入金に残る。
func TestJournalBalances(t *testing.T) {
	sum := map[Account]int64{}
	add := func(list []Entry, rows int) {
		t.Helper()
		if len(list) != rows {
			t.Fatalf("got %+v", list)
		}
		for _, e := range list {
			if e.Amount < 1 {
				t.Fatalf("got %+v", e)
			}
			for a, n := range e.Delta() {
				sum[a] += n
			}
		}
		if sum[ProviderReceivable]+sum[PromotionExpense] != sum[ShopDeposit]+sum[CommissionRevenue]+sum[ConsumptionTax] {
			t.Fatalf("貸借が合いません: %v", sum)
		}
	}
	add(Sale("a", "so", "p", 10000, now), 1)
	add(Refund("a", "r", 1000, now), 1)
	add(Commission("a", "s1", 900, 81, now), 2)
	add(Payout("a", "o", 8100, now), 1)
	if sum[ShopDeposit] != 0 || sum[ProviderReceivable] != 900 || sum[CommissionRevenue] != 819 || sum[ConsumptionTax] != 81 {
		t.Fatalf("got %v", sum)
	}
	add(Commission("a", "s2", -299, -27, now), 2)
	add(Commission("a", "s3", 0, 0, now), 0)
	add(Commission("a", "s4", 5, 0, now), 1)
	add(Promotion("a", "so", 700, now), 1)
	add(Promotion("b", "so2", 0, now), 0)
	add(PromotionReversal("a", "r", 200, now), 1)
	if sum[PromotionExpense] != 500 {
		t.Fatalf("got %v", sum)
	}
	sum[ShopDeposit] -= 500
	if sum[CommissionRevenue] != 819-272+5 || sum[ConsumptionTax] != 81-27 || sum[ShopDeposit] != 299-5 {
		t.Fatalf("got %v", sum)
	}
}

func TestCompare(t *testing.T) {
	tr := func(kind JournalKind, id string, amount int64, ago time.Duration) Transaction {
		return Transaction{Kind: kind, ID: id, Amount: amount, At: now.Add(-ago)}
	}
	from := now.Add(-time.Hour)
	for name, c := range map[string]struct {
		movements []Movement
		journal   []Transaction
		want      []DiscrepancyKind
	}{
		"合っている":     {[]Movement{{tr(KindSale, "a", 10, 0), 10}}, []Transaction{tr(KindSale, "a", 10, 0)}, nil},
		"代行会社にない":   {[]Movement{{tr(KindRefund, "a", 10, 0), 0}}, []Transaction{tr(KindRefund, "a", 10, 0)}, []DiscrepancyKind{MissingAtProvider}},
		"代行会社にだけある": {[]Movement{{tr(KindPayout, "a", 0, 0), 10}}, nil, []DiscrepancyKind{UnknownAtProvider}},
		"両方の額が違う":   {[]Movement{{tr(KindSale, "a", 10, 0), 11}}, []Transaction{tr(KindSale, "a", 9, 0)}, []DiscrepancyKind{ProviderAmount, JournalAmount}},
		"会計にない":     {[]Movement{{tr(KindSale, "a", 10, 0), 10}}, []Transaction{tr(KindRefund, "a", 10, 2*time.Hour)}, []DiscrepancyKind{NotInJournal}},
		"会計にだけある":   {nil, []Transaction{tr(KindSale, "a", 10, time.Minute), tr(KindSale, "old", 10, 2*time.Hour)}, []DiscrepancyKind{OnlyInJournal}},
	} {
		got := Compare(c.movements, c.journal, from)
		if len(got) != len(c.want) {
			t.Errorf("%s: got %+v", name, got)
			continue
		}
		for i := range got {
			if got[i].Kind != c.want[i] {
				t.Errorf("%s: got %+v", name, got)
			}
		}
	}
}

func TestMonth(t *testing.T) {
	from, to, err := Month("2026-12")
	if err != nil || from.UTC().Format(time.RFC3339) != "2026-11-30T15:00:00Z" || to.UTC().Format(time.RFC3339) != "2026-12-31T15:00:00Z" {
		t.Fatalf("got %v %v %v", from, to, err)
	}
	for _, s := range []string{"", "2026-13", "2026/12", "2026-12-01"} {
		if _, _, err := Month(s); !errors.Is(err, ErrInvalidMonth) {
			t.Errorf("%q: got %v", s, err)
		}
	}
}
