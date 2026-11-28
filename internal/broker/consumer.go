package broker

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

// Handler — колбэк потребителя: получает routing key и тело сообщения; ошибка влияет на ack/nack.
type Handler func(ctx context.Context, routingKey string, body []byte) error

// Consume слушает очередь и вызывает h для каждого сообщения, пока жив контекст.
//
// autoAck=false: брокер не считает сообщение доставленным до явного Ack,
// поэтому при падении notifier'а или отмене контекста до Ack сообщение
// остаётся в очереди и доставляется заново — письма не теряются.
func Consume(ctx context.Context, ch *amqp.Channel, queue string, h Handler) error {
	// consumer="", autoAck=false, exclusive=false, noLocal=false, noWait=false
	msgs, err := ch.Consume(queue, "", false, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("consume queue %s: %w", queue, err)
	}

	for {
		select {
		case <-ctx.Done():
			// Штатная остановка сервиса — не ошибка, возвращается nil.
			return nil
		case msg, ok := <-msgs:
			if !ok {
				// Канал с брокером закрыт (обрыв связи или shutdown):
				// решение о переподключении принимает вызывающий код.
				return nil
			}
			process(ctx, ch, msg, h)
		}
	}
}

// process обрабатывает одно сообщение и управляет его судьбой (ack/nack).
//
// Политика повторов:
//   - успех                       -> Ack: брокер удаляет сообщение;
//   - ошибка в первый раз         -> Nack с requeue=true: сообщение вернётся в очередь;
//   - ошибка на повторной доставке (Redelivered=true) -> Nack с requeue=false:
//     сообщение уедет в dead letter queue (events.dlx -> notify.email.dead),
//     чтобы не зациклиться на «отравленном» сообщении и не заблокировать очередь.
func process(ctx context.Context, ch *amqp.Channel, msg amqp.Delivery, h Handler) {
	// Обработка ограничена по времени: зависший handler не должен держать
	// незакрытое сообщение вечно.
	pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	err := h(pctx, msg.RoutingKey, msg.Body)
	switch {
	case err == nil:
		if ackErr := msg.Ack(false); ackErr != nil {
			slog.Error("ack failed", "routing_key", msg.RoutingKey, "error", ackErr)
		}

	case msg.Redelivered:
		// Это уже вторая попытка — дальше ретраить бессмысленно, сообщение уходит в DLX.
		slog.Error("handler failed on redelivery, moving to DLX",
			"routing_key", msg.RoutingKey,
			"error", err,
		)
		if nackErr := msg.Nack(false, false); nackErr != nil {
			slog.Error("nack to DLX failed", "routing_key", msg.RoutingKey, "error", nackErr)
		}

	default:
		// Первая попытка — сообщение возвращается в очередь на повтор.
		slog.Warn("handler failed, requeueing",
			"routing_key", msg.RoutingKey,
			"error", err,
		)
		if nackErr := msg.Nack(false, true); nackErr != nil {
			slog.Error("nack with requeue failed", "routing_key", msg.RoutingKey, "error", nackErr)
		}
	}
}
