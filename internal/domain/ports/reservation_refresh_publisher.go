package ports

import (
	"context"
	"time"
)

// ReservationRefreshRequest asks the ERP BFF to re-read one Falabella order and
// refresh its Core reservations (contract reservation.refresh.requested v1).
type ReservationRefreshRequest struct {
	OrderID         string
	UpstreamEventID string
	OccurredAt      time.Time
}

type ReservationRefreshPublisher interface {
	PublishReservationRefresh(ctx context.Context, req ReservationRefreshRequest) error
}
