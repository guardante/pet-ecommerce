// Package mongo предоставляет клиент MongoDB и репозитории для хранения данных.
// Используется официальный драйвер go.mongodb.org/mongo-driver/v2 (не v1!).
package mongo

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

// NewClient подключается к MongoDB и проверяет соединение пингом.
//
// Отличие драйвера v2 от v1: mongo.Connect больше НЕ принимает context.Context —
// в v2 подключение устанавливается лениво/в фоне, а реальная проверка доступности
// сервера делается отдельным вызовом Ping с собственным контекстом и таймаутом.
// В v1 сигнатура была mongo.Connect(ctx, opts), и это частый источник ошибок при миграции.
func NewClient(uri string) (*mongo.Client, error) {
	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		// Parse/валидация URI или ошибка создания клиента
		return nil, fmt.Errorf("mongo connect: %w", err)
	}

	// Ping — единственный способ убедиться, что сервер реально доступен,
	// потому что Connect в v2 контекст не принимает и не ждёт подключения.
	pingCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := client.Ping(pingCtx, readpref.Primary()); err != nil {
		// Закрываем клиент, чтобы не течь соединениями при неудачном старте
		_ = client.Disconnect(pingCtx)
		return nil, fmt.Errorf("mongo ping: %w", err)
	}

	slog.Info("connected to mongodb", "uri", uri)
	return client, nil
}
