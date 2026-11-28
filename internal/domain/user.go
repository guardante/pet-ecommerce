// Package domain — модели предметной области (пользователи, товары, заказы)
// и контракт событий. Без зависимостей от БД, HTTP и брокера: domain —
// самый нижний слой, на него ссылаются все, он ни на кого не ссылается.
package domain

import "time"

// User — покупатель магазина. Хранится в Postgres: данные строго реляционные
// (заказы ссылаются на пользователя по id), нужна целостность на уровне БД
// и уникальность email.
type User struct {
	ID        int64     `json:"id"`
	Email     string    `json:"email"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}
