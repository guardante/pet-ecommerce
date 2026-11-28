.PHONY: infra down api notifier build tidy swagger

SWAG ?= $(shell go env GOPATH)/bin/swag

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

## перегенерировать OpenAPI spec (internal/swagger) из аннотаций хендлеров
swagger:
	$(SWAG) init -g cmd/api/main.go -o internal/swagger
