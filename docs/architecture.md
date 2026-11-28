# Архитектура

Обзор слоёв, основных потоков и правил обработки ошибок. Краткая версия для быстрого
старта — в [README](../README.md); обоснования решений — в [docs/adr](adr/).

## Слои

Зависимости направлены строго «вниз»:

```
api (HTTP, chi)  →  service (бизнес-логика)  →  storage (Postgres, MongoDB)
  │                    │
  │                    ├─→ auth (JWT: TokenManager в UserService)
  │                    └─→ EventPublisher — интерфейс-порт, объявлен в пакете service;
  │                          реализацию (broker.Publisher → RabbitMQ) внедряет main,
  │                          сам сервис о broker не знает
  └─→ auth (chi-middleware: AuthRequired, AdminOnly)
domain — модели и контракт событий, от него зависят все, он не зависит ни от кого
```

- **api** — маршрутизация и хендлеры: разбирают запрос, вызывают один метод сервиса,
  маппят результат и ошибки в HTTP-коды. Бизнес-правил в хендлерах нет.
- **service** — бизнес-логика: валидация, инварианты, транзакционность сценария заказа,
  публикация событий. Зависимости сервисов — интерфейсы консумента
  ([ADR-004](adr/004-interfejsy-konsumenta.md)), поэтому сервисы тестируются фейками
  без БД и брокера.
- **storage** — репозитории: весь SQL и все запросы к Mongo внутри; наружу — доменные
  модели и sentinel-ошибки. Схема Postgres применяется мигратором при старте API.
- **auth** — выпуск/проверка JWT и chi-middleware аутентификации; используется слоями api и service.
- **broker / notifier** — broker: реализация публикации (`Publisher`) и потребление
  сообщений; в сервисы внедряется в `main` через порт `EventPublisher`, сам пакет
  service broker не импортирует. notifier — отдельный процесс
  (`cmd/notifier`), масштабируется независимо от API.

## Поток оформления заказа

```mermaid
sequenceDiagram
    autonumber
    actor C as Клиент
    participant A as API (Go)
    participant PG as Postgres
    participant MG as MongoDB
    participant MQ as RabbitMQ
    participant N as notifier (Go)
    participant MP as MailPit

    C->>A: POST /orders, Authorization: Bearer JWT, items[]
    A->>A: AuthRequired: Verify(JWT), userID → контекст
    A->>A: Place(userID, items): валидация позиций
    A->>PG: users.GetByID(userID)
    PG-->>A: пользователь (email нужен для письма)
    loop по каждой позиции
        A->>MG: products.Get(productID)
        MG-->>A: имя и цена на момент покупки
    end
    A->>PG: BEGIN → INSERT orders → INSERT order_items → COMMIT
    A->>MQ: publish order.created (persistent, exchange "events")
    A-->>C: 201 Created (заказ со снапшотом цен)
    MQ->>N: доставка из очереди notify.email
    N->>MP: письмо «Ваш заказ принят» на email пользователя
```

Правила устойчивости потока:

- Сбой публикации события после записи заказа в БД не откатывает заказ: в лог пишется
  warning, запрос завершается 201. Гарантированная доставка — транзакционный outbox,
  вынесен в дорожную карту ([ADR-002](adr/002-rabbitmq.md)).
- Сбой обработки сообщения notifier'ом: первая попытка — `nack` с requeue, повторная —
  `nack` без requeue → DLX. См. [ADR-002](adr/002-rabbitmq.md).

## Аутентификация и роли

```mermaid
flowchart TD
    REG["POST /users/register"] --> BC["bcrypt.GenerateFromPassword (DefaultCost)"]
    BC --> CR["users.Create: email, name, password_hash, role=user"]
    LGN["POST /users/login"] --> GBE["users.GetByEmail"]
    GBE -->|"не найден"| DUM["bcrypt.CompareHashAndPassword с dummyHash — выравнивание времени ответа"]
    GBE -->|"найден"| CMP["bcrypt.CompareHashAndPassword с password_hash"]
    CMP -->|"не совпал"| E401["401 invalid credentials"]
    DUM --> E401
    CMP -->|"совпал"| SIGN["TokenManager.Sign: HS256, claims sub/role/iat/exp, TTL 24 ч"]
    SIGN --> TOK["JWT клиенту: {token, user}"]
    TOK --> AR["AuthRequired: Verify; ошибка → 401 + WWW-Authenticate: Bearer"]
    AR --> CTX["userID и role в контексте запроса (приватные ключи)"]
    CTX --> AO["AdminOnly (ставится после AuthRequired): role == admin?"]
    AO -->|"нет"| F403["403 forbidden"]
    AO -->|"да"| ADM["POST/PUT/DELETE /products"]
    CTX --> OWN["GET /orders/{id}: чужой заказ → 404 (ADR-005)"]
```

- Пароли хранятся только как bcrypt-хеши (`json:"-"` в доменной модели — хеш наружу
  не сериализуется никогда).
- Ответ логина не раскрывает, существует ли email: «нет пользователя» и «неверный
  пароль» дают один и тот же 401 `invalid credentials`, время ответа выровнено
  фиктивным сравнением bcrypt.
