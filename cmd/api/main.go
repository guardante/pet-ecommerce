// api — HTTP-сервер: подключается к Postgres, Mongo и RabbitMQ
// и обслуживает REST API на chi.
//
//	@title Pet E-commerce API
//	@version 0.1.0
//	@description E-commerce для животных: каталог товаров хранится в MongoDB, пользователи и заказы — в Postgres, события уходят в RabbitMQ, письма отправляет отдельный процесс notifier.
//	@description Аутентификация — JWT (Bearer) с ролями user/admin; изменение каталога доступно только админам, заказы видят владелец и админ.
//	@BasePath /
//
//	@securityDefinitions.apikey BearerAuth
//	@in header
//	@name Authorization
//	@description Укажите заголовок Authorization со значением Bearer {token}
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

	"golang.org/x/crypto/bcrypt"

	"pet-ecommerce/internal/api"
	"pet-ecommerce/internal/auth"
	"pet-ecommerce/internal/broker"
	"pet-ecommerce/internal/config"
	"pet-ecommerce/internal/domain"
	"pet-ecommerce/internal/service"
	"pet-ecommerce/internal/storage/mongo"
	"pet-ecommerce/internal/storage/postgres"
)

// jwtTTL — время жизни выданного токена; компромисс между удобством
// и окном риска украденного токена.
const jwtTTL = 24 * time.Hour

// check прерывает инициализацию при ошибке: без БД или брокера продолжать нет смысла.
func check(err error, what string) {
	if err != nil {
		slog.Error("failed to connect", "what", what, "err", err)
		os.Exit(1)
	}
}

// bootstrapAdmin создаёт администратора; если пользователь с таким email уже
// существует, но без пароля (создан до миграции 002), — задаёт ему хеш и роль.
func bootstrapAdmin(ctx context.Context, users *postgres.UserRepo, email, password string) {
	// Хеш считается до Create; пароль в открытом виде дальше main не идёт.
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		slog.Error("admin bootstrap failed", "err", err)
		return
	}

	u, err := users.GetByEmail(ctx, email)
	switch {
	case err == nil && u.PasswordHash == "":
		// Учётка без хеша не вошла бы никогда: досоздаём пароль и роль admin.
		if err := users.UpdateAuthData(ctx, u.ID, string(hash), domain.RoleAdmin); err != nil {
			slog.Error("admin bootstrap failed", "err", err)
			return
		}
		slog.Info("admin user bootstrapped", "email", email)
		return
	case err == nil:
		slog.Info("admin user already exists, bootstrap skipped", "email", email)
		return
	case !errors.Is(err, postgres.ErrNotFound):
		slog.Error("admin bootstrap failed", "err", err)
		return
	}

	if _, err := users.Create(ctx, email, "admin", string(hash), domain.RoleAdmin); err != nil {
		slog.Error("admin bootstrap failed", "err", err)
		return
	}
	slog.Info("admin user bootstrapped", "email", email)
}

func main() {
	// 1. Конфиг из переменных окружения, структурированные логи в stdout.
	cfg := config.Load()
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, nil)))

	// 2. Контекст отменяется по SIGINT/SIGTERM (Ctrl+C, docker stop):
	// сигнал превращается в ctx.Done(), и все этапы завершения видят отмену.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// 3. Пул соединений Postgres: соединения переиспользуются между запросами.
	pgPool, err := postgres.NewPool(ctx, cfg.PostgresDSN)
	check(err, "postgres")
	defer pgPool.Close()

	// 4. Миграции применяются при старте: схема БД актуальна до первых запросов.
	// Путь относительный — запускать из корня проекта.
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

	// 8. Bootstrap админа: без учётки с ролью admin админские маршруты
	// (изменение каталога) недоступны никому. Настройка через окружение,
	// чтобы пароль не попадал в код и репозиторий.
	if cfg.AdminEmail != "" && cfg.AdminPassword != "" {
		bootstrapAdmin(ctx, userRepo, cfg.AdminEmail, cfg.AdminPassword)
	}

	// 9. Сервисы — бизнес-логика поверх репозиториев; publisher нужен для публикации
	// событий (order.created, user.registered), которые заберёт notifier.
	if cfg.JWTSecret == config.DefaultJWTSecret {
		// Предупреждение вместо падения: локальная разработка на дефолте нормальна,
		// но молча работать «на предсказуемом секрете» в проде нельзя.
		slog.Warn("JWT secret is default — tokens can be forged; set JWT_SECRET")
	}
	tokens := auth.NewTokenManager(cfg.JWTSecret, jwtTTL)
	userSvc := service.NewUserService(userRepo, tokens, publisher)
	productSvc := service.NewProductService(productRepo)
	orderSvc := service.NewOrderService(orderRepo, userRepo, productRepo, publisher)

	// 10. HTTP-сервер: роутер собирается вокруг сервисов.
	srv := &http.Server{
		Addr:    cfg.HTTPAddr,
		Handler: api.New(userSvc, productSvc, orderSvc, tokens).Router(),
	}

	// 11. ListenAndServe в горутине: main должен разблокироваться и дождаться Ctrl+C.
	go func() {
		slog.Info("api listening", "addr", srv.Addr)
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			// ErrServerClosed — штатный ответ после Shutdown; остальное — падение.
			slog.Error("listen failed", "err", err)
			stop() // отмена контекста, чтобы main дошёл до Shutdown
		}
	}()

	// 12. Блокировка до Ctrl+C (или ошибки листенера выше).
	<-ctx.Done()
	slog.Info("shutting down")

	// Shutdown даёт активным запросам до 10 секунд на завершение, потом рвёт соединения.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		slog.Error("shutdown failed", "err", err)
	}
}
