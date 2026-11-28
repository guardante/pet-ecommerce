package service

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"pet-ecommerce/internal/domain"
)

// errFakeNotFound — сентинельная ошибка фейка, аналог mongo.ErrNotFound:
// в пакете service своего ErrNotFound нет, контракт сервиса — пробрасывать
// ошибку репозитория как есть, не оборачивая.
var errFakeNotFound = errors.New("fake product repo: not found")

// fakeProductRepo — in-memory реализация ProductRepository для тестов.
// Ведёт себя как mongo.ProductRepo: Create генерирует ID и CreatedAt,
// List фильтрует по полю Category, невалидный или неизвестный id — errFakeNotFound.
type fakeProductRepo struct {
	// items — товары по hex ObjectID; order — порядок вставки для детерминированного List.
	items map[string]domain.Product
	order []string

	createCalls int
	getCalls    int
	listCalls   int
	updateCalls int
	deleteCalls int

	// lastCategory — аргумент последнего List (проверка проброса фильтра).
	lastCategory string
}

// Проверка на этапе компиляции: фейк удовлетворяет интерфейсу консумента.
var _ ProductRepository = (*fakeProductRepo)(nil)

func newFakeProductRepo() *fakeProductRepo {
	return &fakeProductRepo{items: make(map[string]domain.Product)}
}

func (f *fakeProductRepo) Create(_ context.Context, p domain.Product) (domain.Product, error) {
	f.createCalls++
	p.ID = bson.NewObjectID()
	p.CreatedAt = time.Now().UTC()

	key := p.ID.Hex()
	f.items[key] = p
	f.order = append(f.order, key)
	return p, nil
}

func (f *fakeProductRepo) Get(_ context.Context, id string) (domain.Product, error) {
	f.getCalls++
	if _, err := bson.ObjectIDFromHex(id); err != nil {
		// Невалидный hex — «не найден», как и в mongo-репозитории.
		return domain.Product{}, errFakeNotFound
	}
	p, ok := f.items[id]
	if !ok {
		return domain.Product{}, errFakeNotFound
	}
	return p, nil
}

func (f *fakeProductRepo) List(_ context.Context, category string) ([]domain.Product, error) {
	f.listCalls++
	f.lastCategory = category

	// Фильтрация по полю Category — как filter["category"] в mongo.
	out := make([]domain.Product, 0, len(f.order))
	for _, key := range f.order {
		if category == "" || f.items[key].Category == category {
			out = append(out, f.items[key])
		}
	}
	return out, nil
}

func (f *fakeProductRepo) Update(_ context.Context, id string, p domain.Product) (domain.Product, error) {
	f.updateCalls++
	if _, err := bson.ObjectIDFromHex(id); err != nil {
		return domain.Product{}, errFakeNotFound
	}
	stored, ok := f.items[id]
	if !ok {
		return domain.Product{}, errFakeNotFound
	}
	// Как в mongo.ProductRepo: поля и attributes заменяются, _id и CreatedAt сохраняются.
	stored.Name = p.Name
	stored.Category = p.Category
	stored.PriceCents = p.PriceCents
	stored.Stock = p.Stock
	stored.Attributes = p.Attributes
	f.items[id] = stored
	return stored, nil
}

func (f *fakeProductRepo) Delete(_ context.Context, id string) error {
	f.deleteCalls++
	if _, err := bson.ObjectIDFromHex(id); err != nil {
		return errFakeNotFound
	}
	if _, ok := f.items[id]; !ok {
		return errFakeNotFound
	}
	delete(f.items, id)
	for i, key := range f.order {
		if key == id {
			f.order = append(f.order[:i], f.order[i+1:]...)
			break
		}
	}
	return nil
}

// seedProduct кладёт товар в фейк напрямую (минуя сервис) и возвращает сохранённое
// значение — с уже сгенерированными ID и CreatedAt. Нужен для Get/List/Delete.
func seedProduct(t *testing.T, ctx context.Context, repo *fakeProductRepo, name, category string, priceCents int64) domain.Product {
	t.Helper()

	p, err := repo.Create(ctx, domain.Product{
		Name:       name,
		Category:   category,
		PriceCents: priceCents,
		Stock:      5,
		Attributes: bson.M{"size": "L"},
	})
	if err != nil {
		t.Fatalf("seed: repo.Create вернул ошибку: %v", err)
	}
	return p
}

