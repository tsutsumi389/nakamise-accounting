// server は accounting を起動する。
package main

import (
	"fmt"
	"net/http"
	"time"

	"connectrpc.com/connect"
	"github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/accounting/v1/accountingv1connect"
	"github.com/tsutsumi389/nakamise-service-kit/app"
	"github.com/tsutsumi389/nakamise-service-kit/client"
	"github.com/tsutsumi389/nakamise-service-kit/config"
	kitevent "github.com/tsutsumi389/nakamise-service-kit/event"

	"github.com/tsutsumi389/nakamise-accounting/db"
	"github.com/tsutsumi389/nakamise-accounting/internal/adapter/event"
	"github.com/tsutsumi389/nakamise-accounting/internal/adapter/postgres"
	"github.com/tsutsumi389/nakamise-accounting/internal/adapter/rpc"
	"github.com/tsutsumi389/nakamise-accounting/internal/adapter/services"
	"github.com/tsutsumi389/nakamise-accounting/internal/usecase"
)

func main() {
	app.Main("accounting", db.Migrations(), func(a *app.App) error {
		url, err := config.Require("API_URL")
		if err != nil {
			return err
		}
		token, err := config.Require("SERVICE_TOKEN_URL")
		if err != nil {
			return err
		}
		interval, err := duration("RECONCILE_INTERVAL", "1h")
		if err != nil {
			return err
		}
		delay, err := duration("RECONCILE_DELAY", "10m")
		if err != nil {
			return err
		}
		opts, err := client.Options(token)
		if err != nil {
			return err
		}
		return setup(a, services.New(client.NewHTTPClient(), url, opts), interval, delay)
	})
}

func duration(key, fallback string) (time.Duration, error) {
	v := config.Get(key, fallback)
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%s が正しくありません: %q", key, v)
	}
	return d, nil
}

// setup はAPI、イベントの処理、定期処理を組み立てる。
func setup(a *app.App, others usecase.Services, interval, delay time.Duration) error {
	store := postgres.NewStore(a.DB)
	invoice := usecase.Invoice{Store: store, Services: others, Log: a.Log}
	h := &rpc.Handler{Read: usecase.Read{Store: store}, Invoice: invoice}
	a.Server.Handle(func(opts ...connect.HandlerOption) (string, http.Handler) {
		return accountingv1connect.NewAccountingServiceHandler(h, opts...)
	})
	sub := kitevent.NewSubscriber(a.Name, a.DB, a.JS, a.Log)
	event.Subscribe(sub)
	a.Go(sub.Run)
	a.Go(invoice.Run)
	a.Go(usecase.Reconcile{Store: store, Services: others, Interval: interval, Delay: delay, Log: a.Log}.Run)
	return nil
}
