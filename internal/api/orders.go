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
//
//	@Summary Оформить заказ
//	@Description Создаёт заказ для пользователя из токена. Цены позиций фиксируются из каталога на момент покупки.
//	@Tags orders
//	@Accept json
//	@Produce json
//	@Security BearerAuth
//	@Param request body placeOrderReq true "Позиции заказа"
//	@Success 201 {object} domain.Order
//	@Failure 400 {object} ErrorResponse "Пустой заказ или неположительное количество"
//	@Failure 401 {object} ErrorResponse "Токен отсутствует или невалиден"
//	@Failure 404 {object} ErrorResponse "Пользователь или товар не найден"
//	@Router /orders [post]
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
//
//	@Summary Заказ по id
//	@Description Возвращает заказ вместе с позициями. Чужой заказ неотличим от несуществующего — оба случая дают 404.
//	@Tags orders
//	@Produce json
//	@Security BearerAuth
//	@Param id path int true "ID заказа"
//	@Success 200 {object} domain.Order
//	@Failure 400 {object} ErrorResponse "Невалидный id"
//	@Failure 401 {object} ErrorResponse "Токен отсутствует или невалиден"
//	@Failure 404 {object} ErrorResponse "Заказ не найден или принадлежит другому пользователю"
//	@Router /orders/{id} [get]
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
//
//	@Summary Мои заказы
//	@Description Возвращает заказы текущего пользователя вместе с позициями, свежие сверху.
//	@Tags orders
//	@Produce json
//	@Security BearerAuth
//	@Success 200 {array} domain.Order
//	@Failure 401 {object} ErrorResponse "Токен отсутствует или невалиден"
//	@Router /orders/my [get]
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
