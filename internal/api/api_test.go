package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"pet-ecommerce/internal/auth"
	"pet-ecommerce/internal/domain"
	"pet-ecommerce/internal/service"
	"pet-ecommerce/internal/storage/mongo"
	"pet-ecommerce/internal/storage/postgres"
)

// Фейки api-тестов. Фейки из package service (fakeUserRepo и др.) тут
// недоступны: *_test.go одного пакета не компилируются в тестовый бинарь
// другого пакета. Конструкторы сервисов принимают интерфейсы консумента,
// поэтому достаточно минимальных реализаций — только то, чего требуют
// конструкторы и проверяемые эндпоинты.

type fakeUsersRepo struct{ createCalls int }

var _ service.UserRepository = (*fakeUsersRepo)(nil)

func (f *fakeUsersRepo) Create(_ context.Context, email, name, passwordHash, role string) (domain.User, error) {
	f.createCalls++
	return domain.User{ID: 1, Email: email, Name: name, Role: role, PasswordHash: passwordHash, CreatedAt: time.Now().UTC()}, nil
}

func (f *fakeUsersRepo) GetByEmail(_ context.Context, _ string) (domain.User, error) {
	return domain.User{}, postgres.ErrNotFound
}

func (f *fakeUsersRepo) GetByID(_ context.Context, _ int64) (domain.User, error) {
	return domain.User{}, postgres.ErrNotFound
}

type fakeProductsRepo struct {
	items       map[string]domain.Product
	createCalls int
	deleteCalls int
}

var _ service.ProductRepository = (*fakeProductsRepo)(nil)

func (f *fakeProductsRepo) Create(_ context.Context, p domain.Product) (domain.Product, error) {
	f.createCalls++
	p.ID = bson.NewObjectID()
	p.CreatedAt = time.Now().UTC()
	f.items[p.ID.Hex()] = p
	return p, nil
}

func (f *fakeProductsRepo) Get(_ context.Context, id string) (domain.Product, error) {
	p, ok := f.items[id]
	if !ok {
		return domain.Product{}, mongo.ErrNotFound
	}
	return p, nil
}

func (f *fakeProductsRepo) List(_ context.Context, _ string) ([]domain.Product, error) {
	return nil, nil
}

func (f *fakeProductsRepo) Update(_ context.Context, id string, _ domain.Product) (domain.Product, error) {
	p, ok := f.items[id]
	if !ok {
		return domain.Product{}, mongo.ErrNotFound
	}
	return p, nil
}

func (f *fakeProductsRepo) Delete(_ context.Context, id string) error {
	f.deleteCalls++
	if _, err := bson.ObjectIDFromHex(id); err != nil {
		return mongo.ErrNotFound
	}
	if _, ok := f.items[id]; !ok {
		return mongo.ErrNotFound
	}
	delete(f.items, id)
	return nil
}

type fakeOrdersRepo struct{}

var _ service.OrderRepository = (*fakeOrdersRepo)(nil)

func (f *fakeOrdersRepo) Create(_ context.Context, o domain.Order) (domain.Order, error) {
	o.ID = 1
	o.CreatedAt = time.Now().UTC()
	return o, nil
}

func (f *fakeOrdersRepo) GetByID(_ context.Context, _ int64) (domain.Order, error) {
	return domain.Order{}, postgres.ErrNotFound
}

func (f *fakeOrdersRepo) ListByUser(_ context.Context, _ int64) ([]domain.Order, error) {
	return nil, nil
}

type fakeEvents struct{ routingKeys []string }

var _ service.EventPublisher = (*fakeEvents)(nil)

func (f *fakeEvents) Publish(_ context.Context, routingKey string, _ any) error {
	f.routingKeys = append(f.routingKeys, routingKey)
	return nil
}

// apiEnv — стенд api-теста: роутер, менеджер токенов и ручки на фейки.
type apiEnv struct {
	handler  http.Handler
	tokens   *auth.TokenManager
	users    *fakeUsersRepo
	products *fakeProductsRepo
}

func newTestAPI(t *testing.T) apiEnv {
	t.Helper()

	tokens := auth.NewTokenManager("api-test-secret", time.Hour)
	users := &fakeUsersRepo{}
	products := &fakeProductsRepo{items: make(map[string]domain.Product)}

	userSvc := service.NewUserService(users, tokens, &fakeEvents{})
	productSvc := service.NewProductService(products)
	orderSvc := service.NewOrderService(&fakeOrdersRepo{}, users, products, &fakeEvents{})

	handler := New(userSvc, productSvc, orderSvc, tokens).Router()
	return apiEnv{handler: handler, tokens: tokens, users: users, products: products}
}

// do отправляет запрос на роутер; token — payload Bearer-токена ("" — без заголовка).
func do(t *testing.T, h http.Handler, method, target, token, body string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// decodeErrBody разбирает тело ошибки {"error": "..."}; не-JSON заваливает тест.
func decodeErrBody(t *testing.T, rec *httptest.ResponseRecorder) ErrorResponse {
	t.Helper()

	var resp ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("тело ответа не JSON: %q (%v)", rec.Body.String(), err)
	}
	return resp
}

