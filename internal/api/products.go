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
