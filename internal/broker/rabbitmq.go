// Package broker — интеграция с RabbitMQ: подключение, топология,
// публикация событий и потребление сообщений.
package broker

import (
	"fmt"
	"log/slog"

	amqp "github.com/rabbitmq/amqp091-go"
)

// Имена топологии вынесены в константы: издатели и потребители
// не рассинхронизируются из-за опечаток в строках.
const (
	// ExchangeEvents — основной topic-exchange, в него публикуются все события.
	ExchangeEvents = "events"
	// ExchangeDLX — dead letter exchange: сюда попадают «отравленные» сообщения.
	ExchangeDLX = "events.dlx"
	// QueueNotifyEmail — очередь нотификатора писем.
	QueueNotifyEmail = "notify.email"
	// QueueNotifyEmailDead — кладбище сообщений из QueueNotifyEmail для разбора.
	QueueNotifyEmailDead = "notify.email.dead"
)

// Connect подключается к RabbitMQ и идемпотентно объявляет топологию.
//
// Declare объявляет сущность «если её нет» и безопасен при повторных вызовах
// с теми же параметрами: сервис перезапускается, инстансы стартуют одновременно —
// топология не «ломается» и не дублируется.
//
// Схема потока сообщений:
//
//	                                              (повторный отказ notifier'а)
//	                                  ┌────────────────────────────────────┐
//	                                  │                                    ▼
//	API --publish(routing key)--> [exchange "events", topic] --> queue "notify.email" --> notifier
//	                                  │                                    │  (nack, requeue=false)
//	                                  │                                    ▼
//	                                  │                        [exchange "events.dlx", topic]
//	                                  │                                    │
//	                                  │                                    ▼
//	                                  └────────(не должно случиться)       └--> queue "notify.email.dead"
func Connect(uri string) (*amqp.Connection, *amqp.Channel, error) {
	conn, err := amqp.Dial(uri)
	if err != nil {
		return nil, nil, fmt.Errorf("rabbitmq dial: %w", err)
	}

	ch, err := conn.Channel()
	if err != nil {
		// Если Dial прошёл, а канал открыть не удалось, соединение нужно закрыть,
		// чтобы не осталось «висящего».
		_ = conn.Close()
		return nil, nil, fmt.Errorf("rabbitmq channel: %w", err)
	}

	// --- Топология ---

	// Основной exchange всех событий. Тип "topic": routing key вида "order.created"
	// позволяет очередям подписываться по маскам (например "order.*").
	if err := ch.ExchangeDeclare(ExchangeEvents, "topic", true, false, false, false, nil); err != nil {
		_ = ch.Close()
		_ = conn.Close()
		return nil, nil, fmt.Errorf("declare exchange %s: %w", ExchangeEvents, err)
	}

	// Отдельный exchange для dead letter сообщений.
	if err := ch.ExchangeDeclare(ExchangeDLX, "topic", true, false, false, false, nil); err != nil {
		_ = ch.Close()
		_ = conn.Close()
		return nil, nil, fmt.Errorf("declare exchange %s: %w", ExchangeDLX, err)
	}

	// DLQ объявляется до основной очереди: сообщения могут уехать в dead letter
	// раньше, чем кто-то прочитает их из основной очереди.
	if _, err := ch.QueueDeclare(QueueNotifyEmailDead, true, false, false, false, nil); err != nil {
		_ = ch.Close()
		_ = conn.Close()
		return nil, nil, fmt.Errorf("declare queue %s: %w", QueueNotifyEmailDead, err)
	}

	// '#' в topic-семантике — «любой routing key»: в DLQ попадает всё подряд.
	if err := ch.QueueBind(QueueNotifyEmailDead, "#", ExchangeDLX, false, nil); err != nil {
		_ = ch.Close()
		_ = conn.Close()
		return nil, nil, fmt.Errorf("bind queue %s: %w", QueueNotifyEmailDead, err)
	}

	// x-dead-letter-exchange: сообщение, отклонённое с requeue=false или с истёкшим TTL,
	// автоматически переезжает в DLX.
	if _, err := ch.QueueDeclare(QueueNotifyEmail, true, false, false, false, amqp.Table{
		"x-dead-letter-exchange": ExchangeDLX,
	}); err != nil {
		_ = ch.Close()
		_ = conn.Close()
		return nil, nil, fmt.Errorf("declare queue %s: %w", QueueNotifyEmail, err)
	}

	// notifier подписан на события создания заказа и регистрации пользователя.
	for _, key := range []string{"order.created", "user.registered"} {
		if err := ch.QueueBind(QueueNotifyEmail, key, ExchangeEvents, false, nil); err != nil {
			_ = ch.Close()
			_ = conn.Close()
			return nil, nil, fmt.Errorf("bind queue %s to %s: %w", QueueNotifyEmail, key, err)
		}
	}

	slog.Info("rabbitmq connected", "uri", uri)
	return conn, ch, nil
}
