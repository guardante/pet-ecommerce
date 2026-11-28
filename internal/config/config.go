// Package config собирает настройки приложения в одном месте. Конфиг —
// не глобальная переменная: создаётся один раз в main и передаётся тем,
// кому нужен, — зависимости видны явно.
package config

import (
	"os"

	"github.com/joho/godotenv"
)

// DefaultJWTSecret — дефолт секрета для локальной разработки; имя публичное,
// чтобы main предупредил о работе «на дефолте».
const DefaultJWTSecret = "dev-secret-change-me"

// Config — все внешние параметры (адреса, DSN, строки подключения).
// Поля публичные, чтобы main раскладывал их по конструкторам сервисов.
type Config struct {
	HTTPAddr      string
	PostgresDSN   string
	MongoURI      string
	MongoDB       string
	RabbitURI     string
	SMTPHost      string
	SMTPPort      string
	SMTPFrom      string
	JWTSecret     string
	AdminEmail    string
	AdminPassword string
}

// Load читает переменные окружения (подхватывая .env, если он есть)
// и возвращает Config с дефолтами для локальной разработки.
func Load() *Config {
	// Ошибка игнорируется сознательно: .env — необязательный файл,
	// в проде настройки приходят только из окружения.
	_ = godotenv.Load()

	return &Config{
		HTTPAddr:    get("HTTP_ADDR", ":8080"),
		PostgresDSN: get("POSTGRES_DSN", "postgres://pet:pet@localhost:5433/petshop?sslmode=disable"),
		MongoURI:    get("MONGO_URI", "mongodb://localhost:27017"),
		MongoDB:     get("MONGO_DB", "petshop"),
		RabbitURI:   get("RABBIT_URI", "amqp://pet:pet@localhost:5672/"),
		SMTPHost:    get("SMTP_HOST", "localhost"),
		SMTPPort:    get("SMTP_PORT", "1025"),
		SMTPFrom:    get("SMTP_FROM", "petshop@example.com"),

		// Дефолт секрета — только для локальной разработки.
		JWTSecret: get("JWT_SECRET", DefaultJWTSecret),
		// Пустые AdminEmail/AdminPassword — bootstrap админа пропускается.
		AdminEmail:    get("ADMIN_EMAIL", ""),
		AdminPassword: get("ADMIN_PASSWORD", ""),
	}
}

// get возвращает значение переменной окружения или дефолт,
// чтобы каждый вызов не обрастал повторяющимися if-ами.
func get(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
