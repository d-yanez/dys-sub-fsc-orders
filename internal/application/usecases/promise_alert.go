package usecases

import (
	"context"
	"fmt"
	"strings"
	"time"
	_ "time/tzdata" // the runtime image must not need its own zone files

	"github.com/d-yanez/dys-sub-fsc-orders/internal/domain/entities"
	"github.com/d-yanez/dys-sub-fsc-orders/internal/domain/ports"
)

const (
	promiseAlertTimezone = "America/Santiago"
	promiseAlertAttempts = 2
)

// WithPromiseAlertFrom enables an extra Telegram alert for orders promised on or after
// the given America/Santiago calendar day (YYYY-MM-DD). Empty keeps it disabled; an
// invalid date is returned as an error and also leaves it disabled.
func (u *ProcessOnOrderCreatedUseCase) WithPromiseAlertFrom(day string) error {
	day = strings.TrimSpace(day)
	if day == "" {
		return nil
	}
	if _, err := time.Parse(time.DateOnly, day); err != nil {
		return fmt.Errorf("invalid promise alert date %q: want YYYY-MM-DD", day)
	}
	location, err := time.LoadLocation(promiseAlertTimezone)
	if err != nil {
		return err
	}
	u.promiseAlertFrom = day
	u.promiseAlertLocation = location
	return nil
}

// notifyPromiseAlert is best effort and runs right after the order is persisted, so a
// later item failure cannot hide the alert (a retried event may therefore repeat it).
func (u *ProcessOnOrderCreatedUseCase) notifyPromiseAlert(ctx context.Context, order entities.Order) {
	if u.telegram == nil || u.promiseAlertFrom == "" || order.PromisedShippingTime == nil {
		return
	}
	if status := strings.ToLower(order.Status); status == "canceled" || status == "cancelled" {
		return
	}
	promised := order.PromisedShippingTime.In(u.promiseAlertLocation)
	if promised.Format(time.DateOnly) < u.promiseAlertFrom {
		return
	}

	msg := ports.TelegramMessage{
		Text: strings.Join([]string{
			"🛑🛑 <b>VENTA FALABELLA PARA EL " + promised.Format("02/01/2006") + "</b> 🛑🛑",
			"Orden: <code>" + htmlEsc(fallback(order.OrderNumber, order.OrderID)) + "</code>",
			"Hay que apagar Falabella. Todavía no se ha hecho nada.",
			"Primero frenar la sincronización, después stock 0 y recién al final cancelar.",
		}, "\n"),
		ParseMode:      "HTML",
		DisablePreview: true,
	}
	var err error
	for attempt := 1; attempt <= promiseAlertAttempts; attempt++ {
		if err = u.telegram.Send(ctx, msg); err == nil {
			u.log.Info("promise_alert_sent", "orderId", order.OrderID, "attempt", attempt)
			return
		}
	}
	u.log.Error("promise_alert_failed", "orderId", order.OrderID, "error", err.Error())
}