// assertNotFoundAsIs проверяет контракт «NotFound не оборачивается»: ошибка
// распознаётся через errors.Is и совпадает с сентинелом по значению.
func assertNotFoundAsIs(t *testing.T, err error, op string) {
	t.Helper()

	if !errors.Is(err, errFakeNotFound) {
		t.Fatalf("%s: err = %v, хочу errFakeNotFound (проверка через errors.Is)", op, err)
	}
	if err != errFakeNotFound {
		t.Errorf("%s: сервис обернул ошибку репозитория (%v), контракт — проброс NotFound как есть", op, err)
	}
}

func TestProductService_Create(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name           string
		in             domain.Product
		wantValidation bool
	}{
		{
			name:           "empty name",
			in:             domain.Product{Name: "", Category: "toys", PriceCents: 990},
			wantValidation: true,
		},
		{
			name:           "empty category",
			in:             domain.Product{Name: "Leather leash", Category: "", PriceCents: 990},
			wantValidation: true,
		},
		{
			name:           "zero price",
			in:             domain.Product{Name: "Leather leash", Category: "toys", PriceCents: 0},
			wantValidation: true,
		},
		{
			name:           "negative price",
			in:             domain.Product{Name: "Leather leash", Category: "toys", PriceCents: -1},
			wantValidation: true,
		},
		{
			name: "valid product",
			in: domain.Product{
				Name:       "Leather leash",
				Category:   "toys",
				PriceCents: 1290,
				Stock:      7,
				Attributes: bson.M{"length_cm": 120},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := newFakeProductRepo()
			svc := NewProductService(repo)

			got, err := svc.Create(ctx, tc.in)

			if tc.wantValidation {
				if !errors.Is(err, ErrValidation) {
					t.Fatalf("Create() err = %v, хочу обёртку ErrValidation (проверка через errors.Is)", err)
				}
				if repo.createCalls != 0 {
					t.Errorf("repo.Create вызван %d раз, ожидалось 0: невалидный товар не должен доходить до хранилища", repo.createCalls)
				}
				return
			}

			if err != nil {
				t.Fatalf("Create() неожиданная ошибка: %v", err)
			}
			if repo.createCalls != 1 {
				t.Fatalf("repo.Create вызван %d раз, ожидался 1", repo.createCalls)
			}
			if got.ID == (bson.ObjectID{}) {
				t.Error("ID не сгенерирован")
			}
			if got.CreatedAt.IsZero() {
				t.Error("CreatedAt не заполнен")
			}
			stored, ok := repo.items[got.ID.Hex()]
			if !ok {
				t.Fatalf("товар не сохранён в репозитории под id %s", got.ID.Hex())
			}
			if !reflect.DeepEqual(stored, got) {
				t.Errorf("сохранённый товар = %+v, а возвращён %+v", stored, got)
			}
			// Сервис не искажает поля при передаче в репозиторий.
			if got.Name != tc.in.Name {
				t.Errorf("Name = %q, хочу %q", got.Name, tc.in.Name)
			}
			if got.Category != tc.in.Category {
				t.Errorf("Category = %q, хочу %q", got.Category, tc.in.Category)
			}
			if got.PriceCents != tc.in.PriceCents {
				t.Errorf("PriceCents = %d, хочу %d", got.PriceCents, tc.in.PriceCents)
			}
			if got.Stock != tc.in.Stock {
				t.Errorf("Stock = %d, хочу %d", got.Stock, tc.in.Stock)
			}
			if !reflect.DeepEqual(got.Attributes, tc.in.Attributes) {
				t.Errorf("Attributes = %v, хочу %v", got.Attributes, tc.in.Attributes)
			}
		})
	}
}

