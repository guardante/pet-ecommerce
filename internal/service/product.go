package service

import (
	"context"
	"fmt"

	"pet-ecommerce/internal/domain"
)

// ProductRepository — интерфейс консумента: объявлен на стороне сервиса,
// а не провайдера (mongo.ProductRepo) — так тесты подменяют реализацию
// фейком без изменения mongo-кода. Имена методов Get/List отличаются
// от репозиторных (GetByID/List) — интерфейс их выравнивает.
type ProductRepository interface {
	Create(ctx context.Context, p domain.Product) (domain.Product, error)
	Get(ctx context.Context, id string) (domain.Product, error)
	List(ctx context.Context, category string) ([]domain.Product, error)
	Delete(ctx context.Context, id string) error
}

// ProductService — бизнес-логика каталога товаров (MongoDB).
type ProductService struct {
	repo ProductRepository
}

// NewProductService принимает репозиторий товаров.
func NewProductService(repo ProductRepository) *ProductService {
	return &ProductService{repo: repo}
}

// Create проверяет входные данные и сохраняет новый товар в каталоге.
func (s *ProductService) Create(ctx context.Context, p domain.Product) (domain.Product, error) {
	// Товар без названия или категории бесполезен для витрины,
	// а неположительная цена сломает расчёт заказов.
	if p.Name == "" {
		return domain.Product{}, fmt.Errorf("%w: name is required", ErrValidation)
	}
	if p.Category == "" {
		return domain.Product{}, fmt.Errorf("%w: category is required", ErrValidation)
	}
	if p.PriceCents <= 0 {
		return domain.Product{}, fmt.Errorf("%w: price must be positive", ErrValidation)
	}

	return s.repo.Create(ctx, p)
}

// Get возвращает товар по id. Сейчас это обёртка над репозиторием, но место
// для кэша, скидок или обогащения данных — именно здесь, в сервисном слое.
func (s *ProductService) Get(ctx context.Context, id string) (domain.Product, error) {
	return s.repo.Get(ctx, id)
}

// List возвращает товары категории (пустая категория — все товары).
// Обёртка оставлена намеренно: сюда же позже ляжет поиск и пагинация.
func (s *ProductService) List(ctx context.Context, category string) ([]domain.Product, error) {
	return s.repo.List(ctx, category)
}

// Delete удаляет товар из каталога. Тонкая обёртка: правила «что нельзя
// удалять» (например, товар в открытых заказах) появятся именно здесь.
func (s *ProductService) Delete(ctx context.Context, id string) error {
	return s.repo.Delete(ctx, id)
}
