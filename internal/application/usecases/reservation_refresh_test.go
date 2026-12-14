package usecases

import (
	"context"
	"errors"
	"testing"

	"github.com/d-yanez/dys-sub-fsc-orders/internal/application/dto"
	"github.com/d-yanez/dys-sub-fsc-orders/internal/domain/ports"
)

type fakeRefreshPublisher struct {
	calls  []ports.ReservationRefreshRequest
	err    error
	onCall func()
}

func (p *fakeRefreshPublisher) PublishReservationRefresh(_ context.Context, req ports.ReservationRefreshRequest) error {
	if p.onCall != nil {
		p.onCall()
	}
	p.calls = append(p.calls, req)
	return p.err
}

func refreshTestFixture() (*fakeFSCClient, *fakeOrderRepo, *fakeOrderItemRepo, *fakeEventLogRepo, dto.FalabellaEvent) {
	fsc := &fakeFSCClient{
		order: ports.OrderResponse{OrderID: "1175824183", OrderNumber: "3269000001", Status: "pending"},
		items: []ports.OrderItemResponse{{OrderItemID: "56461725", SKU: "2350827393", Status: "pending", Quantity: 1}},
	}
	evt := dto.FalabellaEvent{Event: "onOrderCreated"}
	evt.Payload.OrderID = "1175824183"
	return fsc, &fakeOrderRepo{}, &fakeOrderItemRepo{}, &fakeEventLogRepo{markAllowed: true}, evt
}

func TestProcessPublishesReservationRefreshAfterItemsPersistedBeforeCompletion(t *testing.T) {
	fsc, orders, items, events, evt := refreshTestFixture()
	pub := &fakeRefreshPublisher{}
	pub.onCall = func() {
		if items.last == nil {
			t.Fatalf("refresh published before order items were persisted")
		}
		for _, l := range events.stored {
			if l.Processed {
				t.Fatalf("refresh published after the event was completed")
			}
		}
	}
	uc := NewProcessOnOrderCreatedUseCase(testLogger(), fsc, orders, items, events, nil, "").WithReservationRefreshPublisher(pub)

	res, err := uc.Process(context.Background(), evt, "msg-1", "hash")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Phase != "COMPLETED" {
		t.Fatalf("phase=%s", res.Phase)
	}
	if len(pub.calls) != 1 {
		t.Fatalf("expected 1 publish, got %d", len(pub.calls))
	}
	got := pub.calls[0]
	if got.OrderID != "1175824183" || got.UpstreamEventID != "msg-1" || got.OccurredAt.IsZero() {
		t.Fatalf("unexpected request %+v", got)
	}
}

func TestProcessReservationRefreshFailureDoesNotFailEvent(t *testing.T) {
	fsc, orders, items, events, evt := refreshTestFixture()
	pub := &fakeRefreshPublisher{err: errors.New("pubsub down")}
	uc := NewProcessOnOrderCreatedUseCase(testLogger(), fsc, orders, items, events, nil, "").WithReservationRefreshPublisher(pub)

	res, err := uc.Process(context.Background(), evt, "msg-1", "hash")
	if err != nil {
		t.Fatalf("publish failure must not fail the event: %v", err)
	}
	if res.Phase != "COMPLETED" || len(pub.calls) != 1 {
		t.Fatalf("phase=%s calls=%d", res.Phase, len(pub.calls))
	}
}

func TestProcessDuplicateDoesNotPublishReservationRefresh(t *testing.T) {
	fsc, orders, items, events, evt := refreshTestFixture()
	pub := &fakeRefreshPublisher{}
	uc := NewProcessOnOrderCreatedUseCase(testLogger(), fsc, orders, items, events, nil, "").WithReservationRefreshPublisher(pub)
	if _, err := uc.Process(context.Background(), evt, "msg-1", "hash"); err != nil {
		t.Fatalf("first: %v", err)
	}
	res, err := uc.Process(context.Background(), evt, "msg-2", "hash")
	if err != nil || !res.Duplicate {
		t.Fatalf("expected duplicate, err=%v res=%+v", err, res)
	}
	if len(pub.calls) != 1 {
		t.Fatalf("duplicate must not publish again, calls=%d", len(pub.calls))
	}
}

func TestProcessPersistFailureDoesNotPublishReservationRefresh(t *testing.T) {
	fsc, orders, items, events, evt := refreshTestFixture()
	items.err = errors.New("mongo down")
	pub := &fakeRefreshPublisher{}
	uc := NewProcessOnOrderCreatedUseCase(testLogger(), fsc, orders, items, events, nil, "").WithReservationRefreshPublisher(pub)
	if _, err := uc.Process(context.Background(), evt, "msg-1", "hash"); err == nil {
		t.Fatalf("expected error")
	}
	if len(pub.calls) != 0 {
		t.Fatalf("must not publish when items were not persisted")
	}
}

func TestProcessWithoutPublisherStillCompletes(t *testing.T) {
	fsc, orders, items, events, evt := refreshTestFixture()
	uc := NewProcessOnOrderCreatedUseCase(testLogger(), fsc, orders, items, events, nil, "")
	if res, err := uc.Process(context.Background(), evt, "msg-1", "hash"); err != nil || res.Phase != "COMPLETED" {
		t.Fatalf("err=%v phase=%s", err, res.Phase)
	}
}
