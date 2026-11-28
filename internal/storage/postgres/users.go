package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"pet-ecommerce/internal/domain"
)

// Ошибки-сентинелы: сервисный слой сравнивает их через errors.Is
// и благодаря этому не знает, что под капотом лежит Postgres.
var (
	ErrNotFound      = errors.New("not found")
	ErrAlreadyExists = errors.New("already exists")
)

// UserRepo инкапсулирует весь SQL по пользователям: сервисный слой
// вызывает методы репозитория и не знает ни про Postgres, ни про pgx.
type UserRepo struct {
	pool *pgxpool.Pool
}

// NewUserRepo принимает готовый пул: пул один на приложение, репозиториев может быть много.
func NewUserRepo(pool *pgxpool.Pool) *UserRepo {
	return &UserRepo{pool: pool}
}

// Create вставляет пользователя и возвращает его с заполненными ID и CreatedAt.
func (r *UserRepo) Create(ctx context.Context, email, name string) (domain.User, error) {
	// UTC везде: TIMESTAMPTZ хранит момент времени, а единая таймзона
	// избавляет от сюрпризов при сравнении и сериализации дат.
	createdAt := time.Now().UTC()

	u := domain.User{Email: email, Name: name}
	err := r.pool.QueryRow(ctx,
		`INSERT INTO users (email, name, created_at) VALUES ($1, $2, $3)
		 RETURNING id, created_at`,
		email, name, createdAt,
	).Scan(&u.ID, &u.CreatedAt)
	if err != nil {
		// 23505 — код Postgres для нарушения unique constraint: у users.email
		// стоит UNIQUE, значит пользователь с таким email уже существует.
		// Переводим ошибку драйвера в доменную, чтобы сервис не разбирал коды БД.
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return domain.User{}, ErrAlreadyExists
		}
		return domain.User{}, fmt.Errorf("insert user: %w", err)
	}
	return u, nil
}

// GetByEmail возвращает пользователя по email или ErrNotFound.
func (r *UserRepo) GetByEmail(ctx context.Context, email string) (domain.User, error) {
	var u domain.User
	err := r.pool.QueryRow(ctx,
		`SELECT id, email, name, created_at FROM users WHERE email = $1`,
		email,
	).Scan(&u.ID, &u.Email, &u.Name, &u.CreatedAt)
	if err != nil {
		// pgx возвращает pgx.ErrNoRows, если запрос не нашёл ни одной строки —
		// заменяем на свою ErrNotFound, чтобы ошибка драйвера не протекала наружу.
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.User{}, ErrNotFound
		}
		return domain.User{}, fmt.Errorf("select user by email: %w", err)
	}
	return u, nil
}
