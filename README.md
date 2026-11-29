[![CI](https://github.com/guardante/pet-ecommerce/actions/workflows/ci.yml/badge.svg)](https://github.com/guardante/pet-ecommerce/actions/workflows/ci.yml)

# Pet e-commerce 🐾

Учебный e-commerce проект для животных на Go: модульный монолит, в котором заказы и
пользователи хранятся в Postgres, каталог — в MongoDB, а API и нотификатор писем
общаются через RabbitMQ. Аутентификация — JWT (HS256) с ролями `user`/`admin`;
отправка писем изолирована в отдельный процесс и в dev-окружении попадает в MailPit.

## Архитектура

```mermaid
flowchart TD
    C["Клиент (curl / HTTP)"] --> API["API, Go + chi (:8080)"]
    API -->|"users, orders (SQL, транзакции)"| PG[("Postgres :5433")]
    API -->|"products (гибкие атрибуты)"| MG[("MongoDB :27017")]
    API -->|"publish: order.created, user.registered"| MQ[("RabbitMQ :5672")]
    MQ -->|"consume: notify.email"| N["notifier, Go"]
    N -->|"SMTP :1025"| MP["MailPit (UI :8025)"]
    MQ -.->|"nack без requeue → DLX"| DLX[("notify.email.dead")]
```

- **Postgres** — пользователи и заказы: транзакции, внешние ключи, уникальность email.
- **MongoDB** — каталог: у категорий разные наборы атрибутов (у ошейника — размер/цвет,
  у корма — вес/вкус), схема не требует миграций.
- **RabbitMQ** — событийная шина: API и notifier не знают друг о друге.
- **MailPit** — локальный SMTP с веб-интерфейсом; в проде заменяется на AWS SES.

Ключевая деталь: в позициях заказа хранится **снапшот** имени и цены на момент покупки —
товар в Mongo может измениться или исчезнуть, заказ остаётся неизменным.

## Возможности

- JWT-аутентификация (HS256, TTL 24 ч) и роли `user`/`admin`; bcrypt для паролей.
- Разграничение доступа: каталог могут изменять только админы; заказы видят владелец
  и админ (чужой заказ неотличим от несуществующего — ответ 404, не 403).
- Каталог с произвольными атрибутами категорий без миграций схемы.
- Оформление заказа в транзакции: заказ + позиции либо сохраняются целиком, либо нет.
- События `order.created` и `user.registered` через topic-exchange; сбойная обработка
  уходит в dead-letter queue; очереди durable, сообщения persistent.
- Автоматические SQL-миграции при старте API (повторный запуск безопасен).
- Bootstrap админа из переменных окружения при старте (см. `ADMIN_EMAIL`).
- OpenAPI-спецификация из аннотаций кода (swaggo) и Swagger UI на `/swagger`.

## Быстрый старт

Требуются Go и Docker. Из корня проекта:

```bash
# 1. Инфраструктура: postgres, mongo, rabbitmq, mailpit
make infra

# 2. API-сервер (терминал 1) — сам применит миграции и создаст админа, если задан ADMIN_EMAIL
make api

# 3. Consumer нотификаций (терминал 2)
make notifier
```

Конфиг: скопируйте `.env.example` в `.env` или рассчитывайте на дефолты.
Запускать из корня: мигратор ищет каталог `migrations/` относительно рабочей директории.

Swagger UI доступен на http://localhost:8080/swagger/index.html — спецификация
OpenAPI генерируется из аннотаций хендлеров (swaggo). После изменения хендлеров
перегенерируйте spec: `make swagger`.

### Переменные окружения

| Переменная | Дефолт | Описание |
|---|---|---|
| `HTTP_ADDR` | `:8080` | Адрес HTTP-сервера |
| `POSTGRES_DSN` | `postgres://pet:pet@localhost:5433/petshop?sslmode=disable` | DSN Postgres (порт 5433: 5432 часто занят локальным Postgres) |
| `MONGO_URI` | `mongodb://localhost:27017` | Адрес MongoDB |
| `MONGO_DB` | `petshop` | Имя базы каталога |
| `RABBIT_URI` | `amqp://pet:pet@localhost:5672/` | Адрес RabbitMQ |
| `SMTP_HOST` / `SMTP_PORT` / `SMTP_FROM` | `localhost` / `1025` / `petshop@example.com` | Отправка писем (MailPit в dev) |
| `JWT_SECRET` | `dev-secret-change-me` | Секрет HS256 для подписи JWT. Дефолт годится только для локальной разработки; при работе на дефолте API пишет warning |
| `ADMIN_EMAIL` / `ADMIN_PASSWORD` | пустые | Данные админа для bootstrap при старте API: пользователь создаётся, если его нет; если существует с пустым паролем (до миграции 002) — получает пароль и роль `admin`. Пустые значения — bootstrap пропускается |

## API

| Метод | Путь | Доступ | Описание |
|---|---|---|---|
| GET | `/health` | публично | Healthcheck |
| POST | `/users/register` | публично | Регистрация: `{email, name, password}` (пароль от 8 символов) → 201 |
| POST | `/users/login` | публично | Вход: `{email, password}` → `{token, user}` |
| GET | `/users/me` | auth | Текущий пользователь по токену |
| GET | `/products` | публично | Каталог, фильтр `?category=` |
| GET | `/products/{id}` | публично | Товар по id (hex ObjectID) |
| POST | `/products` | admin | Создать товар |
| PUT | `/products/{id}` | admin | Обновить товар целиком |
| DELETE | `/products/{id}` | admin | Удалить товар |
| POST | `/orders` | auth | Оформить заказ: `{items: [{product_id, quantity}]}` |
| GET | `/orders/my` | auth | Заказы текущего пользователя, свежие сверху |
| GET | `/orders/{id}` | auth | Заказ по id — владелец или админ (чужой → 404) |

Коды ошибок: 400 — невалидные данные; 401 — нет/неверный токен или неверные учётные
данные (с заголовком `WWW-Authenticate: Bearer`, где применимо); 403 — не админ;
404 — не найдено (включая чужой заказ); 409 — email уже занят; 500 — без деталей
внутренней ошибки.

## Сценарий использования

Понадобится `jq` (для извлечения токена из ответа). Админ создаётся через bootstrap:
перед `make api` положите в `.env` строки `ADMIN_EMAIL=admin@example.com` и
`ADMIN_PASSWORD=admin-password-1`, затем запустите API.

```bash
# 1. Зарегистрировать покупателя → в очередь уходит user.registered, notifier шлёт welcome-письмо
curl -X POST localhost:8080/users/register \
  -d '{"email":"anna@example.com","name":"Anna","password":"anna-password-1"}'

# 2. Войти как покупатель и сохранить токен
TOKEN=$(curl -s -X POST localhost:8080/users/login \
  -d '{"email":"anna@example.com","password":"anna-password-1"}' | jq -r .token)

# 3. Войти как админ (учётка создана bootstrap'ом на шаге запуска API)
ADMIN_TOKEN=$(curl -s -X POST localhost:8080/users/login \
  -d '{"email":"admin@example.com","password":"admin-password-1"}' | jq -r .token)

# 4. Админ добавляет товары (attributes произвольные — гибкая схема Mongo)
curl -X POST localhost:8080/products \
  -H "Authorization: Bearer $ADMIN_TOKEN" \
  -d '{"name":"Ошейник кожаный","category":"collars","price_cents":1290,"stock":10,"attributes":{"color":"brown","size":"L"}}'

curl -X POST localhost:8080/products \
  -H "Authorization: Bearer $ADMIN_TOKEN" \
  -d '{"name":"Корм для кошек","category":"food","price_cents":2590,"stock":100,"attributes":{"weight_kg":2,"flavor":"salmon"}}'

# 5. Каталог доступен без токена
curl "localhost:8080/products?category=food"

# 6. Покупатель оформляет заказ (product_id — из ответа шага 4)
curl -X POST localhost:8080/orders \
  -H "Authorization: Bearer $TOKEN" \
  -d '{"items":[{"product_id":"<id>","quantity":2}]}'

# 7. Свои заказы и конкретный заказ
curl -H "Authorization: Bearer $TOKEN" localhost:8080/orders/my
curl -H "Authorization: Bearer $TOKEN" localhost:8080/orders/1

# 8. Профиль текущего пользователя
curl -H "Authorization: Bearer $TOKEN" localhost:8080/users/me
```

Письма: http://localhost:8025 (MailPit UI). RabbitMQ: http://localhost:15672 (pet / pet).

## Структура проекта

```
cmd/api/             # HTTP-сервер: миграции, bootstrap админа, роутер (точка входа 1)
cmd/notifier/        # consumer писем: RabbitMQ → SMTP (точка входа 2)
internal/
  api/               # HTTP-слой: маршруты, хендлеры, middleware-сборка; только транспорт
  auth/              # JWT (HS256) и chi-middleware: AuthRequired, AdminOnly
  service/           # бизнес-логика: пользователя, заказы, каталог; интерфейсы консумента
  storage/postgres/  # SQL-репозитории users/orders + мигратор
  storage/mongo/     # репозиторий products
  broker/            # RabbitMQ: топология, publisher, consumer с DLX
  notifier/          # разбор событий → письма по SMTP
  domain/            # модели и контракт событий; не зависит от БД, HTTP и брокера
  config/            # конфиг из окружения (.env) с дефолтами
docs/                # architecture.md и ADR
migrations/          # SQL-миграции, применяются автоматически при старте API
```

Слои зависят только «вниз»: `api → service → storage`, `domain` — самый нижний уровень.
Репозитории прячут SQL и запросы к Mongo, сервисы — бизнес-логику, хендлеры — коды ответов.
Интерфейсы репозиториев объявлены на стороне консумента (в service), что позволяет
тестировать сервисы фейками без БД — см. [ADR-004](docs/adr/004-interfejsy-konsumenta.md).

## Архитектурные решения

- [ADR-001: две БД — Postgres и MongoDB](docs/adr/001-dve-bd.md) — что и почему где хранится.
- [ADR-002: RabbitMQ для нотификаций](docs/adr/002-rabbitmq.md) — события вместо HTTP-вызовов, DLX.
- [ADR-003: JWT HS256](docs/adr/003-jwt-hs256.md) — stateless-токены, роли в claims.
- [ADR-004: интерфейсы консумента](docs/adr/004-interfejsy-konsumenta.md) — где объявляются интерфейсы репозиториев и зачем.
- [ADR-005: 404 вместо 403 на чужой заказ](docs/adr/005-404-vs-403.md) — не раскрываем существование заказов.

Подробности слоёв, потоков и ошибок — в [docs/architecture.md](docs/architecture.md).

## Дорожная карта

- Vue-витрина каталога и корзины.
- Админ-панель (сейчас администрирование каталога — через API).
- S3 для изображений товаров (presigned URLs).
- Транзакционный outbox: гарантированная публикация событий (сейчас сбой публикации
  после записи в БД логируется — событие теряется).
- Интеграционные тесты на testcontainers (Postgres, Mongo, RabbitMQ).
- CHECK-констрейнт на `users.role` на уровне БД.
