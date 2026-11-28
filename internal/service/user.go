package service

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"pet-ecommerce/internal/broker"
	"pet-ecommerce/internal/domain"
	"pet-ecommerce/internal/storage/postgres"
)

// UserService отвечает за регистрацию и поиск пользователей. Письмо-приветствие
// отправляет отдельный процесс notifier, подписанный на событие user.registered:
// разделение ответственности через событие.
type UserService struct {
	repo      *postgres.UserRepo
	publisher *broker.Publisher
}

// NewUserService принимает репозиторий (Postgres) и публикатора брокера (RabbitMQ).
func NewUserService(repo *postgres.UserRepo, publisher *broker.Publisher) *UserService {
	return &UserService{repo: repo, publisher: publisher}
}

// Register создаёт пользователя и публикует событие user.registered.
func (s *UserService) Register(ctx context.Context, email, name string) (domain.User, error) {
	email = strings.ToLower(strings.TrimSpace(email))

	// Валидация минимальная: email нормализуется и должен содержать «@»,
	// имя не может быть пустым.
	if email == "" || !strings.Contains(email, "@") {
		return domain.User{}, fmt.Errorf("%w: invalid email", ErrValidation)
	}
	if name == "" {
		return domain.User{}, fmt.Errorf("%w: name is required", ErrValidation)
	}

	u, err := s.repo.Create(ctx, email, name)
	if err != nil {
		return domain.User{}, err
	}

	err = s.publisher.Publish(ctx, "user.registered", domain.Event{
		Kind:       domain.EventUserRegistered,
		OccurredAt: time.Now().UTC(),
		Payload: domain.UserRegisteredPayload{
			UserID:    u.ID,
			UserEmail: u.Email,
			Name:      u.Name,
		},
	})
	if err != nil {
		// Пользователь уже создан в БД: откат и ошибка клиенту сделали бы только хуже —
		// регистрация состоялась. Лог warning, запрос продолжается.
		// Гарантированная доставка в проде — транзакционный outbox (событие
		// в одной транзакции с сущностью, публикация отдельным воркером);
		// здесь достаточно лога.
		slog.Warn("user registered but event publish failed",
			"user_id", u.ID,
			"err", err,
		)
	}

	return u, nil
}

// GetByEmail возвращает пользователя по email — тонкая обёртка над репозиторием.
func (s *UserService) GetByEmail(ctx context.Context, email string) (domain.User, error) {
	return s.repo.GetByEmail(ctx, email)
}
