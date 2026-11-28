package service

import (
	"context"
	"fmt"

	"pet-ecommerce/internal/domain"
	"pet-ecommerce/internal/storage/mongo"
)

// ProductService — бизнес-логика каталога товаров (MongoDB).
type ProductService struct {
	repo *mongo.ProductRepo
}

// NewProductService принимает репозиторий товаров.
func NewProductService(repo *mongo.ProductRepo) *ProductService {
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
	return s.repo.GetByID(ctx, id)
}

// List возвращает товары категории (пустая категория — все товары).
// Обёртка оставлена намеренно: сюда же позже ляжет поиск и пагинация.
func (s *ProductService) List(ctx context.Context, category string) ([]domain.Product, error) {
	return s.repo.List(ctx, category)
}
