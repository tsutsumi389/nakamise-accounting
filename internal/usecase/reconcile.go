package usecase

import (
	"context"
	"log/slog"
	"time"

	"github.com/tsutsumi389/nakamise-accounting/internal/domain"
)

const (
	reconcilePeriod = 7 * 24 * time.Hour
	// journalMargin は、期間の始まりの近くで、会計にだけあるように見える記録を除く長さ。
	// payment が動いた時刻と、会計に記録した時刻は少しずれる。
	journalMargin = time.Hour
)

// Reconcile は、動いたお金を、代行会社と payment と会計の記録で突き合わせる。
type Reconcile struct {
	Store    Store
	Services Services
	Interval time.Duration
	// Delay は、イベントが届くのを待つ長さ。これより新しい動きは、次の回に突き合わせる。
	Delay time.Duration
	Log   *slog.Logger
}

// Run は ctx が終わるまで、間隔を空けて突き合わせる。
func (u Reconcile) Run(ctx context.Context) error {
	for {
		if err := u.Once(ctx, time.Now()); err != nil && ctx.Err() == nil {
			u.Log.ErrorContext(ctx, "突き合わせができませんでした。後でやり直します", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(u.Interval):
		}
	}
}

// Once は、1回だけ突き合わせる。
func (u Reconcile) Once(ctx context.Context, now time.Time) error {
	to := now.Add(-u.Delay)
	from := to.Add(-reconcilePeriod)
	movements, err := u.Services.Movements(ctx, from, to)
	if err != nil {
		return err
	}
	ids := make([]string, len(movements))
	for i, m := range movements {
		ids[i] = m.ID
	}
	journal, err := u.Store.Transactions(ctx, from, to, ids)
	if err != nil {
		return err
	}
	list := domain.Compare(movements, journal, from.Add(journalMargin))
	if len(list) > 0 {
		u.Log.ErrorContext(ctx, "お金の記録に違いがあります。経理の対応が要ります", "count", len(list))
	}
	return u.Store.SaveReconciliation(ctx, now, list)
}
