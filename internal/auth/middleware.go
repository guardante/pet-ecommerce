package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"pet-ecommerce/internal/domain"
)

// ctxKey — приватный тип ключей контекста: ключи-строки коллизируют
// между пакетами, приватный тип гарантирует уникальность.
type ctxKey int

const (
	ctxKeyUserID ctxKey = iota
	ctxKeyRole
)

// respondError отправляет JSON-ошибку. Локальная копия api.writeJSON:
// api импортирует auth, обратная зависимость дала бы цикл.
func respondError(w http.ResponseWriter, status int, msg string) {
	// RFC 6750: 401 сопровождается схемой аутентификации,
	// чтобы клиент понял, что нужен Bearer-токен.
	if status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// AuthRequired требует валидный Bearer-токен в Authorization и кладёт
// user id и role в контекст запроса.
func AuthRequired(tm *TokenManager) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			if !ok || token == "" {
				respondError(w, http.StatusUnauthorized, "unauthorized")
				return
			}

			claims, err := tm.Verify(token)
			if err != nil {
				// Причина (просрочен, битая подпись) не различается:
				// клиенту достаточно знать, что токен не принят.
				respondError(w, http.StatusUnauthorized, "unauthorized")
				return
			}

			ctx := context.WithValue(r.Context(), ctxKeyUserID, claims.UserID)
			ctx = context.WithValue(ctx, ctxKeyRole, claims.Role)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// AdminOnly пропускает только пользователей с ролью admin. Ставится ПОСЛЕ
// AuthRequired: сам токен не проверяет, роль берёт из контекста.
func AdminOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if UserRole(r.Context()) != domain.RoleAdmin {
			respondError(w, http.StatusForbidden, "forbidden")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// UserID возвращает id пользователя из контекста; ok=false — запрос прошёл
// без AuthRequired (для хендлеров, работающих и так, и так).
func UserID(ctx context.Context) (int64, bool) {
	id, ok := ctx.Value(ctxKeyUserID).(int64)
	return id, ok
}

// UserRole возвращает роль из контекста; пустая строка — аутентификации не было.
func UserRole(ctx context.Context) string {
	role, _ := ctx.Value(ctxKeyRole).(string)
	return role
}
