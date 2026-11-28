package service

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"pet-ecommerce/internal/broker"
	"pet-ecommerce/internal/domain"
	"pet-ecommerce/internal/storage/mongo"
	"pet-ecommerce/internal/storage/postgres"
)

// OrderInputItem — позиция заказа, пришедшая снаружи (от HTTP-хендлера).
type OrderInputItem struct {
	ProductID string
	Quantity  int
}

// OrderService — самое интересное место проекта: здесь сходятся две базы.
// Товары читаем из MongoDB (каталог), заказ пишем в Postgres (транзакции
// и целостность), затем публикуем событие в RabbitMQ.
type OrderService struct {
	orders    *postgres.OrderRepo
	users     *postgres.UserRepo
	products  *mongo.ProductRepo
	publisher *broker.Publisher
}

// NewOrderService собирает сервис из двух SQL-репозиториев,
// одного NoSQL-репозитория и публикатора брокера.
func NewOrderService(
	orders *postgres.OrderRepo,
	users *postgres.UserRepo,
	products *mongo.ProductRepo,
	publisher *broker.Publisher,
) *OrderService {
	return &OrderService{
		orders:    orders,
		users:     users,
		products:  products,
		publisher: publisher,
	}
}

// Place оформляет заказ: валидирует позиции, проверяет покупателя,
// снимает актуальные данные товаров из каталога и сохраняет заказ.
func (s *OrderService) Place(ctx context.Context, userEmail string, items []OrderInputItem) (domain.Order, error) {
	// Пустой заказ и нулевые количества отсекаем до походов в базы.
	if len(items) == 0 {
		return domain.Order{}, fmt.Errorf("%w: order must have items", ErrValidation)
	}
	for _, in := range items {
		if in.Quantity <= 0 {
			return domain.Order{}, fmt.Errorf("%w: quantity must be positive", ErrValidation)
		}
	}

	user, err := s.users.GetByEmail(ctx, userEmail)
	if err != nil {
		return domain.Order{}, fmt.Errorf("find user: %w", err)
	}

	order := domain.Order{
		UserID: user.ID,
		Status: "new",
	}
	for _, in := range items {
		p, err := s.products.GetByID(ctx, in.ProductID)
		if err != nil {
			return domain.Order{}, fmt.Errorf("find product %s: %w", in.ProductID, err)
		}

		// PriceCents берём из каталога, а не от клиента: фиксируем цену
		// на момент покупки (снапшот), чтобы история заказа не зависела
		// от будущих изменений цен.
		order.Items = append(order.Items, domain.OrderItem{
			ProductID:  in.ProductID,
			Name:       p.Name,
			Quantity:   in.Quantity,
			PriceCents: p.PriceCents,
		})
		order.TotalCents += p.PriceCents * int64(in.Quantity)
	}

	order, err = s.orders.Create(ctx, order)
	if err != nil {
		return domain.Order{}, err
	}

	err = s.publisher.Publish(ctx, "order.created", domain.Event{
		Kind:       domain.EventOrderCreated,
		OccurredAt: time.Now().UTC(),
		Payload: domain.OrderCreatedPayload{
			OrderID:    order.ID,
			UserID:     order.UserID,
			UserEmail:  user.Email,
			TotalCents: order.TotalCents,
		},
	})
	if err != nil {
		// Заказ уже записан в Postgres, поэтому фейлить запрос ради
		// неудавшейся публикации нельзя — клиент получит «ошибку», хотя
		// заказ на самом деле оформлен. Логируем warning и продолжаем.
		// В продакшене для гарантии используют транзакционный outbox:
		// событие пишется в БД в одной транзакции с заказом и публикуется
		// отдельным воркером. Для учебного проекта достаточно лога.
		slog.Warn("order placed but event publish failed",
			"order_id", order.ID,
			"err", err,
		)
	}

	return order, nil
}

// Get возвращает заказ по id — тонкая обёртка над репозиторием.
func (s *OrderService) Get(ctx context.Context, id int64) (domain.Order, error) {
	return s.orders.GetByID(ctx, id)
}
