.PHONY: infra down api notifier build tidy

## поднять всю инфраструктуру (postgres, mongo, rabbitmq, mailpit)
infra:
	docker compose up -d

## остановить инфраструктуру
down:
	docker compose down

## запустить API-сервер (терминал 1)
api:
	go run ./cmd/api

## запустить consumer нотификаций (терминал 2)
notifier:
	go run ./cmd/notifier

build:
	go build ./...

tidy:
	go mod tidy
