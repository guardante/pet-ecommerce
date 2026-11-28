// Package service содержит бизнес-логику приложения: она стоит между
// транспортным слоем (HTTP-хендлеры) и хранилищами (Postgres, MongoDB).
package service

import "errors"

// ErrValidation — базовая ошибка валидации входных данных.
// Вызывающий код может проверить её через errors.Is, не зная деталей:
// конкретная причина дописывается через fmt.Errorf("...: %w", ErrValidation).
var ErrValidation = errors.New("validation error")
