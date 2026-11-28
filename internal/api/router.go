// Package api — HTTP-слой приложения: маршрутизация (chi) и обработчики запросов.
// Слой знает только про сервисы: бизнес-логика и хранилища спрятаны ниже.
package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"pet-ecommerce/internal/service"
)

// API хранит зависимости HTTP-слоя. Только сервисы, никаких репозиторий:
// handler → service → storage, так каждый слой можно менять независимо.
type API struct {
	users    *service.UserService
	products *service.ProductService
	orders   *service.OrderService
}

// New собирает API с его зависимостями.
func New(users *service.UserService, products *service.ProductService, orders *service.OrderService) *API {
	return &API{users: users, products: products, orders: orders}
}

// Router собирает middleware и все маршруты приложения.
func (a *API) Router() http.Handler {
	r := chi.NewRouter()

	// RequestID — каждому запросу выдаётся уникальный id (и заголовок X-Request-Id):
	// по нему можно найти один и тот же запрос в логах API, notifier и БД.
	r.Use(middleware.RequestID)

	// Recoverer — паника в обработчике не роняет весь процесс,
	// а превращается в ответ 500 и запись в лог: сервер продолжает работать.
	r.Use(middleware.Recoverer)

	// Logger — пишет метод, путь, статус и длительность каждого запроса;
	// без него невозможно понять, «что происходило», когда придёт багрепорт.
	r.Use(middleware.Logger)

	// Проверка живости для docker-compose healthcheck / балансировщика.
	r.Get("/health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	r.Route("/users", func(r chi.Router) {
		r.Post("/", a.createUser)
		r.Get("/{email}", a.getUserByEmail)
	})

	r.Route("/products", func(r chi.Router) {
		r.Post("/", a.createProduct)
		r.Get("/", a.listProducts)
		r.Get("/{id}", a.getProduct)
		r.Delete("/{id}", a.deleteProduct)
	})

	r.Route("/orders", func(r chi.Router) {
		r.Post("/", a.placeOrder)
		r.Get("/{id}", a.getOrder)
	})

	return r
}
