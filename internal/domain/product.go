package domain

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Product — товар каталога.
// Товар живёт в MongoDB, потому что у категорий разные наборы атрибутов:
// у ошейника — размер и цвет, у корма — вес и вкус. Attributes bson.M —
// вложенный документ произвольной формы, поэтому никакая миграция схемы
// не нужна при добавлении новой категории.
type Product struct {
	ID         bson.ObjectID `json:"id" bson:"_id"`
	Name       string        `json:"name" bson:"name"`
	Category   string        `json:"category" bson:"category"`
	PriceCents int64         `json:"price_cents" bson:"price_cents"`
	Stock      int           `json:"stock" bson:"stock"`
	// Attributes — произвольный набор свойств конкретной категории товара.
	Attributes bson.M    `json:"attributes" bson:"attributes"`
	CreatedAt  time.Time `json:"created_at" bson:"created_at"`
}