func TestProductService_Get(t *testing.T) {
	ctx := context.Background()

	t.Run("found returns exactly what fake gave", func(t *testing.T) {
		repo := newFakeProductRepo()
		svc := NewProductService(repo)
		seeded := seedProduct(t, ctx, repo, "Rubber bone", "toys", 590)

		got, err := svc.Get(ctx, seeded.ID.Hex())
		if err != nil {
			t.Fatalf("Get() неожиданная ошибка: %v", err)
		}
		if repo.getCalls != 1 {
			t.Errorf("repo.Get вызван %d раз, ожидался 1", repo.getCalls)
		}
		if !reflect.DeepEqual(got, seeded) {
			t.Errorf("Get() = %+v, хочу ровно то, что вернул fake: %+v", got, seeded)
		}
	})

	t.Run("unknown id passes fake error as is", func(t *testing.T) {
		repo := newFakeProductRepo()
		svc := NewProductService(repo)
		unknown := bson.NewObjectID().Hex()

		got, err := svc.Get(ctx, unknown)
		assertNotFoundAsIs(t, err, "Get(unknown id)")
		if !reflect.DeepEqual(got, domain.Product{}) {
			t.Errorf("при ошибке Get() = %+v, хочу нулевой Product", got)
		}
	})

	t.Run("invalid hex id is not found", func(t *testing.T) {
		repo := newFakeProductRepo()
		svc := NewProductService(repo)

		_, err := svc.Get(ctx, "not-a-hex")
		assertNotFoundAsIs(t, err, "Get(invalid hex)")
	})
}

func TestProductService_List(t *testing.T) {
	ctx := context.Background()

	seed := []domain.Product{
		{Name: "Rubber bone", Category: "toys", PriceCents: 590},
		{Name: "Dry food", Category: "food", PriceCents: 2490},
		{Name: "Leather leash", Category: "toys", PriceCents: 1290},
	}

	tests := []struct {
		name      string
		category  string
		wantNames []string
	}{
		{
			name:      "no category returns all",
			category:  "",
			wantNames: []string{"Rubber bone", "Dry food", "Leather leash"},
		},
		{
			name:      "category filters",
			category:  "toys",
			wantNames: []string{"Rubber bone", "Leather leash"},
		},
		{
			name:      "unknown category returns empty",
			category:  "clothes",
			wantNames: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := newFakeProductRepo()
			svc := NewProductService(repo)
			for _, p := range seed {
				seedProduct(t, ctx, repo, p.Name, p.Category, p.PriceCents)
			}

			got, err := svc.List(ctx, tc.category)
			if err != nil {
				t.Fatalf("List() неожиданная ошибка: %v", err)
			}
			if repo.listCalls != 1 {
				t.Fatalf("repo.List вызван %d раз, ожидался 1", repo.listCalls)
			}
			if repo.lastCategory != tc.category {
				t.Errorf("в репозиторий передана категория %q, хочу %q", repo.lastCategory, tc.category)
			}
			// Фейк сохраняет порядок вставки, поэтому имена сравниваются по индексам.
			if len(got) != len(tc.wantNames) {
				t.Fatalf("List() вернул %d товаров, хочу %d: %+v", len(got), len(tc.wantNames), got)
			}
			for i, want := range tc.wantNames {
				if got[i].Name != want {
					t.Errorf("got[%d].Name = %q, хочу %q", i, got[i].Name, want)
				}
			}
		})
	}
}

func TestProductService_Delete(t *testing.T) {
	ctx := context.Background()

	t.Run("existing id returns nil and removes product", func(t *testing.T) {
		repo := newFakeProductRepo()
		svc := NewProductService(repo)
		seeded := seedProduct(t, ctx, repo, "Rubber bone", "toys", 590)

		if err := svc.Delete(ctx, seeded.ID.Hex()); err != nil {
			t.Fatalf("Delete() неожиданная ошибка: %v", err)
		}
		if repo.deleteCalls != 1 {
			t.Errorf("repo.Delete вызван %d раз, ожидался 1", repo.deleteCalls)
		}
		if _, ok := repo.items[seeded.ID.Hex()]; ok {
			t.Errorf("товар %s остался в репозитории после Delete", seeded.ID.Hex())
		}
	})

	t.Run("unknown id returns fake error as is", func(t *testing.T) {
		repo := newFakeProductRepo()
		svc := NewProductService(repo)
		unknown := bson.NewObjectID().Hex()

		err := svc.Delete(ctx, unknown)
		assertNotFoundAsIs(t, err, "Delete(unknown id)")
		if repo.deleteCalls != 1 {
			t.Errorf("repo.Delete вызван %d раз, ожидался 1: решение о NotFound принимает репозиторий", repo.deleteCalls)
		}
	})

	t.Run("invalid hex id is not found", func(t *testing.T) {
		repo := newFakeProductRepo()
		svc := NewProductService(repo)

		err := svc.Delete(ctx, "not-a-hex")
		assertNotFoundAsIs(t, err, "Delete(invalid hex)")
	})
}

