// Package postgres — слой доступа к данным: пул соединений, миграции и репозитории.
// Весь SQL живёт здесь, сервисный слой про Postgres не знает.
package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// NewPool создаёт пул соединений с Postgres и проверяет доступность БД пингом.
//
// Пул переиспользует соединения: устанавливать новое соединение (TCP-рукопожатие
// плюс аутентификация) на каждый запрос дорого, поэтому приложение держит
// один пул на всё время жизни и отдаёт соединения из него.
func NewPool(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("create connection pool: %w", err)
	}
	// Пинг сразу выявляет проблемы с DSN/сетью на старте приложения,
	// а не при первом же запросе пользователя.
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	return pool, nil
}
