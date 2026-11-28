package service

import (
	"context"
	"fmt"

	"pet-ecommerce/internal/domain"
)

// ProductRepository — интерфейс консумента, объявлен на стороне сервиса,
// а не провайдера (mongo.ProductRepo): тесты подменяют реализацию фейком
// без изменения mongo-кода. Имена Get/List выравнивают репозиторные GetByID/List.
type ProductRepository interface {
	Create(ctx context.Context, p domain.Product) (domain.Product, error)
	Get(ctx context.Context, id string) (domain.Product, error)
	List(ctx context.Context, category string) ([]domain.Product, error)
	Update(ctx context.Context, id string, p domain.Product) (domain.Product, error)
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

// validateProduct проверяет инварианты товара: правила едины для Create и Update,
// чтобы обновление не затирало документ данными, сломанными для расчёта заказов.
func validateProduct(p domain.Product) error {
	// Товар без названия или категории бесполезен для витрины,
	// а неположительная цена сломает расчёт заказов.
	if p.Name == "" {
		return fmt.Errorf("%w: name is required", ErrValidation)
	}
	if p.Category == "" {
		return fmt.Errorf("%w: category is required", ErrValidation)
	}
	if p.PriceCents <= 0 {
		return fmt.Errorf("%w: price must be positive", ErrValidation)
	}
	return nil
}

// Create проверяет входные данные и сохраняет новый товар в каталоге.
func (s *ProductService) Create(ctx context.Context, p domain.Product) (domain.Product, error) {
	if err := validateProduct(p); err != nil {
		return domain.Product{}, err
	}

	return s.repo.Create(ctx, p)
}

// Get возвращает товар по id. Обёртка над репозиторием; место для кэша,
// скидок или обогащения данных — в сервисном слое.
func (s *ProductService) Get(ctx context.Context, id string) (domain.Product, error) {
	return s.repo.Get(ctx, id)
}

// List возвращает товары категории (пустая категория — все товары).
// Обёртка оставлена намеренно: позже сюда лягут поиск и пагинация.
func (s *ProductService) List(ctx context.Context, category string) ([]domain.Product, error) {
	return s.repo.List(ctx, category)
}

// Delete удаляет товар из каталога. Тонкая обёртка: правила «что нельзя
// удалять» (например, товар в открытых заказах) появятся здесь.
func (s *ProductService) Delete(ctx context.Context, id string) error {
	return s.repo.Delete(ctx, id)
}

// Update заменяет товар целиком; невалидный документ отклоняется до mongo.
func (s *ProductService) Update(ctx context.Context, id string, p domain.Product) (domain.Product, error) {
	if err := validateProduct(p); err != nil {
		return domain.Product{}, err
	}
	return s.repo.Update(ctx, id, p)
}
