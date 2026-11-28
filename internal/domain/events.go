package domain

import "time"

// EventKind — тип события, чтобы не сравнивать «магические» строки по коду.
type EventKind string

const (
	EventOrderCreated   EventKind = "order.created"
	EventUserRegistered EventKind = "user.registered"
)

// Event — контракт между продюсером (API) и консьюмером (notifier).
// Сервисы не знают друг о друге и общаются только через эту структуру,
// публикуя её в RabbitMQ: так монолит остаётся модульным.
type Event struct {
	Kind       EventKind `json:"kind"`
	OccurredAt time.Time `json:"occurred_at"`
	Payload    any       `json:"payload"`
}

// OrderCreatedPayload — данные события «создан заказ».
type OrderCreatedPayload struct {
	OrderID    int64  `json:"order_id"`
	UserID     int64  `json:"user_id"`
	UserEmail  string `json:"user_email"`
	TotalCents int64  `json:"total_cents"`
}

// UserRegisteredPayload — данные события «зарегистрирован пользователь».
type UserRegisteredPayload struct {
	UserID    int64  `json:"user_id"`
	UserEmail string `json:"user_email"`
	Name      string `json:"name"`
}
