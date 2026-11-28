package domain

import "time"

// Order — заказ покупателя.
// OrderItem — одна позиция заказа.
// В позициях хранится снапшот имени и цены на момент покупки: товар в Mongo
// может измениться или исчезнуть позже, а заказ обязан остаться неизменным —
// это исторический документ, а не ссылка на текущее состояние каталога.
type Order struct {
	ID         int64       `json:"id"`
	UserID     int64       `json:"user_id"`
	Status     string      `json:"status"`
	TotalCents int64       `json:"total_cents"`
	Items      []OrderItem `json:"items"`
	CreatedAt  time.Time   `json:"created_at"`
}

type OrderItem struct {
	ProductID  string `json:"product_id"`
	Name       string `json:"name"`
	Quantity   int    `json:"quantity"`
	PriceCents int64  `json:"price_cents"`
}
