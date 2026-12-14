package reservationrefresh

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/d-yanez/dys-sub-fsc-orders/internal/domain/ports"
)

func TestBuildMessageContract(t *testing.T) {
	at := time.Date(2026, 12, 14, 18, 0, 0, 0, time.UTC)
	got, _ := json.Marshal(BuildMessage("dys-sub-fsc-orders", ports.ReservationRefreshRequest{OrderID: " 1175824183 ", UpstreamEventID: "msg-1", OccurredAt: at}))
	want := `{"specVersion":"1","type":"reservation.refresh.requested","channel":"falabella","orderId":"1175824183","source":"dys-sub-fsc-orders","eventId":"dys-sub-fsc-orders:msg-1:1175824183","occurredAt":"2026-12-14T18:00:00Z"}`
	if string(got) != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestNewEmptyTopicDisabled(t *testing.T) {
	if New("src", "  ", time.Second) != nil {
		t.Fatalf("empty topic must disable the publisher")
	}
}

func newTestPublisher(t *testing.T, topic string, pubsubStatus int, captured *map[string]any, calls *int) *Publisher {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/meta/project/project-id":
			if r.Header.Get("Metadata-Flavor") != "Google" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			_, _ = io.WriteString(w, "prd-dyshopnow")
		case "/meta/instance/service-accounts/default/token":
			_, _ = io.WriteString(w, `{"access_token":"tok","expires_in":3600}`)
		case "/ps/projects/prd-dyshopnow/topics/topic-inventory-reservation-refresh:publish":
			*calls++
			if r.Header.Get("Authorization") != "Bearer tok" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_ = json.NewDecoder(r.Body).Decode(captured)
			w.WriteHeader(pubsubStatus)
			_, _ = io.WriteString(w, `{"messageIds":["1"]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	p := New("dys-sub-fsc-orders", topic, time.Second)
	p.metadataURL = srv.URL + "/meta"
	p.pubsubURL = srv.URL + "/ps"
	return p
}

func TestPublishSendsContractAndAttributes(t *testing.T) {
	var body map[string]any
	calls := 0
	p := newTestPublisher(t, "topic-inventory-reservation-refresh", http.StatusOK, &body, &calls)
	req := ports.ReservationRefreshRequest{OrderID: "1175824183", UpstreamEventID: "msg-1", OccurredAt: time.Now()}
	if err := p.PublishReservationRefresh(context.Background(), req); err != nil {
		t.Fatalf("publish: %v", err)
	}
	msg := body["messages"].([]any)[0].(map[string]any)
	attrs := msg["attributes"].(map[string]any)
	if attrs["channel"] != "falabella" || attrs["type"] != MessageType || attrs["specVersion"] != "1" {
		t.Fatalf("attributes %v", attrs)
	}
	raw, _ := base64.StdEncoding.DecodeString(msg["data"].(string))
	var decoded Message
	_ = json.Unmarshal(raw, &decoded)
	if decoded.OrderID != "1175824183" || decoded.EventID != "dys-sub-fsc-orders:msg-1:1175824183" || decoded.Channel != "falabella" {
		t.Fatalf("data %+v", decoded)
	}
	// Second publish reuses cached project and token.
	if err := p.PublishReservationRefresh(context.Background(), req); err != nil || calls != 2 {
		t.Fatalf("second publish err=%v calls=%d", err, calls)
	}
}

func TestPublishFullTopicPathSkipsProjectLookup(t *testing.T) {
	var body map[string]any
	calls := 0
	p := newTestPublisher(t, "projects/prd-dyshopnow/topics/topic-inventory-reservation-refresh", http.StatusOK, &body, &calls)
	if err := p.PublishReservationRefresh(context.Background(), ports.ReservationRefreshRequest{OrderID: "1", UpstreamEventID: "m"}); err != nil || calls != 1 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}

func TestPublishNon2xxIsError(t *testing.T) {
	var body map[string]any
	calls := 0
	p := newTestPublisher(t, "topic-inventory-reservation-refresh", http.StatusForbidden, &body, &calls)
	if err := p.PublishReservationRefresh(context.Background(), ports.ReservationRefreshRequest{OrderID: "1", UpstreamEventID: "m"}); err == nil {
		t.Fatalf("expected error on 403")
	}
}

func TestPublishMissingIdentityIsError(t *testing.T) {
	p := New("src", "t", time.Second)
	if err := p.PublishReservationRefresh(context.Background(), ports.ReservationRefreshRequest{OrderID: "1"}); err == nil {
		t.Fatalf("expected error without upstream event id")
	}
}
