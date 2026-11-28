// Package auth — выпуск и проверка JWT-токенов и chi-middleware аутентификации.
package auth

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// TokenManager выпускает и проверяет JWT с подписью HS256.
//
// HS256 — симметричный алгоритм: один секрет и на выпуск, и на проверку.
// Для монолита, где токен выпускает и проверяет один процесс, этого достаточно;
// асимметрия (RS256/EdDSA) нужна, когда подписывает один сервис, а проверяют
// многие и не должны уметь подписывать. TTL 24 часа — компромисс: окно жизни
// украденного токена ограничено, при этом пользователю не нужен ежедневный
// повторный вход в учебном проекте. Refresh-токены сознательно не вводятся.
// Роль берётся из токена: смена роли в БД вступает в силу после истечения TTL
// уже выданных токенов.
type TokenManager struct {
	secret []byte
	ttl    time.Duration
}

// NewTokenManager принимает секрет подписи и время жизни токена.
func NewTokenManager(secret string, ttl time.Duration) *TokenManager {
	return &TokenManager{secret: []byte(secret), ttl: ttl}
}

// Sign выпускает подписанный токен для пользователя с указанной ролью.
func (m *TokenManager) Sign(userID int64, role string) (string, error) {
	now := time.Now()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub":  fmt.Sprint(userID),
		"role": role,
		"iat":  now.Unix(),
		"exp":  now.Add(m.ttl).Unix(),
	})
	signed, err := token.SignedString(m.secret)
	if err != nil {
		return "", fmt.Errorf("sign token: %w", err)
	}
	return signed, nil
}

// Claims — полезная нагрузка токена, нужная приложению.
type Claims struct {
	UserID int64
	Role   string
}

// Verify разбирает токен и проверяет подпись и срок действия.
func (m *TokenManager) Verify(tokenString string) (Claims, error) {
	var mc jwt.MapClaims
	token, err := jwt.ParseWithClaims(tokenString, &mc, func(_ *jwt.Token) (any, error) {
		return m.secret, nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}))
	if err != nil {
		// Просроченный, битый или чужой токен — одна и та же ошибка,
		// причину клиенту не раскрываем.
		return Claims{}, fmt.Errorf("verify token: %w", err)
	}
	if !token.Valid {
		return Claims{}, errors.New("token is not valid")
	}

	sub, ok := mc["sub"].(string)
	if !ok {
		return Claims{}, errors.New("token has no sub claim")
	}
	userID, err := strconv.ParseInt(sub, 10, 64)
	if err != nil {
		return Claims{}, fmt.Errorf("parse sub claim: %w", err)
	}
	// role — необязательный claim: токен без роли трактуется как обычный пользователь.
	role, _ := mc["role"].(string)

	return Claims{UserID: userID, Role: role}, nil
}
