package notifier

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"pet-ecommerce/internal/domain"
)

// Handler разбирает события из очереди и отправляет письма. Реализует broker.Handler.
type Handler struct {
	mailer *Mailer
}

// NewHandler собирает обработчик с его зависимостью.
func NewHandler(mailer *Mailer) *Handler {
	return &Handler{mailer: mailer}
}

// Handle обрабатывает одно сообщение из очереди; сигнатура совместима с broker.Handler.
// Возвращённая ошибка означает «не смогли обработать» — broker отправит сообщение в DLX.
func (h *Handler) Handle(ctx context.Context, routingKey string, body []byte) error {
	var ev domain.Event

	// Битое сообщение consumer отправит в DLX: ретраить бессмысленно —
	// сломанный JSON не починится от повторной попытки.
	if err := json.Unmarshal(body, &ev); err != nil {
		return fmt.Errorf("decode event: %w", err)
	}

	switch ev.Kind {
	case domain.EventOrderCreated:
		var p domain.OrderCreatedPayload
		// Payload приходит как map[string]any, поэтому нужен ремаршалинг в конкретную структуру.
		if err := remarshal(ev.Payload, &p); err != nil {
			return fmt.Errorf("remarshal order.created payload: %w", err)
		}
		if err := h.mailer.Send(
			p.UserEmail,
			"Ваш заказ принят!",
			fmt.Sprintf("Заказ #%d на сумму %d коп. принят в обработку.", p.OrderID, p.TotalCents),
		); err != nil {
			return fmt.Errorf("send order email: %w", err)
		}

	case domain.EventUserRegistered:
		var p domain.UserRegisteredPayload
		if err := remarshal(ev.Payload, &p); err != nil {
			return fmt.Errorf("remarshal user.registered payload: %w", err)
		}
		if err := h.mailer.Send(
			p.UserEmail,
			"Добро пожаловать в PetShop!",
			fmt.Sprintf("Привет, %s! Спасибо за регистрацию.", p.Name),
		); err != nil {
			return fmt.Errorf("send welcome email: %w", err)
		}

	default:
		// Незнакомые события не ретраим: возвращаем nil (сообщение уйдёт в ack),
		// чтобы новое событие из будущей версии API не завалило очередь.
		slog.Warn("unknown event kind", "kind", ev.Kind, "routing_key", routingKey)
		return nil
	}

	return nil
}

// remarshal перекладывает payload (map[string]any после json.Unmarshal) в конкретную структуру:
// сериализуем обратно в JSON и разбираем в dst — проще и надёжнее ручного маппинга полей.
func remarshal(payload any, dst any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal payload: %w", err)
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("unmarshal payload: %w", err)
	}
	return nil
}
