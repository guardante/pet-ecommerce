package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"pet-ecommerce/internal/domain"
)

// OrderRepo инкапсулирует SQL по заказам и позициям заказа.
type OrderRepo struct {
	pool *pgxpool.Pool
}

// NewOrderRepo принимает готовый пул, как и остальные репозитории.
func NewOrderRepo(pool *pgxpool.Pool) *OrderRepo {
	return &OrderRepo{pool: pool}
}

// Create сохраняет заказ вместе с позициями и возвращает его с заполненными ID и CreatedAt.
//
// Заказ и его позиции лежат в двух разных таблицах; без транзакции сбой
// посреди вставок оставил бы в БД заказ «без содержимого». Транзакция
// гарантирует атомарность: либо сохранится всё, либо ничего.
func (r *OrderRepo) Create(ctx context.Context, o domain.Order) (domain.Order, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.Order{}, fmt.Errorf("begin order tx: %w", err)
	}
	// Rollback в defer — страховка при любом выходе с ошибкой; после успешного
	// Commit он становится no-op, отдельная ветка «если закоммитили — не откатывать» не нужна.
	defer tx.Rollback(ctx) //nolint:errcheck // no-op после Commit, см. комментарий выше

	o.CreatedAt = time.Now().UTC()

	// Статус 'new' проставляется БД по умолчанию, но пишется явно —
	// смысл записи виден из запроса.
	err = tx.QueryRow(ctx,
		`INSERT INTO orders (user_id, status, total_cents, created_at)
		 VALUES ($1, 'new', $2, $3)
		 RETURNING id`,
		o.UserID, o.TotalCents, o.CreatedAt,
	).Scan(&o.ID)
	if err != nil {
		return domain.Order{}, fmt.Errorf("insert order: %w", err)
	}

	for _, item := range o.Items {
		if _, err := tx.Exec(ctx,
			`INSERT INTO order_items (order_id, product_id, name, quantity, price_cents)
			 VALUES ($1, $2, $3, $4, $5)`,
			o.ID, item.ProductID, item.Name, item.Quantity, item.PriceCents,
		); err != nil {
			return domain.Order{}, fmt.Errorf("insert order item %s: %w", item.ProductID, err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.Order{}, fmt.Errorf("commit order tx: %w", err)
	}
	return o, nil
}

// ListByUser возвращает заказы пользователя вместе с позициями, отсортированные
// по created_at по убыванию (свежие сверху).
//
// Позиции собираются одним запросом через ANY($1) по всем order_id сразу:
// запрос на каждый заказ дал бы классический N+1.
func (r *OrderRepo) ListByUser(ctx context.Context, userID int64) ([]domain.Order, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT id, user_id, status, total_cents, created_at
		 FROM orders WHERE user_id = $1
		 ORDER BY created_at DESC`,
		userID,
	)
	if err != nil {
		return nil, fmt.Errorf("select orders of user %d: %w", userID, err)
	}
	defer rows.Close()

	orders := make([]domain.Order, 0)
	ids := make([]int64, 0)
	for rows.Next() {
		var o domain.Order
		if err := rows.Scan(&o.ID, &o.UserID, &o.Status, &o.TotalCents, &o.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan order of user %d: %w", userID, err)
		}
		orders = append(orders, o)
		ids = append(ids, o.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate orders of user %d: %w", userID, err)
	}
	if len(ids) == 0 {
		// Пустой непустой-"nil" срез: клиент получает [], а не null.
		return orders, nil
	}

	// items — позиции, сгруппированные по order_id: один запрос вместо запроса на заказ.
	itemsByOrder, err := r.itemsByOrderIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range orders {
		orders[i].Items = itemsByOrder[orders[i].ID]
	}
	return orders, nil
}

// itemsByOrderIDs загружает позиции для перечисленных заказов одним запросом
// и возвращает их сгруппированными по order_id.
func (r *OrderRepo) itemsByOrderIDs(ctx context.Context, orderIDs []int64) (map[int64][]domain.OrderItem, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT order_id, product_id, name, quantity, price_cents
		 FROM order_items WHERE order_id = ANY($1)`,
		orderIDs,
	)
	if err != nil {
		return nil, fmt.Errorf("select order items for orders %v: %w", orderIDs, err)
	}
	defer rows.Close()

	items := make(map[int64][]domain.OrderItem, len(orderIDs))
	for rows.Next() {
		var orderID int64
		var item domain.OrderItem
		if err := rows.Scan(&orderID, &item.ProductID, &item.Name, &item.Quantity, &item.PriceCents); err != nil {
			return nil, fmt.Errorf("scan order item: %w", err)
		}
		items[orderID] = append(items[orderID], item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate order items: %w", err)
	}
	return items, nil
}

// GetByID возвращает заказ по id вместе с позициями (два запроса:
// сначала сам заказ, затем его позиции).
func (r *OrderRepo) GetByID(ctx context.Context, id int64) (domain.Order, error) {
	var o domain.Order
	err := r.pool.QueryRow(ctx,
		`SELECT id, user_id, status, total_cents, created_at FROM orders WHERE id = $1`,
		id,
	).Scan(&o.ID, &o.UserID, &o.Status, &o.TotalCents, &o.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Order{}, ErrNotFound
		}
		return domain.Order{}, fmt.Errorf("select order %d: %w", id, err)
	}

	rows, err := r.pool.Query(ctx,
		`SELECT product_id, name, quantity, price_cents FROM order_items WHERE order_id = $1`,
		id,
	)
	if err != nil {
		return domain.Order{}, fmt.Errorf("select order items for order %d: %w", id, err)
	}
	// rows закрывается обязательно: незакрытый rows удерживает соединение,
	// и оно не вернётся в пул.
	defer rows.Close()

	for rows.Next() {
		var item domain.OrderItem
		if err := rows.Scan(&item.ProductID, &item.Name, &item.Quantity, &item.PriceCents); err != nil {
			return domain.Order{}, fmt.Errorf("scan order item: %w", err)
		}
		o.Items = append(o.Items, item)
	}
	// rows.Err проверяется после цикла: итерация могла оборваться из-за ошибки сети.
	if err := rows.Err(); err != nil {
		return domain.Order{}, fmt.Errorf("iterate order items: %w", err)
	}
	return o, nil
}
