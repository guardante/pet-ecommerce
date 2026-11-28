// api — HTTP-сервер приложения: подключается к Postgres, Mongo и RabbitMQ
// и обслуживает REST API на chi.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"pet-ecommerce/internal/api"
	"pet-ecommerce/internal/broker"
	"pet-ecommerce/internal/config"
	"pet-ecommerce/internal/service"
	"pet-ecommerce/internal/storage/mongo"
	"pet-ecommerce/internal/storage/postgres"
)

// check — helper для этапа инициализации: ошибка на старте фатальна,
// смысла продолжать без БД или брокера нет.
func check(err error, what string) {
	if err != nil {
		slog.Error("failed to connect", "what", what, "err", err)
		os.Exit(1)
	}
}

func main() {
	// 1. Конфиг из переменных окружения и структурированные логи в stdout.
	cfg := config.Load()
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, nil)))

	// 2. Контекст, который отменяется по SIGINT/SIGTERM (Ctrl+C, docker stop):
	// сигнал превращается в ctx.Done(), и все этапы завершения видят отмену.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// 3. Пул соединений Postgres: соединения переиспользуются между запросами.
	pgPool, err := postgres.NewPool(ctx, cfg.PostgresDSN)
	check(err, "postgres")
	defer pgPool.Close()

	// 4. Миграции применяем при старте: схема БД актуальна до первых запросов.
	// Путь относительный, поэтому запускать из корня проекта.
	if err := postgres.Migrate(ctx, cfg.PostgresDSN, "migrations"); err != nil {
		slog.Error("migrations failed", "err", err)
		os.Exit(1)
	}

	// 5. Mongo: клиент один на процесс, внутри он сам держит пул соединений.
	mongoClient, err := mongo.NewClient(cfg.MongoURI)
	check(err, "mongo")
	defer mongoClient.Disconnect(context.Background())

	// 6. RabbitMQ: одно соединение и один канал на процесс.
	rabbitConn, rabbitCh, err := broker.Connect(cfg.RabbitURI)
	check(err, "rabbitmq")
	defer rabbitConn.Close()

	// 7. Репозитории — тонкая обёртка над хранилищами; publisher ходит в RabbitMQ.
	userRepo := postgres.NewUserRepo(pgPool)
	orderRepo := postgres.NewOrderRepo(pgPool)
	productRepo := mongo.NewProductRepo(mongoClient, cfg.MongoDB)
	publisher := broker.NewPublisher(rabbitCh)

	// 8. Сервисы — бизнес-логика поверх репозиториев; publisher нужен для публикации
	// событий (order.created, user.registered), которые потом заберёт notifier.
	userSvc := service.NewUserService(userRepo, publisher)
	productSvc := service.NewProductService(productRepo)
	orderSvc := service.NewOrderService(orderRepo, userRepo, productRepo, publisher)

	// 9. HTTP-сервер: роутер собирается вокруг сервисов.
	srv := &http.Server{
		Addr:    cfg.HTTPAddr,
		Handler: api.New(userSvc, productSvc, orderSvc).Router(),
	}

	// 10. ListenAndServe в горутине: main должен разблокироваться и дождаться Ctrl+C.
	go func() {
		slog.Info("api listening", "addr", srv.Addr)
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			// ErrServerClosed — штатный ответ после Shutdown, его игнорируем; остальное — падение.
			slog.Error("listen failed", "err", err)
			stop() // отменяем контекст, чтобы main дошёл до Shutdown
		}
	}()

	// 11. Блокируемся до Ctrl+C (или ошибки листенера выше).
	<-ctx.Done()
	slog.Info("shutting down")

	// Shutdown даёт активным запросам до 10 секунд на завершение, потом рвёт соединения.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		slog.Error("shutdown failed", "err", err)
	}
}
