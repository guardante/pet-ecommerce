// Package service — бизнес-логика приложения: между транспортным слоем
// (HTTP-хендлеры) и хранилищами (Postgres, MongoDB).
package service

import "errors"

// ErrValidation — базовая ошибка валидации входных данных. Проверяется через
// errors.Is; конкретная причина дописывается через fmt.Errorf("...: %w", ErrValidation).
var ErrValidation = errors.New("validation error")
