package main

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/d-yanez/dys-sub-fsc-orders/internal/application/usecases"
	"github.com/d-yanez/dys-sub-fsc-orders/internal/infrastructure/fsc"
	mongoadapter "github.com/d-yanez/dys-sub-fsc-orders/internal/infrastructure/mongo"
	"github.com/d-yanez/dys-sub-fsc-orders/internal/infrastructure/reservationrefresh"
	telegramadapter "github.com/d-yanez/dys-sub-fsc-orders/internal/infrastructure/telegram"
	httpint "github.com/d-yanez/dys-sub-fsc-orders/internal/interfaces/http"
	"github.com/d-yanez/dys-sub-fsc-orders/internal/interfaces/http/handlers"
	"github.com/d-yanez/dys-sub-fsc-orders/internal/platform/config"
	"github.com/d-yanez/dys-sub-fsc-orders/internal/platform/logger"
)

func main() {
	cfg := config.Load()
	appLogger := logger.New(cfg.ServiceName, cfg.LogLevel)
	slog.SetDefault(appLogger)

	ctx := context.Background()
	mongoClient, err := mongoadapter.NewClient(ctx, cfg.MongoURI, cfg.MongoDBName)
	if err != nil {
		appLogger.Error("mongo initialization failed", "error", err)
		return
	}
	defer func() {
		_ = mongoClient.Close(ctx)
	}()

	fscClient := fsc.NewClient(cfg.FSCBaseURL, cfg.FSCAPIKey, time.Duration(cfg.HTTPTimeoutMS)*time.Millisecond)
	orderRepo := mongoadapter.NewOrderRepository(mongoClient)
	orderItemRepo := mongoadapter.NewOrderItemRepository(mongoClient)
	eventLogRepo := mongoadapter.NewEventLogRepository(mongoClient)
	telegramClient := telegramadapter.NewClient(
		cfg.SwitchFSCOrderTelegram,
		cfg.TelegramBotToken,
		cfg.TelegramChatID,
		time.Duration(cfg.TelegramTimeoutMS)*time.Millisecond,
	)

	processEventUseCase := usecases.NewProcessOnOrderCreatedUseCase(
		appLogger,
		fscClient,
		orderRepo,
		orderItemRepo,
		eventLogRepo,
		telegramClient,
		cfg.StockViewBaseURL,
	)
	if refreshPublisher := reservationrefresh.New(cfg.ServiceName, cfg.ReservationRefreshTopic, time.Duration(cfg.ReservationRefreshTimeoutMS)*time.Millisecond); refreshPublisher != nil {
		processEventUseCase.WithReservationRefreshPublisher(refreshPublisher)
		appLogger.Info("reservation_refresh_publisher_enabled", "topic", cfg.ReservationRefreshTopic)
	} else {
		appLogger.Info("reservation_refresh_publisher_disabled", "reason", "RESERVATION_REFRESH_TOPIC empty")
	}
	if err := processEventUseCase.WithPromiseAlertFrom(cfg.PromiseAlertFromDate); err != nil {
		appLogger.Error("promise_alert_disabled", "error", err.Error())
	} else {
		appLogger.Info("promise_alert_configured", "enabled", cfg.PromiseAlertFromDate != "", "fromDate", cfg.PromiseAlertFromDate)
	}
	pubSubHandler := handlers.NewPubSubPushHandler(appLogger, processEventUseCase)

	router := httpint.NewRouter(cfg, appLogger, pubSubHandler)
	server := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}

	appLogger.Info("starting dys-sub-fsc-orders", "addr", server.Addr, "environment", cfg.Environment)
	if err := server.ListenAndServe(); err != nil {
		appLogger.Error("server stopped with error", "error", err)
	}
}
