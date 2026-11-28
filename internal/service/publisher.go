package service

import "context"

// EventPublisher — интерфейс консумента, объявлен на стороне сервиса,
// а не провайдера (broker.Publisher): публикация не привязана к живому
// amqp-каналу, тесты подсовывают in-memory fake. broker.Publisher
// удовлетворяет ему структурно, отдельный адаптер не нужен.
type EventPublisher interface {
	Publish(ctx context.Context, routingKey string, event any) error
}