- Роль читается из токена: смена роли в БД вступает в силу после истечения TTL
  уже выданных токенов ([ADR-003](adr/003-jwt-hs256.md)).

## Топология RabbitMQ

Издатель — API, потребитель — notifier. Топология объявляется идемпотентно при
подключении (`broker.Connect`). Схема потока сообщений:

```
API ──publish(routing key)──> [exchange "events", topic]
                                  │ bind: order.created, user.registered
                                  ▼
                       [queue "notify.email"] ────доставка────> notifier ──письмо──> SMTP (MailPit)
                       ▲                                 │
                       │ nack, requeue=true              │ nack, requeue=false
                       │ (первый отказ: сообщение        │ (отказ на повторной доставке)
                       │  возвращается в очередь)        ▼
                                              [exchange "events.dlx", topic]
                                                         │ bind: "#"
                                                         ▼
                                              [queue "notify.email.dead"] — ручной разбор
```

Путь «отравленного» сообщения однозначен: `notify.email → nack(requeue=false) → events.dlx → notify.email.dead`; прямой связи между `events` и `notify.email.dead` нет.

- Exchange `events` — topic: routing keys `order.created`, `user.registered`; очередь
  `notify.email` подписана на оба ключа, новые события добавляются привязкой по маске.
- Очередь `notify.email` объявлена с `x-dead-letter-exchange=events.dlx`: отклонённое
  с `requeue=false` сообщение переезжает в DLX и попадает в `notify.email.dead` для
  ручного разбора.
- Очереди durable, сообщения `DeliveryMode=persistent` — переживают перезапуск брокера.
- `autoAck=false`: при падении notifier'а недоставленное сообщение остаётся в очереди.
- Обработка ограничена таймаутом 10 с: зависший handler не держит сообщение вечно.

## Схема данных

Postgres (`migrations/001_init.sql`, `002_user_auth.sql`):

```sql
users                                 orders                        order_items
  id            BIGSERIAL PK            id          BIGSERIAL PK      id          BIGSERIAL PK
  email         TEXT UNIQUE NOT NULL    user_id     BIGINT FK→users   order_id    BIGINT FK→orders CASCADE
  name          TEXT NOT NULL           status      TEXT DEFAULT 'new'
  password_hash TEXT NOT NULL           total_cents BIGINT NOT NULL   product_id  TEXT
  role          TEXT DEFAULT 'user'     created_at  TIMESTAMPTZ       name        TEXT   -- снапшот
  created_at    TIMESTAMPTZ             created_at  TIMESTAMPTZ       quantity    INT
                                                                        price_cents BIGINT -- снапшот
Индексы: idx_orders_user(user_id), idx_order_items_order(order_id)
```

- Заказ и позиции пишутся в одной транзакции; `total_cents` считается сервисом из цен
  каталога на момент покупки, не от клиента.
- Позиции хранят имя и цену на момент покупки: каталог в Mongo изменяем, заказ —
  исторический документ.
- Список заказов пользователя: `ORDER BY created_at DESC`; позиции всех заказов
  выбираются одним запросом `WHERE order_id = ANY($1)` — без N+1.

MongoDB, коллекция `products`:

```js
{
  _id: ObjectId,
  name: "Корм для кошек",
  category: "food",
  price_cents: 2590,      // int64, положительная
  stock: 100,
  attributes: {           // произвольный документ категории — миграций не требует
    weight_kg: 2,
    flavor: "salmon"
  },
  created_at: ISODate
}
```

`PUT /products/{id}` заменяет поля целиком (`$set` полного документа, включая
`attributes`), кроме `_id` и `created_at`; `MatchedCount == 0` → «не найден».

## Дизайн ошибок

Сервисы возвращают sentinel-ошибки, обёрнутые через `fmt.Errorf("...: %w", ...)`;
HTTP-слой разворачивает их через `errors.Is` в едином `respondErr`:

| Sentinel | HTTP | Тело ответа |
|---|---|---|
| `postgres.ErrNotFound`, `mongo.ErrNotFound` | 404 | `{"error":"not found"}` |
| `service.ErrValidation` | 400 | текст от сервиса (безопасен для клиента) |
| `postgres.ErrAlreadyExists` | 409 | `{"error":"already exists"}` |
| `service.ErrInvalidCredentials` | 401 | `{"error":"invalid credentials"}` |
| остальное | 500 | `{"error":"internal error"}` — детали (DSN, SQL) не выдаются, только в лог |

Специальные правила:

- **Неразличимость входа**: `ErrInvalidCredentials` — один сентинел для «нет такого
  email» и «неверный пароль», чтобы перебор не подтверждал существование адресов;
  время ответа обоих веток выровнено фиктивным сравнением bcrypt (`dummyHash`).
- **Владение заказом**: чужой заказ возвращает тот же 404, что и несуществующий
  ([ADR-005](adr/005-404-vs-403.md)), — перебор id не раскрывает чужие заказы.
- **Отказ аутентификации**: middleware отвечает 401 `unauthorized` с заголовком
  `WWW-Authenticate: Bearer` (RFC 6750); отсутствие роли админа — 403 `forbidden`.
