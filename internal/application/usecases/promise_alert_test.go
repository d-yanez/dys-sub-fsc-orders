package usecases

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/d-yanez/dys-sub-fsc-orders/internal/domain/ports"
)

const promiseAlertTitle = "VENTA FALABELLA PARA EL "

func promiseAlerts(sent []ports.TelegramMessage) []ports.TelegramMessage {
	var alerts []ports.TelegramMessage
	for _, msg := range sent {
		if strings.Contains(msg.Text, promiseAlertTitle) {
			alerts = append(alerts, msg)
		}
	}
	return alerts
}

func runPromiseAlert(t *testing.T, from, promise, status string, telegram *fakeTelegramNotifier) (ProcessResult, error) {
	t.Helper()
	client, orders, items, logs, event := refreshTestFixture()
	client.order.PromisedShippingTime = promise
	client.order.Status = status
	uc := NewProcessOnOrderCreatedUseCase(testLogger(), client, orders, items, logs, telegram, "")
	if err := uc.WithPromiseAlertFrom(from); err != nil {
		t.Fatalf("WithPromiseAlertFrom(%q): %v", from, err)
	}
	return uc.Process(context.Background(), event, "msg-1", "hash")
}

func TestPromiseAlertByPromisedDay(t *testing.T) {
	cases := []struct {
		name, from, promise, status, wantDay string
	}{
		{"on the first day", "2027-01-05", "2027-01-05T12:00:00Z", "pending", "05/01/2027"},
		{"after the first day", "2027-01-05", "2027-01-08T21:00:00Z", "pending", "08/01/2027"},
		{"day before", "2027-01-05", "2027-01-04T21:00:00Z", "pending", ""},
		{"last Santiago instant of the day before", "2027-01-05", "2027-01-05T02:59:59Z", "pending", ""},
		{"first Santiago instant of the day", "2027-01-05", "2027-01-05T03:00:00Z", "pending", "05/01/2027"},
		{"canceled order", "2027-01-05", "2027-01-05T12:00:00Z", "canceled", ""},
		{"no promise", "2027-01-05", "", "pending", ""},
		{"disabled", "", "2027-01-05T12:00:00Z", "pending", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			telegram := &fakeTelegramNotifier{}
			if _, err := runPromiseAlert(t, tc.from, tc.promise, tc.status, telegram); err != nil {
				t.Fatalf("process: %v", err)
			}
			alerts := promiseAlerts(telegram.sent)
			if tc.wantDay == "" {
				if len(alerts) != 0 {
					t.Fatalf("unexpected alert: %q", alerts[0].Text)
				}
			} else if len(alerts) != 1 || !strings.Contains(alerts[0].Text, promiseAlertTitle+tc.wantDay) {
				t.Fatalf("want one alert for %s, got %+v", tc.wantDay, alerts)
			}
			if len(telegram.sent) == len(alerts) {
				t.Fatal("the ordinary order notification must still be sent")
			}
		})
	}
}

func TestPromiseAlertIsSentBeforeOrdinaryNotification(t *testing.T) {
	telegram := &fakeTelegramNotifier{}
	if _, err := runPromiseAlert(t, "2027-01-05", "2027-01-05T12:00:00Z", "pending", telegram); err != nil {
		t.Fatalf("process: %v", err)
	}
	if len(telegram.sent) == 0 || !strings.Contains(telegram.sent[0].Text, promiseAlertTitle) {
		t.Fatalf("the alert must be the first message, got %+v", telegram.sent)
	}
}

func TestPromiseAlertRetriesOnceAndNeverFailsTheEvent(t *testing.T) {
	telegram := &fakeTelegramNotifier{err: errors.New("telegram down")}
	if _, err := runPromiseAlert(t, "2027-01-05", "2027-01-05T12:00:00Z", "pending", telegram); err != nil {
		t.Fatalf("a Telegram failure must not fail the event: %v", err)
	}
	if got := len(promiseAlerts(telegram.sent)); got != 2 {
		t.Fatalf("alert attempts = %d, want 2", got)
	}
}

func TestPromiseAlertNotRepeatedForDuplicateEvent(t *testing.T) {
	client, orders, items, logs, event := refreshTestFixture()
	client.order.PromisedShippingTime = "2027-01-05T12:00:00Z"
	telegram := &fakeTelegramNotifier{}
	uc := NewProcessOnOrderCreatedUseCase(testLogger(), client, orders, items, logs, telegram, "")
	if err := uc.WithPromiseAlertFrom("2027-01-05"); err != nil {
		t.Fatal(err)
	}
	if _, err := uc.Process(context.Background(), event, "msg-1", "hash"); err != nil {
		t.Fatal(err)
	}
	logs.markAllowed = false
	result, err := uc.Process(context.Background(), event, "msg-2", "hash")
	if err != nil || !result.Duplicate {
		t.Fatalf("second delivery: duplicate=%v err=%v", result.Duplicate, err)
	}
	if got := len(promiseAlerts(telegram.sent)); got != 1 {
		t.Fatalf("alerts = %d, want 1", got)
	}
}

func TestPromiseAlertRejectsInvalidDateAndStaysOff(t *testing.T) {
	uc := NewProcessOnOrderCreatedUseCase(testLogger(), nil, nil, nil, nil, nil, "")
	if err := uc.WithPromiseAlertFrom("05-01-2027"); err == nil {
		t.Fatal("an invalid date must be reported")
	}
	if uc.promiseAlertFrom != "" {
		t.Fatalf("promise alert must stay off, got %q", uc.promiseAlertFrom)
	}
}
