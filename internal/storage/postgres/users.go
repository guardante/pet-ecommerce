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

// Create вставляет пользователя с паролем и ролью, возвращает запись с заполненными ID и CreatedAt.
func (r *UserRepo) Create(ctx context.Context, email, name, passwordHash, role string) (domain.User, error) {
	// UTC везде: TIMESTAMPTZ хранит момент времени, а единая таймзона
	// избавляет от сюрпризов при сравнении и сериализации дат.
	createdAt := time.Now().UTC()

	u := domain.User{Email: email, Name: name}
	err := r.pool.QueryRow(ctx,
		`INSERT INTO users (email, name, password_hash, role, created_at) VALUES ($1, $2, $3, $4, $5)
		 RETURNING id, role, created_at`,
		email, name, passwordHash, role, createdAt,
	).Scan(&u.ID, &u.Role, &u.CreatedAt)
	if err != nil {
		// 23505 — код Postgres для нарушения unique constraint: у users.email
		// стоит UNIQUE, значит пользователь с таким email уже существует.
		// Ошибка драйвера переводится в доменную, чтобы сервис не разбирал коды БД.
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return domain.User{}, ErrAlreadyExists
		}
		return domain.User{}, fmt.Errorf("insert user: %w", err)
	}
	return u, nil
}

// userColumns — список колонок пользователя для SELECT: единый источник,
// чтобы GetByEmail и GetByID не разъехались при добавлении новых полей.
const userColumns = `id, email, name, role, password_hash, created_at`

func scanUser(row pgx.Row) (domain.User, error) {
	var u domain.User
	err := row.Scan(&u.ID, &u.Email, &u.Name, &u.Role, &u.PasswordHash, &u.CreatedAt)
	if err != nil {
		// pgx.ErrNoRows заменяется на свою ErrNotFound, чтобы ошибка
		// драйвера не протекала наружу.
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.User{}, ErrNotFound
		}
		return domain.User{}, fmt.Errorf("scan user: %w", err)
	}
	return u, nil
}

// GetByEmail возвращает пользователя по email или ErrNotFound.
func (r *UserRepo) GetByEmail(ctx context.Context, email string) (domain.User, error) {
	return scanUser(r.pool.QueryRow(ctx,
		`SELECT `+userColumns+` FROM users WHERE email = $1`,
		email,
	))
}

// UpdateAuthData заменяет пароль и роль пользователя. Нужен bootstrap'у:
// учётки, созданные до миграции 002, имеют пустой password_hash и не могут войти.
func (r *UserRepo) UpdateAuthData(ctx context.Context, id int64, passwordHash, role string) error {
	res, err := r.pool.Exec(ctx,
		`UPDATE users SET password_hash = $2, role = $3 WHERE id = $1`,
		id, passwordHash, role,
	)
	if err != nil {
		return fmt.Errorf("update user auth %d: %w", id, err)
	}
	// Ноль строк — пользователь удалён между SELECT и UPDATE (гонка bootstrap'а):
	// без проверки это выглядело бы успешным обновлением.
	if res.RowsAffected() == 0 {
		return fmt.Errorf("update auth data: user %d not found: %w", id, ErrNotFound)
	}
	return nil
}

// GetByID возвращает пользователя по id или ErrNotFound.
func (r *UserRepo) GetByID(ctx context.Context, id int64) (domain.User, error) {
	return scanUser(r.pool.QueryRow(ctx,
		`SELECT `+userColumns+` FROM users WHERE id = $1`,
		id,
	))
}
