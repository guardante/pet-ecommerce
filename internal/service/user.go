package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"pet-ecommerce/internal/auth"
	"pet-ecommerce/internal/domain"
	"pet-ecommerce/internal/storage/postgres"
)

// UserRepository — интерфейс консумента, объявлен на стороне сервиса,
// а не провайдера (postgres.UserRepo): тесты подменяют реализацию фейком.
// Контракт: «нет записи» — postgres.ErrNotFound, «email занят» — postgres.ErrAlreadyExists.
type UserRepository interface {
	Create(ctx context.Context, email, name, passwordHash, role string) (domain.User, error)
	GetByEmail(ctx context.Context, email string) (domain.User, error)
	GetByID(ctx context.Context, id int64) (domain.User, error)
}

// UserService отвечает за регистрацию, вход и поиск пользователей. Письмо-
// приветствие отправляет отдельный процесс notifier, подписанный на событие
// user.registered: разделение ответственности через событие.
type UserService struct {
	repo      UserRepository
	tokens    *auth.TokenManager
	publisher EventPublisher
}

// NewUserService принимает репозиторий, менеджер токенов для Login
// и публикатора событий (broker.Publisher или его fake).
func NewUserService(repo UserRepository, tokens *auth.TokenManager, publisher EventPublisher) *UserService {
	return &UserService{repo: repo, tokens: tokens, publisher: publisher}
}

// Register создаёт пользователя с ролью user и публикует событие user.registered.
func (s *UserService) Register(ctx context.Context, email, name, password string) (domain.User, error) {
	email = strings.ToLower(strings.TrimSpace(email))

	// Валидация минимальная: email нормализуется и должен содержать «@»,
	// имя не может быть пустым, пароль — короче 8 символов.
	if email == "" || !strings.Contains(email, "@") {
		return domain.User{}, fmt.Errorf("%w: invalid email", ErrValidation)
	}
	if name == "" {
		return domain.User{}, fmt.Errorf("%w: name is required", ErrValidation)
	}
	if len(password) < 8 {
		return domain.User{}, fmt.Errorf("%w: password must be at least 8 characters", ErrValidation)
	}

	// Хеш считается до похода в БД: пароль в открытом виде дальше сервиса не идёт.
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return domain.User{}, fmt.Errorf("hash password: %w", err)
	}

	u, err := s.repo.Create(ctx, email, name, string(hash), domain.RoleUser)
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

// dummyHash — заранее вычисленный bcrypt-хеш фиктивного пароля "timing-dummy-password"
// (cost 10 = DefaultCost; сгенерирован через bcrypt.GenerateFromPassword один раз и
// вставлен литералом). Нужен для сравнения на неизвестном email — см. Login.
const dummyHash = "$2a$10$zn4AnrAGyBpDTcwT2JJs5OYk6vLmhnSfq.Q9LTtf3vgCqW/XFzOXW"

// Login проверяет email и пароль, возвращает пользователя и подписанный JWT.
func (s *UserService) Login(ctx context.Context, email, password string) (domain.User, string, error) {
	email = strings.ToLower(strings.TrimSpace(email))

	u, err := s.repo.GetByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			// Сравнение с dummyHash выравнивает время ответа с веткой «неверный
			// пароль» (там выполняется настоящий bcrypt): без него перебор id/email
			// по таймингу отличал бы несуществующие учётки.
			_ = bcrypt.CompareHashAndPassword([]byte(dummyHash), []byte(password))
			return domain.User{}, "", ErrInvalidCredentials
		}
		return domain.User{}, "", fmt.Errorf("get user by email: %w", err)
	}

	// CompareHashAndPassword сравнивает в постоянном времени. Несовпадение —
	// тот же ответ, что и «нет email»: не раскрываем существование учётки.
	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)); err != nil {
		return domain.User{}, "", ErrInvalidCredentials
	}

	token, err := s.tokens.Sign(u.ID, u.Role)
	if err != nil {
		return domain.User{}, "", fmt.Errorf("sign token: %w", err)
	}
	return u, token, nil
}

// GetByID возвращает пользователя по id — тонкая обёртка над репозиторием.
func (s *UserService) GetByID(ctx context.Context, id int64) (domain.User, error) {
	return s.repo.GetByID(ctx, id)
}
