package service

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"pet-ecommerce/internal/domain"
	"pet-ecommerce/internal/storage/postgres"
)

// OrderInputItem — позиция заказа, пришедшая снаружи (от HTTP-хендлера).
type OrderInputItem struct {
	ProductID string
	Quantity  int
}

// OrderRepository — интерфейс консумента, объявлен на стороне сервиса,
// а не провайдера (postgres.OrderRepo): тесты подменяют реализацию фейком.
// Контракт: «нет записи» — postgres.ErrNotFound.
type OrderRepository interface {
	Create(ctx context.Context, o domain.Order) (domain.Order, error)
	GetByID(ctx context.Context, id int64) (domain.Order, error)
	ListByUser(ctx context.Context, userID int64) ([]domain.Order, error)
}

// OrderService — оформление заказов: товары читаются из MongoDB (каталог),
// заказ пишется в Postgres (транзакции и целостность), событие уходит в RabbitMQ.
// Зависимости — интерфейсы консумента: хранилище и публикация подменяются фейками в тестах.
type OrderService struct {
	orders    OrderRepository
	users     UserRepository
	products  ProductRepository
	publisher EventPublisher
}

// NewOrderService собирает сервис из двух SQL-репозиториев,
// одного NoSQL-репозитория и публикатора событий (broker.Publisher или его fake).
func NewOrderService(
	orders OrderRepository,
	users UserRepository,
	products ProductRepository,
	publisher EventPublisher,
) *OrderService {
	return &OrderService{
		orders:    orders,
		users:     users,
		products:  products,
		publisher: publisher,
	}
}

// Place оформляет заказ для указанного пользователя: валидирует позиции,
// снимает актуальные данные товаров из каталога и сохраняет заказ.
func (s *OrderService) Place(ctx context.Context, userID int64, items []OrderInputItem) (domain.Order, error) {
	// Пустой заказ и нулевые количества отсекаются до походов в базы.
	if len(items) == 0 {
		return domain.Order{}, fmt.Errorf("%w: order must have items", ErrValidation)
	}
	for _, in := range items {
		if in.Quantity <= 0 {
			return domain.Order{}, fmt.Errorf("%w: quantity must be positive", ErrValidation)
		}
	}

	// Пользователь приходит из токена; проверка существования нужна и ради
	// email в событии order.created — notifier шлёт письмо на этот адрес.
	user, err := s.users.GetByID(ctx, userID)
	if err != nil {
		return domain.Order{}, fmt.Errorf("find user: %w", err)
	}

	order := domain.Order{
		UserID: user.ID,
		Status: "new",
	}
	for _, in := range items {
		// Get — имя метода в интерфейсе консумента; провайдер зовёт его GetByID.
		p, err := s.products.Get(ctx, in.ProductID)
		if err != nil {
			return domain.Order{}, fmt.Errorf("find product %s: %w", in.ProductID, err)
		}

		// Цена фиксируется на момент покупки (из каталога, а не от клиента):
		// история заказа не зависит от будущих изменений цен.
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
		// Заказ уже записан в Postgres: фейлить запрос из-за неудавшейся
		// публикации нельзя — клиент получил бы «ошибку», хотя заказ оформлен.
		// Гарантированная доставка в проде — транзакционный outbox (событие
		// в одной транзакции с заказом, публикация отдельным воркером);
		// здесь достаточно лога.
		slog.Warn("order placed but event publish failed",
			"order_id", order.ID,
			"err", err,
		)
	}

	return order, nil
}

// Get возвращает заказ по id, если запрашивающий — его владелец или админ.
func (s *OrderService) Get(ctx context.Context, id int64, requesterID int64, requesterRole string) (domain.Order, error) {
	order, err := s.orders.GetByID(ctx, id)
	if err != nil {
		return domain.Order{}, err
	}

	// Чужой заказ неотличим от несуществующего (404, а не 403):
	// перебор id не раскрывает, какие заказы у других пользователей есть.
	if order.UserID != requesterID && requesterRole != domain.RoleAdmin {
		return domain.Order{}, postgres.ErrNotFound
	}
	return order, nil
}

// GetList возвращает заказы пользователя, свежие сверху.
func (s *OrderService) GetList(ctx context.Context, userID int64) ([]domain.Order, error) {
	return s.orders.ListByUser(ctx, userID)
}
