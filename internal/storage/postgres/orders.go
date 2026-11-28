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
	// Rollback в defer — страховка при любом выходе с ошибкой. После успешного
	// Commit он становится no-op (возвращает ошибку, которую мы игнорируем),
	// поэтому отдельная ветка «если закоммитили — не откатывать» не нужна.
	defer tx.Rollback(ctx) //nolint:errcheck // no-op после Commit, см. комментарий выше

	o.CreatedAt = time.Now().UTC()

	// Статус 'new' проставляет БД по умолчанию, но пишем его явно —
	// так смысл записи виден прямо из запроса.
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
	// rows обязательно закрываем: незакрытый rows удерживает соединение,
	// и оно не вернётся в пул.
	defer rows.Close()

	for rows.Next() {
		var item domain.OrderItem
		if err := rows.Scan(&item.ProductID, &item.Name, &item.Quantity, &item.PriceCents); err != nil {
			return domain.Order{}, fmt.Errorf("scan order item: %w", err)
		}
		o.Items = append(o.Items, item)
	}
	// rows.Err проверяем после цикла: итерация могла оборваться из-за ошибки сети.
	if err := rows.Err(); err != nil {
		return domain.Order{}, fmt.Errorf("iterate order items: %w", err)
	}
	return o, nil
}