func TestProductService_Update(t *testing.T) {
	ctx := context.Background()

	// Правила валидации едины для Create и Update (validateProduct):
	// невалидный документ отклоняется до mongo и до репозитория не доходит.
	tests := []struct {
		name           string
		in             domain.Product
		wantValidation bool
	}{
		{
			name:           "empty name",
			in:             domain.Product{Name: "", Category: "toys", PriceCents: 990},
			wantValidation: true,
		},
		{
			name:           "empty category",
			in:             domain.Product{Name: "Rubber bone", Category: "", PriceCents: 990},
			wantValidation: true,
		},
		{
			name:           "zero price",
			in:             domain.Product{Name: "Rubber bone", Category: "toys", PriceCents: 0},
			wantValidation: true,
		},
		{
			name:           "negative price",
			in:             domain.Product{Name: "Rubber bone", Category: "toys", PriceCents: -1},
			wantValidation: true,
		},
		{
			name: "valid product",
			in: domain.Product{
				Name:       "Rubber bone XL",
				Category:   "toys",
				PriceCents: 1490,
				Stock:      3,
				Attributes: bson.M{"size": "XL"},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := newFakeProductRepo()
			svc := NewProductService(repo)
			seeded := seedProduct(t, ctx, repo, "Rubber bone", "toys", 590)

			got, err := svc.Update(ctx, seeded.ID.Hex(), tc.in)

			if tc.wantValidation {
				if !errors.Is(err, ErrValidation) {
					t.Fatalf("Update() err = %v, хочу обёртку ErrValidation (проверка через errors.Is)", err)
				}
				if repo.updateCalls != 0 {
					t.Errorf("repo.Update вызван %d раз, ожидалось 0: невалидный товар не должен доходить до хранилища", repo.updateCalls)
				}
				// Отклонённый Update не должен испортить существующий документ.
				if stored := repo.items[seeded.ID.Hex()]; !reflect.DeepEqual(stored, seeded) {
					t.Errorf("невалидный Update испортил документ: было %+v, стало %+v", seeded, stored)
				}
				return
			}

			if err != nil {
				t.Fatalf("Update() неожиданная ошибка: %v", err)
			}
			if repo.updateCalls != 1 {
				t.Fatalf("repo.Update вызван %d раз, ожидался 1", repo.updateCalls)
			}
			if got.ID != seeded.ID {
				t.Errorf("ID = %v, хочу прежний %v: Update не порождает новый документ", got.ID, seeded.ID)
			}
			if !got.CreatedAt.Equal(seeded.CreatedAt) {
				t.Errorf("CreatedAt = %v, хочу прежний %v: Update не трогает время создания", got.CreatedAt, seeded.CreatedAt)
			}
			if got.Name != tc.in.Name || got.Category != tc.in.Category ||
				got.PriceCents != tc.in.PriceCents || got.Stock != tc.in.Stock {
				t.Errorf("Update() = %+v, хочу обновлённые поля из %+v", got, tc.in)
			}
			if !reflect.DeepEqual(got.Attributes, tc.in.Attributes) {
				t.Errorf("Attributes = %v, хочу %v", got.Attributes, tc.in.Attributes)
			}
			stored, ok := repo.items[seeded.ID.Hex()]
			if !ok {
				t.Fatalf("товар %s пропал из репозитория после Update", seeded.ID.Hex())
			}
			if !reflect.DeepEqual(stored, got) {
				t.Errorf("сохранённый товар = %+v, а возвращён %+v", stored, got)
			}
		})
	}
}

func TestProductService_Update_Errors(t *testing.T) {
	ctx := context.Background()

	t.Run("unknown id is not found as is", func(t *testing.T) {
		repo := newFakeProductRepo()
		svc := NewProductService(repo)
		unknown := bson.NewObjectID().Hex()

		_, err := svc.Update(ctx, unknown, domain.Product{Name: "Rubber bone", Category: "toys", PriceCents: 590})
		assertNotFoundAsIs(t, err, "Update(unknown id)")
	})

	t.Run("invalid hex id is not found", func(t *testing.T) {
		repo := newFakeProductRepo()
		svc := NewProductService(repo)

		_, err := svc.Update(ctx, "not-a-hex", domain.Product{Name: "Rubber bone", Category: "toys", PriceCents: 590})
		assertNotFoundAsIs(t, err, "Update(invalid hex)")
	})
}
