package domain

import (
	"cmp"
	"slices"
	"time"
)

// Movement は、payment が代行会社の記録と突き合わせた、動いたお金の1件。片方にないときは、その額が 0。
type Movement struct {
	Transaction
	Provider int64
}

// Transaction は、1回の決済、返金、送金。
type Transaction struct {
	Kind   JournalKind // KindSale、KindRefund、KindPayout
	ID     string
	Amount int64
	At     time.Time
}

// DiscrepancyKind は、記録の違いの種類。DBに残るので、後から名前を変えない。
type DiscrepancyKind string

const (
	MissingAtProvider DiscrepancyKind = "missing_at_provider"
	UnknownAtProvider DiscrepancyKind = "unknown_at_provider"
	ProviderAmount    DiscrepancyKind = "provider_amount"
	NotInJournal      DiscrepancyKind = "not_in_journal"
	JournalAmount     DiscrepancyKind = "journal_amount"
	OnlyInJournal     DiscrepancyKind = "only_in_journal"
)

// Discrepancy は、見つかった違い。
type Discrepancy struct {
	Kind     DiscrepancyKind
	ID       string
	Recorded int64 // payment の記録の額
	Other    int64 // 突き合わせた相手の額
	At       time.Time
}

// Compare は、動いたお金を代行会社の記録と会計の記録に照らし、違いを新しい順に返す。
// journal には movements の期間の外の記録が入っていてもよい。journalFrom より前の記録は、会計にしかなくても違いとみなさない。
func Compare(movements []Movement, journal []Transaction, journalFrom time.Time) []Discrepancy {
	type key struct {
		kind JournalKind
		id   string
	}
	booked := map[key]int64{}
	for _, t := range journal {
		booked[key{t.Kind, t.ID}] = t.Amount
	}
	var res []Discrepancy
	seen := map[key]bool{}
	for _, m := range movements {
		k := key{m.Kind, m.ID}
		seen[k] = true
		add := func(kind DiscrepancyKind, other int64) {
			res = append(res, Discrepancy{Kind: kind, ID: m.ID, Recorded: m.Amount, Other: other, At: m.At})
		}
		if m.Amount == 0 {
			add(UnknownAtProvider, m.Provider)
			continue
		}
		if m.Provider == 0 {
			add(MissingAtProvider, 0)
		} else if m.Provider != m.Amount {
			add(ProviderAmount, m.Provider)
		}
		if n := booked[k]; n == 0 {
			add(NotInJournal, 0)
		} else if n != m.Amount {
			add(JournalAmount, n)
		}
	}
	for _, t := range journal {
		if !seen[key{t.Kind, t.ID}] && !t.At.Before(journalFrom) {
			res = append(res, Discrepancy{Kind: OnlyInJournal, ID: t.ID, Other: t.Amount, At: t.At})
		}
	}
	slices.SortStableFunc(res, func(a, b Discrepancy) int { return cmp.Or(b.At.Compare(a.At), cmp.Compare(a.ID, b.ID)) })
	return res
}
