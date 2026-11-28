package mongo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"pet-ecommerce/internal/domain"
)

// ErrNotFound — «сентинельная» ошибка: вызывающий код сравнивает через errors.Is,
// чтобы не зависеть от деталей хранилища (mongo.ErrNoDocuments, невалидный hex и т.п.).
var ErrNotFound = errors.New("not found")

// ProductRepo — репозиторий товаров поверх коллекции "products".
type ProductRepo struct {
	coll *mongo.Collection
}

// NewProductRepo создаёт репозиторий в указанной базе данных.
func NewProductRepo(client *mongo.Client, dbName string) *ProductRepo {
	return &ProductRepo{
		coll: client.Database(dbName).Collection("products"),
	}
}

// Create сохраняет товар: генерирует _id и CreatedAt на стороне приложения,
// чтобы доменная модель всегда возвращалась с заполненными полями.
func (r *ProductRepo) Create(ctx context.Context, p domain.Product) (domain.Product, error) {
	// ID генерируем сами (а не ждём от сервера), чтобы сразу вернуть готовый Product
	p.ID = bson.NewObjectID()
	// Всегда UTC: единая временная зона избавляет от сюрпризов при сравнении дат
	p.CreatedAt = time.Now().UTC()

	if _, err := r.coll.InsertOne(ctx, p); err != nil {
		return domain.Product{}, fmt.Errorf("insert product: %w", err)
	}
	return p, nil
}

// GetByID возвращает товар по строковому hex-представлению ObjectID.
func (r *ProductRepo) GetByID(ctx context.Context, idHex string) (domain.Product, error) {
	id, err := bson.ObjectIDFromHex(idHex)
	if err != nil {
		// Невалидный hex трактуем как «не найден», а не как ошибку клиента:
		// так API может единообразно отвечать 404 на любые «плохие» id
		return domain.Product{}, ErrNotFound
	}

	var p domain.Product
	err = r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&p)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			// Нормализуем ошибку драйвера в доменную ErrNotFound
			return domain.Product{}, ErrNotFound
		}
		return domain.Product{}, fmt.Errorf("find product: %w", err)
	}
	return p, nil
}

// List возвращает товары; если category не пустая — фильтрует по ней.
func (r *ProductRepo) List(ctx context.Context, category string) ([]domain.Product, error) {
	filter := bson.M{}
	if category != "" {
		filter["category"] = category
	}

	cursor, err := r.coll.Find(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("find products: %w", err)
	}
	// Курсор держит открытый поток с сервером — обязательно закрываем
	defer cursor.Close(ctx)

	var out []domain.Product
	if err := cursor.All(ctx, &out); err != nil {
		return nil, fmt.Errorf("decode products: %w", err)
	}
	return out, nil
}

// Get — адаптер имени: интерфейс консумента service.ProductRepository
// объявляет Get, а историческое имя провайдера — GetByID (его использует
// OrderService). Делегирование выравнивает интерфейс без переименования.
func (r *ProductRepo) Get(ctx context.Context, idHex string) (domain.Product, error) {
	return r.GetByID(ctx, idHex)
}

// Delete удаляет товар по строковому hex-представлению ObjectID.
func (r *ProductRepo) Delete(ctx context.Context, idHex string) error {
	id, err := bson.ObjectIDFromHex(idHex)
	if err != nil {
		// Невалидный hex — до базы дело не дошло и не должно:
		// документа с таким id существовать не может, честно отвечаем 404.
		return ErrNotFound
	}

	res, err := r.coll.DeleteOne(ctx, bson.M{"_id": id})
	if err != nil {
		return fmt.Errorf("delete product: %w", err)
	}
	if res.DeletedCount == 0 {
		// Mongo не возвращает ошибку, когда ничего не удалено — проверяем счётчик:
		// иначе удаление несуществующего товара выглядело бы успехом (204).
		return ErrNotFound
	}
	return nil
}
