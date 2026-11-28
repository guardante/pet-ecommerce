package api

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"pet-ecommerce/internal/auth"
	"pet-ecommerce/internal/service"
)

// orderItemReq — позиция в заказе из тела запроса.
type orderItemReq struct {
	ProductID string `json:"product_id"`
	Quantity  int    `json:"quantity"`
}

// placeOrderReq — тело запроса на оформление заказа. Покупатель берётся
// из токена (auth.UserID), поэтому в теле не передаётся.
type placeOrderReq struct {
	Items []orderItemReq `json:"items"`
}

// placeOrder обрабатывает POST /orders.
func (a *API) placeOrder(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserID(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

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

	order, err := a.orders.Place(r.Context(), userID, items)
	if err != nil {
		respondErr(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, order)
}

// getOrder обрабатывает GET /orders/{id}: заказ виден владельцу или админу.
func (a *API) getOrder(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserID(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		// «abc» в пути — ошибка клиента, а не сервера: 400 возвращается до похода в сервис и БД.
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid id"})
		return
	}

	order, err := a.orders.Get(r.Context(), id, userID, auth.UserRole(r.Context()))
	if err != nil {
		respondErr(w, err)
		return
	}

	writeJSON(w, http.StatusOK, order)
}

// listMyOrders обрабатывает GET /orders/my — заказы текущего пользователя.
func (a *API) listMyOrders(w http.ResponseWriter, r *http.Request) {
	userID, ok := auth.UserID(r.Context())
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	orders, err := a.orders.GetList(r.Context(), userID)
	if err != nil {
		respondErr(w, err)
		return
	}

	writeJSON(w, http.StatusOK, orders)
}
