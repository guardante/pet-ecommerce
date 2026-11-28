package domain

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Product — товар каталога. Хранится в MongoDB: у категорий разные наборы
// атрибутов (у ошейника — размер и цвет, у корма — вес и вкус), Attributes bson.M —
// вложенный документ произвольной формы, миграция схемы при новой категории не нужна.
//
// Теги swaggertype подменяют тип для генератора OpenAPI: bson.ObjectID
// сериализуется hex-строкой, bson.M не резолвится и описывается свободным
// объектом; описания самих полей оставлены нейтральными — они попадают
// в публичный spec.
type Product struct {
	// Шестнадцатеричный идентификатор товара.
	ID         bson.ObjectID `json:"id" bson:"_id" swaggertype:"string"`
	Name       string        `json:"name" bson:"name"`
	Category   string        `json:"category" bson:"category"`
	PriceCents int64         `json:"price_cents" bson:"price_cents"`
	Stock      int           `json:"stock" bson:"stock"`
	// Произвольные свойства категории товара.
	Attributes bson.M    `json:"attributes" bson:"attributes" swaggertype:"object"`
	CreatedAt  time.Time `json:"created_at" bson:"created_at"`
}
