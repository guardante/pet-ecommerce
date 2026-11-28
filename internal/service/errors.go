// Package service — бизнес-логика приложения: между транспортным слоем
// (HTTP-хендлеры) и хранилищами (Postgres, MongoDB).
package service

import "errors"

// ErrValidation — базовая ошибка валидации входных данных. Проверяется через
// errors.Is; конкретная причина дописывается через fmt.Errorf("...: %w", ErrValidation).
var ErrValidation = errors.New("validation error")

// ErrInvalidCredentials — неверный email или пароль при входе. Один сентинел
// на оба случая: ответ не раскрывает, существует ли пользователь с таким email.
var ErrInvalidCredentials = errors.New("invalid credentials")
