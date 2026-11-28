package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// testMiddlewareSecret — секрет подписи для тестов middleware.
const testMiddlewareSecret = "middleware-test-signing-secret"

// newTestTokenManager — менеджер с фиксированным секретом на время тестов.
func newTestTokenManager() *TokenManager {
	return NewTokenManager(testMiddlewareSecret, time.Hour)
}

// authRecorder — финальный хендлер-заглушка: запоминает, что был вызван,
// что ответил и какие claims хендлер видит в контексте запроса.
type authRecorder struct {
	called bool
	status int

	userID int64
	userOK bool
	role   string
}

func (rec *authRecorder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rec.called = true
	rec.userID, rec.userOK = UserID(r.Context())
	rec.role = UserRole(r.Context())
	w.WriteHeader(http.StatusOK)
}

func TestAuthRequired_RejectsMissingOrMalformedAuth(t *testing.T) {
	tm := newTestTokenManager()
	handler := &authRecorder{}
	wrapped := AuthRequired(tm)(handler)

	valid, err := tm.Sign(1, "user")
	if err != nil {
		t.Fatalf("Sign() неожиданная ошибка: %v", err)
	}

	tests := []struct {
		name   string
		header string // значение заголовка Authorization; "" — заголовок не ставится вовсе
	}{
		{name: "no Authorization header", header: ""},
		{name: "Bearer without token", header: "Bearer"},
		{name: "Bearer with space but empty token", header: "Bearer "},
		{name: "non-Bearer scheme", header: "Basic dXNlcjpwYXNz"},
		{name: "lowercase bearer scheme", header: "bearer " + valid},
		{name: "Bearer with garbage token", header: "Bearer garbage.token.value"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			handler.called = false

			req := httptest.NewRequest(http.MethodGet, "/orders", nil)
			if tc.header != "" {
				req.Header.Set("Authorization", tc.header)
			}
			rec := httptest.NewRecorder()

			wrapped.ServeHTTP(rec, req)

			if rec.Code != http.StatusUnauthorized {
				t.Errorf("status = %d, хочу %d", rec.Code, http.StatusUnauthorized)
			}
			if handler.called {
				t.Error("защищённый хендлер выполнился, хотя аутентификация не пройдена")
			}
		})
	}
}

func TestAuthRequired_PassesClaimsToContext(t *testing.T) {
	tm := newTestTokenManager()
	handler := &authRecorder{}
	wrapped := AuthRequired(tm)(handler)

	token, err := tm.Sign(42, "admin")
	if err != nil {
		t.Fatalf("Sign() неожиданная ошибка: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/orders", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	wrapped.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, хочу %d", rec.Code, http.StatusOK)
	}
	if !handler.called {
		t.Fatal("хендлер не вызван, хотя токен валиден")
	}
	if !handler.userOK || handler.userID != 42 {
		t.Errorf("UserID из контекста = (%d, %v), хочу (42, true)", handler.userID, handler.userOK)
	}
	if handler.role != "admin" {
		t.Errorf("UserRole из контекста = %q, хочу %q", handler.role, "admin")
	}
}

func TestAuthRequired_AdminOnly_RoleCheck(t *testing.T) {
	tm := newTestTokenManager()
	handler := &authRecorder{}

	tests := []struct {
		name       string
		role       string
		wantStatus int
		wantCalled bool
	}{
		{
			name:       "user role is forbidden",
			role:       "user",
			wantStatus: http.StatusForbidden,
			wantCalled: false,
		},
		{
			name:       "admin role passes",
			role:       "admin",
			wantStatus: http.StatusOK,
			wantCalled: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			handler.called = false

			// Порядок из роутера: AuthRequired ставит контекст, AdminOnly читает роль из него.
			wrapped := AuthRequired(tm)(AdminOnly(handler))

			token, err := tm.Sign(1, tc.role)
			if err != nil {
				t.Fatalf("Sign() неожиданная ошибка: %v", err)
			}

			req := httptest.NewRequest(http.MethodGet, "/admin/stats", nil)
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()

			wrapped.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Errorf("status = %d, хочу %d", rec.Code, tc.wantStatus)
			}
			if handler.called != tc.wantCalled {
				t.Errorf("хендлер вызван = %v, хочу %v", handler.called, tc.wantCalled)
			}
		})
	}
}

func TestContextHelpers_BareContext(t *testing.T) {
	t.Run("UserID on background context", func(t *testing.T) {
		id, ok := UserID(context.Background())
		if ok {
			t.Error("ok = true на голом контексте, хочу false")
		}
		if id != 0 {
			t.Errorf("id = %d, хочу 0", id)
		}
	})

	t.Run("UserRole on background context", func(t *testing.T) {
		if role := UserRole(context.Background()); role != "" {
			t.Errorf("role = %q, хочу пустую строку", role)
		}
	})

	t.Run("AdminOnly denies request that bypassed middleware", func(t *testing.T) {
		// Запрос идёт мимо AuthRequired: контекст пуст, роли admin нет — отказ.
		handler := &authRecorder{}
		wrapped := AdminOnly(handler)

		req := httptest.NewRequest(http.MethodGet, "/admin/stats", nil)
		rec := httptest.NewRecorder()

		wrapped.ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden {
			t.Errorf("status = %d, хочу %d", rec.Code, http.StatusForbidden)
		}
		if handler.called {
			t.Error("хендлер выполнился на запросе без аутентификации")
		}
	})
}
