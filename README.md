# dys-sub-fsc-orders

Subscriber HTTP Push (Pub/Sub) para eventos de Falabella Seller Center.

En esta etapa (PR4) el servicio implementa:
- bootstrap Go y estructura por capas
- endpoint push `POST /`
- parseo de envelope Pub/Sub (`message.data` base64)
- normalizacion de evento (`eventType || event`)
- filtro de `onOrderCreated`
- cliente FSC (`/order`, `/orderItems`, `/sku`)
- persistencia core en MongoDB (`orders`, `order_items`)
- enriquecimiento fiscal/financiero en `orders.financial` y `orders.addresses`
- `event_logs` con idempotencia simplificada (`processed`, `status`, `attempts`)
- duplicados por `eventType + orderId` ignorados con ACK `200`
- retries habilitados para fallos criticos (`500`)
- enriquecimiento de thumbnail por SKU (degradado a warning si falla)
- notificacion Telegram final (`SUCCESS`, `PARTIAL_SUCCESS`, `FAILED`) con switch
- punto preparado para validacion OIDC (`middleware` stub)

## Endpoints
- `GET /health`
- `POST /`

## Variables de entorno base
- `PORT` (default `8080`)
- `SERVICE_NAME` (default `dys-sub-fsc-orders`)
- `ENVIRONMENT` (default `local`)
- `LOG_LEVEL` (default `INFO`)
- `PUBSUB_SUBSCRIPTION_NAME` (opcional)
- `OIDC_VALIDATION_ENABLED` (default `false`)
- `OIDC_AUDIENCE` (opcional)
- `OIDC_ALLOWED_EMAIL` (opcional)
- `MONGODB_URI` (requerida para correr el servicio)
- `MONGODB_DB_NAME` (default `falabellaDB`)
- `DYS_API_FSC_BASE_URL` (default `https://dys-api-fsc-785293986978.us-central1.run.app`)
- `DYS_API_FSC_API_KEY` (recomendada)
- `HTTP_TIMEOUT_MS_FSC` (default `5000`)
- `STOCK_VIEW_BASE_URL` (default `https://dy-api-utils-785293986978.us-central1.run.app/stock/view`)
- `SWITCH_FSC_ORDER_TELEGRAM` (`true|false`, default `false`)
- `TELEGRAM_BOT_TOKEN`
- `TELEGRAM_CHAT_ID`
- `TELEGRAM_TIMEOUT_MS` (default `5000`)
- `PROMISE_ALERT_FROM_DATE` (`YYYY-MM-DD`, día de `America/Santiago`; vacío: desactivado): además del aviso normal, envía una alerta por Telegram cuando entra una orden no cancelada con promesa de despacho en ese día o después. Requiere `SWITCH_FSC_ORDER_TELEGRAM=true`. Una fecha inválida se registra como `promise_alert_disabled` y no detiene el servicio. Si Telegram falla dos veces, se registra `promise_alert_failed` y la orden se procesa igual.
- `RESERVATION_REFRESH_TOPIC`: Pub/Sub topic for `reservation.refresh.requested` (prod: `topic-inventory-reservation-refresh`; short name or `projects/<p>/topics/<t>`). Empty: publisher disabled.
- `RESERVATION_REFRESH_PUBLISH_TIMEOUT_MS` (default `3000`)

### Reservation refresh

After the order items are persisted (before the event log is completed) the service publishes `{specVersion:"1",type:"reservation.refresh.requested",channel:"falabella",orderId,source:"dys-sub-fsc-orders",eventId:"dys-sub-fsc-orders:<messageId>:<orderId>",occurredAt}` with attributes `type`, `channel`, `specVersion` (same contract as the Mercado Libre producers). The ERP BFF re-reads the order and refreshes Core reservations. Publishing is best effort: a failure is logged as `reservation_refresh_publish_failed` and never changes the ACK (the BFF 15-minute reservation scan covers it; failing would resend Telegram alerts). Duplicates do not publish. Uses the REST API with the Cloud Run metadata token; the runtime service account needs `roles/pubsub.publisher` on the topic.

## Ejecutar local
```bash
go run ./cmd/api
```

## Tests
```bash
go test ./...
```

## Backfill histórico (faltantes)
Script idempotente para poblar `financial` y `addresses` en órdenes antiguas:

```bash
./scripts/backfill_orders_financial.sh --dry-run=true --limit=100 --batch-size=50
./scripts/backfill_orders_financial.sh --dry-run=false --limit=1000 --batch-size=100 --from-order-id=1140000000
```

## Scope v1 pendiente (PRs siguientes)
- cierre deploy productivo 

