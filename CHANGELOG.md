# Changelog

Формат — [Keep a Changelog](https://keepachangelog.com/ru/1.1.0/), версии —
[SemVer](https://semver.org/lang/ru/).

## [0.1.0] — 2026-11-29

Первый рабочий срез: e-commerce API с двумя СУБД, событийной шиной, email-нотификациями
и полноценной аутентификацией.

### Added

- HTTP API на chi: регистрация и вход пользователей, каталог товаров (MongoDB),
  оформление заказов (Postgres), healthcheck.
- Аутентификация: выпуск и проверка JWT (HS256, TTL 24 ч, `github.com/golang-jwt/jwt/v5`);
  роли `user`/`admin` в claims.
- Middleware `AuthRequired` (Bearer-токен, 401 + `WWW-Authenticate`) и `AdminOnly`
  (403); хелперы `UserID`/`UserRole` для хендлеров.
- Регистрация с bcrypt-хешированием пароля (минимум 8 символов), вход с
  неразличимыми ответами на «нет email» и «неверный пароль».
- Маршруты: `POST /users/register`, `POST /users/login`, `GET /users/me`,
  `POST /orders`, `GET /orders/my`, `GET /orders/{id}`, `PUT /products/{id}`;
  создание/обновление/удаление каталога — только для админов.
- Список заказов пользователя (`GET /orders/my`, `ORDER BY created_at DESC`) с
  загрузкой позиций одним запросом `ANY($1)` — без N+1.
- Обновление товара целиком: mongo `$set` полного документа (включая `attributes`),
  `MatchedCount == 0` → 404; валидация имени/категории/цены до записи.
- Bootstrap админа при старте API из `ADMIN_EMAIL`/`ADMIN_PASSWORD`; учётке,
  созданной до миграции 002 без пароля, хеш и роль задаются при старте.
- Миграция `002_user_auth.sql`: колонки `users.password_hash` и `users.role`.
- События `order.created` и `user.registered` через RabbitMQ (topic-exchange,
  persistent, durable-очереди) с DLX для сбойных сообщений; notifier отправляет
  письма через SMTP (MailPit в dev).
- Автоматическое применение SQL-миграций при старте API (simple protocol, повтор
  безопасен).
- Интерфейсы консумента в сервисном слое (`UserRepository`, `ProductRepository`,
  `OrderRepository`, `EventPublisher`) и unit-тесты сервисов на фейках.
- Документация: README, `docs/architecture.md`, пять ADR.

### Security

- Пароли хранятся только как bcrypt-хеши (`bcrypt.DefaultCost`); хеш никогда не
  сериализуется наружу (`json:"-"` в доменной модели).
- `Verify` JWT фиксирует допустимые алгоритмы (`WithValidMethods(["HS256"])`) —
  защита от algorithm confusion (`alg: none`, подмена алгоритма).
- Ответ логина неразличим для «нет такого email» и «неверный пароль» (единый
  401 `invalid credentials`), время ответа выровнено фиктивным bcrypt-сравнением
  (`dummyHash`) — защита от user enumeration по таймингу.
- Чужой заказ отвечает тем же 404, что и несуществующий, — перебор id не
  раскрывает чужие заказы (ADR-005).
- Предупреждение при старте на дефолтном `JWT_SECRET`.

### Changed

- Postgres в docker-compose на хостовом порту **5433** (вместо стандартного 5432 —
  он часто занят локальным Postgres); DSN по умолчанию обновлён соответственно.
