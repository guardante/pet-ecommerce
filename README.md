# Pet e-commerce 🐾

Учебный проект на Go: модульный монолит с двумя базами данных, событийной
шиной на RabbitMQ и email-нотификациями.

```
                 ┌─────────────┐
   HTTP ────────▶│  API (Go)   │
                 └──┬────┬──┬──┘
     users / orders │    │  products (каталог)
                    ▼    │  ▼
               ┌─────────┐ ┌─────────┐
               │ Postgres│ │ MongoDB │
               └─────────┘ └─────────┘
                    │  publish: order.created, user.registered
                    ▼
               ┌──────────┐
               │ RabbitMQ │
               └────┬─────┘
                    │ consume: notify.email
                    ▼
             ┌──────────────┐    SMTP    ┌─────────┐
             │ notifier(Go) │ ─────────▶ │ MailPit │
             └──────────────┘            └─────────┘
```

## Почему две базы?

| Данные | База | Почему |
|---|---|---|
| Пользователи, заказы | **Postgres** | Транзакции, внешние ключи, уникальность email |
| Каталог товаров | **MongoDB** | У разных категорий разные атрибуты (у ошейника — размер/цвет, у корма — вес/вкус), гибкая схема |
| События | **RabbitMQ** | API и notifier не знают друг о друге, общаются через события |
| Письма (dev) | **MailPit** | Локальный SMTP с веб-интерфейсом; в проде заменяется на AWS SES |

Ключевая деталь: в позициях заказа хранится **снапшот** имени и цены товара
на момент покупки — товар в Mongo может измениться или исчезнуть, а заказ
остаётся неизменным.

## Структура

```
cmd/api/            # HTTP-сервер (точка входа 1)
cmd/notifier/       # consumer писем (точка входа 2)
internal/
  config/           # конфиг из .env с дефолтами
  domain/           # модели и контракт событий (не зависит от БД и HTTP)
  storage/postgres/ # репозитории users/orders + мигратор
  storage/mongo/    # репозиторий products
  broker/           # RabbitMQ: топология, publisher, consumer (с DLX)
  service/          # бизнес-логика: сводит две БД и публикует события
  api/              # HTTP-хендлеры на chi
  notifier/         # парсинг событий → письма через SMTP
migrations/         # SQL-миграции, применяются автоматически при старте API
```

Слои зависят только «вниз»: `api → service → storage/domain`. Репозитории
прячут весь SQL, сервисы — бизнес-логику, хендлеры — только HTTP.

## Быстрый старт

```bash
# 1. Инфраструктура: postgres, mongo, rabbitmq, mailpit
make infra

# 2. API-сервер (терминал 1) — сам применит миграции
make api

# 3. Consumer нотификаций (терминал 2)
make notifier
```

Запускать из корня проекта (мигратор ищет папку `migrations/` относительно
текущей директории). Конфиг: скопируй `.env.example` в `.env` или положись
на дефолты.

## Сценарий

```bash
# 1. Зарегистрировать пользователя → придёт welcome-письмо
curl -X POST localhost:8080/users \
  -d '{"email":"anna@example.com","name":"Anna"}'

# 2. Добавить товары (атрибуты произвольные — сила Mongo)
curl -X POST localhost:8080/products \
  -d '{"name":"Ошейник кожаный","category":"collars","price_cents":1290,"stock":10,"attributes":{"color":"brown","size":"L"}}'

curl -X POST localhost:8080/products \
  -d '{"name":"Корм для кошек","category":"food","price_cents":2590,"stock":100,"attributes":{"weight_kg":2,"flavor":"salmon"}}'

# 3. Посмотреть каталог
curl localhost:8080/products?category=food

# 4. Создать заказ (product_id — из ответа шага 2) → придёт письмо о заказе
curl -X POST localhost:8080/orders \
  -d '{"user_email":"anna@example.com","items":[{"product_id":"<id>","quantity":2}]}'

# 5. Заказ можно посмотреть
curl localhost:8080/orders/1
```

Письма: http://localhost:8025 (MailPit UI)
RabbitMQ: http://localhost:15672 (pet / pet)

## Как устроены события

API публикует события в topic-exchange `events` с routing key
(`order.created`, `user.registered`). Очередь `notify.email` забирает их в
notifier. Если notifier не смог обработать сообщение:

- первая попытка — `nack` с requeue (сообщение вернётся в очередь);
- повторная неудача — `nack` без requeue → dead-letter exchange → очередь
  `notify.email.dead` (можно разобрать потом вручную).

Очереди durable, сообщения persistent — переживают перезапуск RabbitMQ.
`autoAck=false` — при падении notifier'а недоставленные письма не теряются.

## Что попробовать дальше

- S3: хранить картинки товаров, отдавать через presigned URLs
- Транзакционный outbox: гарантированная публикация событий (сейчас при
  сбое публикации после записи в БД событие теряется — это видно в коде)
- Тесты: unit на сервисы (репозитории замокать) + testcontainers
- Dockerfile и деплой на ECS/EC2
