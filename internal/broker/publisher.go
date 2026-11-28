package broker

import (
	"context"
	"encoding/json"
	"fmt"

	amqp "github.com/rabbitmq/amqp091-go"
)

// Publisher публикует доменные события в основной exchange.
type Publisher struct {
	ch *amqp.Channel
}

// NewPublisher оборачивает уже открытый канал (полученный из Connect).
func NewPublisher(ch *amqp.Channel) *Publisher {
	return &Publisher{ch: ch}
}

// Publish сериализует событие в JSON и публикует его с данным routing key.
func (p *Publisher) Publish(ctx context.Context, routingKey string, event any) error {
	body, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("marshal event: %w", err)
	}

	// DeliveryMode: amqp.Persistent (= 2) помечает сообщение как персистентное —
	// вместе с durable-очередями и exchange'ами это гарантирует, что сообщение
	// переживёт перезапуск RabbitMQ (сообщения пишутся на диск).
	err = p.ch.PublishWithContext(
		ctx,
		ExchangeEvents, // exchange
		routingKey,     // routing key, например "order.created"
		false,          // mandatory: не требуем гарантии, что кто-то подписан
		false,          // immediate: устаревшая опция, всегда false
		amqp.Publishing{
			ContentType:  "application/json",
			DeliveryMode: amqp.Persistent,
			Body:         body,
		},
	)
	if err != nil {
		return fmt.Errorf("publish %s: %w", routingKey, err)
	}
	return nil
}
