// Package config собирает все настройки приложения в одном месте.
// Конфиг не должен быть глобальной переменной: он создаётся один раз в main
// и передаётся тем, кому нужен, — так зависимости видны явно.
package config

import (
	"os"

	"github.com/joho/godotenv"
)

// Config — все внешние параметры (адреса, DSN, строки подключения).
// Поля публичные, чтобы main мог разложить их по конструкторам сервисов.
type Config struct {
	HTTPAddr    string
	PostgresDSN string
	MongoURI    string
	MongoDB     string
	RabbitURI   string
	SMTPHost    string
	SMTPPort    string
	SMTPFrom    string
}

// Load читает переменные окружения (подхватывая .env, если он есть)
// и возвращает заполненный Config с разумными дефолтами для локальной разработки.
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
