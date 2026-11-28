-- Аутентификация: пароль (bcrypt-хеш) и роль для разграничения прав.
-- DEFAULT заполняет значениями уже существующие строки: users мог создаться до этой миграции.
ALTER TABLE users ADD COLUMN IF NOT EXISTS password_hash TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN IF NOT EXISTS role TEXT NOT NULL DEFAULT 'user';
