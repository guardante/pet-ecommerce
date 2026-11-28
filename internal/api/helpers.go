package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"pet-ecommerce/internal/service"
	"pet-ecommerce/internal/storage/mongo"
	"pet-ecommerce/internal/storage/postgres"
)

// writeJSON сериализует v в JSON и отправляет ответ с указанным статусом.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// Encode вызывается после WriteHeader: заголовки уходят первыми, статус после них не поменять.
	_ = json.NewEncoder(w).Encode(v)
}

// decodeJSON читает JSON-тело запроса в dst.
// Тело закрывается сразу: иначе keep-alive соединение не вернётся в пул.
func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	return json.NewDecoder(r.Body).Decode(dst)
}

// respondErr — единая точка превращения ошибки сервиса в HTTP-ответ.
// errors.Is разворачивает ошибки, обёрнутые через %w, до первопричины:
// сервисы возвращают, например, fmt.Errorf("get user: %w", postgres.ErrNotFound).
func respondErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, postgres.ErrNotFound), errors.Is(err, mongo.ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
	case errors.Is(err, service.ErrValidation):
		// Текст валидации безопасен для клиента — сообщение формируется сервисом.
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	case errors.Is(err, postgres.ErrAlreadyExists):
		writeJSON(w, http.StatusConflict, map[string]string{"error": "already exists"})
	case errors.Is(err, service.ErrInvalidCredentials):
		// 401 без деталей: неверный пароль и несуществующий email неразличимы.
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid credentials"})
	default:
		// Детали внутренней ошибки клиенту не выдаются: там могут быть DSN, SQL, пути.
		// Для отладки они всё равно попадут в лог через middleware.Logger/Recoverer.
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
	}
}