// TestAPI_Register_RejectsInvalidBody — контракт фикса: битое или пустое тело
// на POST — это 400 {"error":"invalid request body"} клиента, а не 500 сервера.
// Причина декодирования (EOF, синтаксис, типы) наружу не раскрывается.
func TestAPI_Register_RejectsInvalidBody(t *testing.T) {
	env := newTestAPI(t)

	tests := []struct {
		name string
		body string
	}{
		{name: "broken json", body: "{not json"},
		{name: "empty body", body: ""},
		{name: "json array instead of object", body: "[1,2]"},
		{name: "wrong field types", body: `{"email":123}`},
	}

	const wantBody = `{"error":"invalid request body"}`

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := do(t, env.handler, http.MethodPost, "/users/register", "", tc.body)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, хочу %d", rec.Code, http.StatusBadRequest)
			}
			// Identity-сравнение всего тела: ровно эта строка, без деталей декодирования.
			if got := strings.TrimSpace(rec.Body.String()); got != wantBody {
				t.Errorf("тело = %q, хочу ровно %q", got, wantBody)
			}
			if env.users.createCalls != 0 {
				t.Errorf("repo.Create вызван %d раз, ожидалось 0: битое тело не должно доходить до сервиса", env.users.createCalls)
			}
		})
	}
}

// TestAPI_Register_ReportsValidation — валидный JSON с невалидными полями
// проходит декодирование и падает на правилах сервиса: 400 с текстом
// валидации (он безопасен для клиента, сообщение формирует сервис).
func TestAPI_Register_ReportsValidation(t *testing.T) {
	env := newTestAPI(t)

	tests := []struct {
		name string
		body string
	}{
		{name: "email without @", body: `{"email":"no-at-mail.example.com","name":"Ivan","password":"password123"}`},
		{name: "short password", body: `{"email":"ivan@example.com","name":"Ivan","password":"abc"}`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := do(t, env.handler, http.MethodPost, "/users/register", "", tc.body)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, хочу %d", rec.Code, http.StatusBadRequest)
			}
			if !strings.Contains(rec.Body.String(), "validation") {
				t.Errorf("тело = %q, хочу упоминание валидации (service.ErrValidation)", rec.Body.String())
			}
			if env.users.createCalls != 0 {
				t.Errorf("repo.Create вызван %d раз, ожидалось 0: невалидные данные не доходят до сервиса", env.users.createCalls)
			}
		})
	}
}

// TestAPI_CreateProduct_AccessAndBody — модель доступа POST /products:
// 401 без токена, 403 с ролью user, и только админ доходит до обработчика,
// где то же битое тело даёт 400 invalid request body, а валидное — 201.
func TestAPI_CreateProduct_AccessAndBody(t *testing.T) {
	env := newTestAPI(t)

	admin, err := env.tokens.Sign(1, domain.RoleAdmin)
	if err != nil {
		t.Fatalf("Sign(admin) неожиданная ошибка: %v", err)
	}
	user, err := env.tokens.Sign(2, domain.RoleUser)
	if err != nil {
		t.Fatalf("Sign(user) неожиданная ошибка: %v", err)
	}

	validBody := `{"name":"Leather leash","category":"toys","price_cents":1290}`

	tests := []struct {
		name       string
		token      string
		body       string
		wantStatus int
		wantErr    string // ожидаемый текст {"error": ...}; "" — проверяется только статус
	}{
		{
			name:       "no token is 401",
			token:      "",
			body:       validBody,
			wantStatus: http.StatusUnauthorized,
			wantErr:    "unauthorized",
		},
		{
			name:       "user role is 403",
			token:      user,
			body:       validBody,
			wantStatus: http.StatusForbidden,
			wantErr:    "forbidden",
		},
		{
			name:       "admin with broken json is 400",
			token:      admin,
			body:       "{not json",
			wantStatus: http.StatusBadRequest,
			wantErr:    "invalid request body",
		},
		{
			name:       "admin with valid json creates",
			token:      admin,
			body:       validBody,
			wantStatus: http.StatusCreated,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := do(t, env.handler, http.MethodPost, "/products/", tc.token, tc.body)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, хочу %d", rec.Code, tc.wantStatus)
			}
			if tc.wantErr != "" {
				if got := decodeErrBody(t, rec).Error; got != tc.wantErr {
					t.Errorf("error = %q, хочу %q", got, tc.wantErr)
				}
			}
		})
	}

	// Хранилище увидело только админский валидный запрос: модель доступа
	// отсекла 401/403-кейсы, декодирование — битое тело.
	if env.products.createCalls != 1 {
		t.Errorf("repo.Create вызван %d раз, ожидался 1", env.products.createCalls)
	}
}

func TestAPI_Health(t *testing.T) {
	env := newTestAPI(t)

	rec := do(t, env.handler, http.MethodGet, "/health", "", "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, хочу %d", rec.Code, http.StatusOK)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != `{"status":"ok"}` {
		t.Errorf("тело = %q, хочу ровно %q", got, `{"status":"ok"}`)
	}
}

// TestAPI_DeleteProduct_MissingIs404 — pin контракта 404: удаление
// несуществующего товара (валидный hex, пустой каталог) — 404 {"error":"not found"}.
func TestAPI_DeleteProduct_MissingIs404(t *testing.T) {
	env := newTestAPI(t)

	admin, err := env.tokens.Sign(1, domain.RoleAdmin)
	if err != nil {
		t.Fatalf("Sign(admin) неожиданная ошибка: %v", err)
	}

	missing := bson.NewObjectID().Hex()
	rec := do(t, env.handler, http.MethodDelete, "/products/"+missing, admin, "")

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, хочу %d", rec.Code, http.StatusNotFound)
	}
	if got := decodeErrBody(t, rec).Error; got != "not found" {
		t.Errorf("error = %q, хочу %q", got, "not found")
	}
	if env.products.deleteCalls != 1 {
		t.Errorf("repo.Delete вызван %d раз, ожидался 1", env.products.deleteCalls)
	}
}
