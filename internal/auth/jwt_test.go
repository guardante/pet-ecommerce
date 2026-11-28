package auth

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// testSecret — секрет подписи для тестов TokenManager.
const testSecret = "jwt-test-signing-secret"

func TestTokenManager_SignVerify_Roundtrip(t *testing.T) {
	tm := NewTokenManager(testSecret, time.Hour)

	tests := []struct {
		name   string
		userID int64
		role   string
	}{
		{name: "regular user", userID: 1, role: "user"},
		{name: "admin", userID: 42, role: "admin"},
		{name: "zero id", userID: 0, role: "user"},
		{name: "max int64 id", userID: 9223372036854775807, role: "admin"},
		{name: "empty role claim is tolerated", userID: 7, role: ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			token, err := tm.Sign(tc.userID, tc.role)
			if err != nil {
				t.Fatalf("Sign() неожиданная ошибка: %v", err)
			}
			if token == "" {
				t.Fatal("Sign() вернул пустой токен")
			}

			got, err := tm.Verify(token)
			if err != nil {
				t.Fatalf("Verify() неожиданная ошибка: %v", err)
			}
			if got.UserID != tc.userID {
				t.Errorf("claims.UserID = %d, хочу %d", got.UserID, tc.userID)
			}
			if got.Role != tc.role {
				t.Errorf("claims.Role = %q, хочу %q", got.Role, tc.role)
			}
		})
	}
}

func TestTokenManager_Verify_ExpiredTokenRejected(t *testing.T) {
	// Отрицательный TTL: exp токена уже в прошлом к моменту Verify.
	tm := NewTokenManager(testSecret, -time.Minute)

	token, err := tm.Sign(1, "user")
	if err != nil {
		t.Fatalf("Sign() неожиданная ошибка: %v", err)
	}

	got, err := tm.Verify(token)
	if err == nil {
		t.Fatal("Verify() принял просроченный токен, хочу ошибку")
	}
	// Причина именно истечение срока, а не любая ошибка: срок жизни обязан проверяться.
	if !errors.Is(err, jwt.ErrTokenExpired) {
		t.Errorf("err = %v, хочу причину jwt.ErrTokenExpired (проверка через errors.Is)", err)
	}
	if got != (Claims{}) {
		t.Errorf("Verify() вернул claims %+v, хочу нулевые Claims при ошибке", got)
	}
}

func TestTokenManager_Verify_ForeignSecretRejected(t *testing.T) {
	signer := NewTokenManager("secret-of-the-issuer", time.Hour)
	verifier := NewTokenManager("secret-of-another-party", time.Hour)

	token, err := signer.Sign(1, "user")
	if err != nil {
		t.Fatalf("Sign() неожиданная ошибка: %v", err)
	}

	got, err := verifier.Verify(token)
	if err == nil {
		t.Fatal("Verify() принял токен, подписанный другим секретом, хочу ошибку")
	}
	if !errors.Is(err, jwt.ErrTokenSignatureInvalid) {
		t.Errorf("err = %v, хочу причину jwt.ErrTokenSignatureInvalid (проверка через errors.Is)", err)
	}
	if got != (Claims{}) {
		t.Errorf("Verify() вернул claims %+v, хочу нулевые Claims при ошибке", got)
	}
}

func TestTokenManager_Verify_MalformedTokenRejected(t *testing.T) {
	tm := NewTokenManager(testSecret, time.Hour)

	tests := []struct {
		name  string
		token string
	}{
		{name: "empty string", token: ""},
		{name: "random garbage", token: "garbage-not-a-jwt"},
		{name: "only one segment", token: "eyJhbGciOiJIUzI1NiJ9"},
		{name: "two segments instead of three", token: "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0"},
		{name: "valid shape, invalid base64 payload", token: "eyJhbGciOiJIUzI1NiJ9.!!!not-base64!!!.c2ln"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tm.Verify(tc.token)
			if err == nil {
				t.Fatalf("Verify(%q) не вернул ошибку, хочу отказ", tc.token)
			}
			if got != (Claims{}) {
				t.Errorf("Verify() вернул claims %+v, хочу нулевые Claims при ошибке", got)
			}
		})
	}
}

// TestTokenManager_Verify_AlgNoneRejected — security-тест. Токен с alg:none
// скрафчен вручную (заголовок + payload + пустая подпись) с валидными claims,
// дающими роль admin. Verify обязан отклонить его: у Verify whitelist
// jwt.WithValidMethods([]string{"HS256"}), алгоритм из заголовка токена
// никогда не выбирает способ проверки.
func TestTokenManager_Verify_AlgNoneRejected(t *testing.T) {
	tm := NewTokenManager(testSecret, time.Hour)

	header, err := json.Marshal(map[string]string{"alg": "none", "typ": "JWT"})
	if err != nil {
		t.Fatalf("маршалинг заголовка: %v", err)
	}
	payload, err := json.Marshal(map[string]any{
		"sub":  "1",
		"role": "admin",
		"exp":  time.Now().Add(time.Hour).Unix(),
	})
	if err != nil {
		t.Fatalf("маршалинг payload: %v", err)
	}
	unsigned := base64.RawURLEncoding.EncodeToString(header) + "." +
		base64.RawURLEncoding.EncodeToString(payload) + "."

	got, err := tm.Verify(unsigned)
	if err == nil {
		t.Fatal("Verify() принял токен с alg:none — критичная уязвимость: WithValidMethods(HS256) обязан отклонять")
	}
	if !errors.Is(err, jwt.ErrTokenSignatureInvalid) {
		t.Errorf("err = %v, хочу причину jwt.ErrTokenSignatureInvalid (алгоритм вне whitelist)", err)
	}
	if got != (Claims{}) {
		t.Errorf("Verify() вернул claims %+v, хочу нулевые Claims при ошибке", got)
	}
}
