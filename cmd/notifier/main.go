// notifier — отдельный процесс-консьюмер: слушает очередь email-уведомлений
// в RabbitMQ и отправляет письма по SMTP.
// Консьюмер вынесен в отдельный бинарник, чтобы можно было масштабировать
// отправку писем независимо от API (запустить N копий — очередь сама раздаст события между ними).
package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"pet-ecommerce/internal/broker"
	"pet-ecommerce/internal/config"
	"pet-ecommerce/internal/notifier"
)

func main() {
	// 1. Конфиг из окружения и структурированные логи в stdout.
	cfg := config.Load()
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, nil)))

	// 2. Контекст с обработкой Ctrl+C: по сигналу Consume штатно вернётся.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// 3. Соединение не нужно отдельно: всю работу с брокером делает канал,
	// при завершении процесса сокет закроется вместе с ним.
	_, ch, err := broker.Connect(cfg.RabbitURI)
	if err != nil {
		slog.Error("failed to connect", "what", "rabbitmq", "err", err)
		os.Exit(1)
	}
	defer ch.Close()

	// 4. Mailer шлёт письма по SMTP, handler разбирает события и решает, какое письмо отправить.
	mailer := notifier.NewMailer(cfg.SMTPHost, cfg.SMTPPort, cfg.SMTPFrom)
	handler := notifier.NewHandler(mailer)

	slog.Info("notifier listening for events", "queue", broker.QueueNotifyEmail, "smtp", mailer.Addr())

	// 5. Consume блокируется до отмены контекста (Ctrl+C); неуспешные сообщения брокер уводит в DLX.
	if err := broker.Consume(ctx, ch, broker.QueueNotifyEmail, handler.Handle); err != nil && !errors.Is(err, context.Canceled) {
		slog.Error("consume failed", "err", err)
		os.Exit(1)
	}

	slog.Info("notifier stopped gracefully")
}
