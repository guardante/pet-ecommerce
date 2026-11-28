// Package api — HTTP-слой: маршрутизация (chi) и обработчики запросов.
// Слой знает только про сервисы: бизнес-логика и хранилища — ниже.
package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	httpSwagger "github.com/swaggo/http-swagger"

	"pet-ecommerce/internal/auth"
	"pet-ecommerce/internal/service"
	_ "pet-ecommerce/internal/swagger" // регистрирует сгенерированный OpenAPI spec
)

// API хранит зависимости HTTP-слоя: сервисы и менеджер токенов для middleware —
// никаких репозиториев: handler → service → storage, каждый слой меняется независимо.
type API struct {
	users    *service.UserService
	products *service.ProductService
	orders   *service.OrderService
	tokens   *auth.TokenManager
}

// New собирает API с его зависимостями.
func New(users *service.UserService, products *service.ProductService, orders *service.OrderService, tokens *auth.TokenManager) *API {
	return &API{users: users, products: products, orders: orders, tokens: tokens}
}

// health отвечает на GET /health — проверка живости для healthcheck'а.
//
//	@Summary Healthcheck
//	@Description Проверка живости для docker-compose healthcheck и балансировщика.
//	@Tags health
//	@Produce json
//	@Success 200 {object} map[string]string "Статус сервиса"
//	@Router /health [get]
func (a *API) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// Router собирает middleware и все маршруты приложения.
func (a *API) Router() http.Handler {
	r := chi.NewRouter()

	// RequestID — уникальный id каждого запроса (заголовок X-Request-Id):
	// по нему один и тот же запрос находится в логах API, notifier и БД.
	r.Use(middleware.RequestID)

	// Recoverer — паника в обработчике превращается в ответ 500 и запись в лог,
	// а не в падение процесса: сервер продолжает работать.
	r.Use(middleware.Recoverer)

	// Logger — пишет метод, путь, статус и длительность каждого запроса;
	// без него не понять, «что происходило», когда придёт багрепорт.
	r.Use(middleware.Logger)

	// Проверка живости для docker-compose healthcheck / балансировщика.
	r.Get("/health", a.health)

	// Swagger UI с сгенерированным spec (make swagger). Для учебного проекта роут открыт всегда.
	r.Get("/swagger/*", httpSwagger.WrapHandler)

	r.Route("/users", func(r chi.Router) {
		// register и login — единственные маршруты без токена: токен ещё не выдан,
		// аутентифицироваться больше нечем.
		r.Post("/register", a.registerUser)
		r.Post("/login", a.loginUser)

		r.Group(func(r chi.Router) {
			r.Use(auth.AuthRequired(a.tokens))
			r.Get("/me", a.me)
		})
	})

	r.Route("/products", func(r chi.Router) {
		r.Get("/", a.listProducts)
		r.Get("/{id}", a.getProduct)

		// Изменение каталога (создание, обновление, удаление) — только админ:
		// цепочка AuthRequired → AdminOnly, AdminOnly берёт роль из контекста,
		// который заполняет AuthRequired.
		r.Group(func(r chi.Router) {
			r.Use(auth.AuthRequired(a.tokens))
			r.Use(auth.AdminOnly)
			r.Post("/", a.createProduct)
			r.Put("/{id}", a.updateProduct)
			r.Delete("/{id}", a.deleteProduct)
		})
	})

	r.Route("/orders", func(r chi.Router) {
		r.Group(func(r chi.Router) {
			r.Use(auth.AuthRequired(a.tokens))
			r.Post("/", a.placeOrder)
			// chi сопоставляет статический путь /my раньше параметра /{id}.
			r.Get("/my", a.listMyOrders)
			r.Get("/{id}", a.getOrder)
		})
	})

	return r
}
