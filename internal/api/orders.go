package api

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"pet-ecommerce/internal/service"
)

// orderItemReq — позиция в заказе из тела запроса.
type orderItemReq struct {
	ProductID string `json:"product_id"`
	Quantity  int    `json:"quantity"`
}

// placeOrderReq — тело запроса на оформление заказа.
type placeOrderReq struct {
	UserEmail string         `json:"user_email"`
	Items     []orderItemReq `json:"items"`
}

// placeOrder обрабатывает POST /orders.
func (a *API) placeOrder(w http.ResponseWriter, r *http.Request) {
	var req placeOrderReq
	if err := decodeJSON(r, &req); err != nil {
		respondErr(w, err)
		return
	}

	// Транспортные DTO перекладываются во входной тип сервиса: HTTP-слой не протекает в бизнес-логику.
	items := make([]service.OrderInputItem, 0, len(req.Items))
	for _, it := range req.Items {
		items = append(items, service.OrderInputItem{
			ProductID: it.ProductID,
			Quantity:  it.Quantity,
		})
	}

	order, err := a.orders.Place(r.Context(), req.UserEmail, items)
	if err != nil {
		respondErr(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, order)
}

// getOrder обрабатывает GET /orders/{id}.
func (a *API) getOrder(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		// «abc» в пути — ошибка клиента, а не сервера: 400 возвращается до похода в сервис и БД.
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid id"})
		return
	}

	order, err := a.orders.Get(r.Context(), id)
	if err != nil {
		respondErr(w, err)
		return
	}

	writeJSON(w, http.StatusOK, order)
}
