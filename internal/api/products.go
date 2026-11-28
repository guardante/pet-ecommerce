package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"go.mongodb.org/mongo-driver/v2/bson"

	"pet-ecommerce/internal/domain"
)

// createProductReq — тело запроса на создание товара.
type createProductReq struct {
	Name       string         `json:"name"`
	Category   string         `json:"category"`
	PriceCents int64          `json:"price_cents"`
	Stock      int            `json:"stock"`
	Attributes map[string]any `json:"attributes"`
}

// createProduct обрабатывает POST /products.
//
//	@Summary Создать товар
//	@Description Добавляет товар в каталог. Attributes — произвольные свойства категории. Требуется роль admin.
//	@Tags products
//	@Accept json
//	@Produce json
//	@Security BearerAuth
//	@Param request body createProductReq true "Данные товара"
//	@Success 201 {object} domain.Product
//	@Failure 400 {object} ErrorResponse "Невалидные данные: имя, категория или цена"
//	@Failure 401 {object} ErrorResponse "Токен отсутствует или невалиден"
//	@Failure 403 {object} ErrorResponse "Требуется роль admin"
//	@Router /products [post]
func (a *API) createProduct(w http.ResponseWriter, r *http.Request) {
	var req createProductReq
	if err := decodeJSON(r, &req); err != nil {
		respondErr(w, err)
		return
	}

	// Attributes — произвольные атрибуты категории (размер, порода, вкус корма и т.п.).
	// Сохраняются «как есть» без миграций: гибкая схема — главное преимущество Mongo.
	p := domain.Product{
		Name:       req.Name,
		Category:   req.Category,
		PriceCents: req.PriceCents,
		Stock:      req.Stock,
		Attributes: bson.M(req.Attributes),
	}

	created, err := a.products.Create(r.Context(), p)
	if err != nil {
		respondErr(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, created)
}

// listProducts обрабатывает GET /products?category=... — фильтр необязательный.
//
//	@Summary Список товаров
//	@Description Возвращает каталог; без параметра category — все товары.
//	@Tags products
//	@Produce json
//	@Param category query string false "Фильтр по категории"
//	@Success 200 {array} domain.Product
//	@Failure 500 {object} ErrorResponse "Внутренняя ошибка"
//	@Router /products [get]
func (a *API) listProducts(w http.ResponseWriter, r *http.Request) {
	category := r.URL.Query().Get("category")

	products, err := a.products.List(r.Context(), category)
	if err != nil {
		respondErr(w, err)
		return
	}

	writeJSON(w, http.StatusOK, products)
}

// getProduct обрабатывает GET /products/{id} (id — hex-строка ObjectID).
//
//	@Summary Товар по id
//	@Description Возвращает товар каталога по hex-представлению ObjectID.
//	@Tags products
//	@Produce json
//	@Param id path string true "ID товара (hex ObjectID)"
//	@Success 200 {object} domain.Product
//	@Failure 404 {object} ErrorResponse "Товар не найден"
//	@Router /products/{id} [get]
func (a *API) getProduct(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	product, err := a.products.Get(r.Context(), id)
	if err != nil {
		respondErr(w, err)
		return
	}

	writeJSON(w, http.StatusOK, product)
}

// deleteProduct обрабатывает DELETE /products/{id} (id — hex-строка ObjectID).
//
//	@Summary Удалить товар
//	@Description Удаляет товар из каталога. Требуется роль admin.
//	@Tags products
//	@Security BearerAuth
//	@Param id path string true "ID товара (hex ObjectID)"
//	@Success 204 "Товар удалён"
//	@Failure 401 {object} ErrorResponse "Токен отсутствует или невалиден"
//	@Failure 403 {object} ErrorResponse "Требуется роль admin"
//	@Failure 404 {object} ErrorResponse "Товар не найден"
//	@Router /products/{id} [delete]
func (a *API) deleteProduct(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	if err := a.products.Delete(r.Context(), id); err != nil {
		respondErr(w, err)
		return
	}

	// 204 без тела: возвращать нечего, а 200 с пустым телом ломает клиентов, ожидающих JSON.
	w.WriteHeader(http.StatusNoContent)
}

// updateProduct обрабатывает PUT /products/{id} — полное обновление товара.
//
//	@Summary Обновить товар
//	@Description Заменяет товар целиком (name, category, price_cents, stock, attributes); _id и created_at не изменяются. Требуется роль admin.
//	@Tags products
//	@Accept json
//	@Produce json
//	@Security BearerAuth
//	@Param id path string true "ID товара (hex ObjectID)"
//	@Param request body createProductReq true "Новые данные товара"
//	@Success 200 {object} domain.Product
//	@Failure 400 {object} ErrorResponse "Невалидные данные или тело запроса"
//	@Failure 401 {object} ErrorResponse "Токен отсутствует или невалиден"
//	@Failure 403 {object} ErrorResponse "Требуется роль admin"
//	@Failure 404 {object} ErrorResponse "Товар не найден"
//	@Router /products/{id} [put]
func (a *API) updateProduct(w http.ResponseWriter, r *http.Request) {
	var req createProductReq
	if err := decodeJSON(r, &req); err != nil {
		respondErr(w, err)
		return
	}

	p := domain.Product{
		Name:       req.Name,
		Category:   req.Category,
		PriceCents: req.PriceCents,
		Stock:      req.Stock,
		Attributes: bson.M(req.Attributes),
	}

	updated, err := a.products.Update(r.Context(), chi.URLParam(r, "id"), p)
	if err != nil {
		respondErr(w, err)
		return
	}

	writeJSON(w, http.StatusOK, updated)
}
