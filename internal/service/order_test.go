package service

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"pet-ecommerce/internal/domain"
	"pet-ecommerce/internal/storage/postgres"
)

// fakeOrderRepo — in-memory реализация OrderRepository для тестов.
// Ведёт себя как postgres.OrderRepo: Create генерирует ID и CreatedAt,
// «нет записи» — postgres.ErrNotFound (контракт объявлен в OrderRepository).
type fakeOrderRepo struct {
	// byID — заказы по id; order — порядок вставки для детерминированного ListByUser.
	byID   map[int64]domain.Order
	order  []int64
	nextID int64

	createCalls  int
	getByIDCalls int
	listCalls    int

	// lastUserID — аргумент последнего ListByUser (проверка проброса фильтра).
	lastUserID int64
}

// Проверка на этапе компиляции: фейк удовлетворяет интерфейсу консумента.
var _ OrderRepository = (*fakeOrderRepo)(nil)

func newFakeOrderRepo() *fakeOrderRepo {
	return &fakeOrderRepo{byID: make(map[int64]domain.Order)}
}

func (f *fakeOrderRepo) Create(_ context.Context, o domain.Order) (domain.Order, error) {
	f.createCalls++
	o.ID = f.nextID + 1
	f.nextID = o.ID
	o.CreatedAt = time.Now().UTC()

	f.byID[o.ID] = o
	f.order = append(f.order, o.ID)
	return o, nil
}

func (f *fakeOrderRepo) GetByID(_ context.Context, id int64) (domain.Order, error) {
	f.getByIDCalls++
	o, ok := f.byID[id]
	if !ok {
		// Контракт: нет записи — postgres.ErrNotFound.
		return domain.Order{}, postgres.ErrNotFound
	}
	return o, nil
}

func (f *fakeOrderRepo) ListByUser(_ context.Context, userID int64) ([]domain.Order, error) {
	f.listCalls++
	f.lastUserID = userID

	// Фильтрация по полю UserID, порядок вставки сохраняется.
	out := make([]domain.Order, 0, len(f.order))
	for _, id := range f.order {
		if o := f.byID[id]; o.UserID == userID {
			out = append(out, o)
		}
	}
	return out, nil
}

// newTestOrderService собирает сервис из всех фейков; возвращает их тестам
// для проверок счётчиков и того, что ушло в хранилище и брокер.
func newTestOrderService(t *testing.T) (*OrderService, *fakeOrderRepo, *fakeUserRepo, *fakeProductRepo, *fakePublisher) {
	t.Helper()
	orders := newFakeOrderRepo()
	users := newFakeUserRepo()
	products := newFakeProductRepo()
	pub := &fakePublisher{}
	return NewOrderService(orders, users, products, pub), orders, users, products, pub
}

// seedOrder сохраняет заказ в fake-репозиторий через Create (id генерируется
// там же) и возвращает сохранённое значение. Счётчик createCalls в Get-тестах
// не проверяется, поэтому поход через Create здесь безопасен.
func seedOrder(t *testing.T, repo *fakeOrderRepo, userID int64) domain.Order {
	t.Helper()

	o, err := repo.Create(context.Background(), domain.Order{
		UserID:     userID,
		Status:     "new",
		TotalCents: 1000,
		Items: []domain.OrderItem{
			{ProductID: "seed-item-1", Name: "Rubber bone", Quantity: 1, PriceCents: 1000},
		},
	})
	if err != nil {
		t.Fatalf("seed: repo.Create вернул ошибку: %v", err)
	}
	return o
}

func TestOrderService_Get(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name          string
		requesterID   int64
		requesterRole string
		wantFound     bool
	}{
		{
			name:          "owner gets own order",
			requesterID:   1,
			requesterRole: domain.RoleUser,
			wantFound:     true,
		},
		{
			name:          "foreign order is 404, not 403",
			requesterID:   2,
			requesterRole: domain.RoleUser,
			wantFound:     false,
		},
		{
			name:          "admin gets foreign order",
			requesterID:   2,
			requesterRole: domain.RoleAdmin,
			wantFound:     true,
		},
		{
			name:          "admin-like role is not admin",
			requesterID:   2,
			requesterRole: "administrator",
			wantFound:     false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc, orders, _, _, _ := newTestOrderService(t)
			owned := seedOrder(t, orders, 1) // заказ принадлежит пользователю 1

			got, err := svc.Get(ctx, owned.ID, tc.requesterID, tc.requesterRole)

			if tc.wantFound {
				if err != nil {
					t.Fatalf("Get() неожиданная ошибка: %v", err)
				}
				if !reflect.DeepEqual(got, owned) {
					t.Errorf("Get() = %+v, хочу ровно то, что вернул fake: %+v", got, owned)
				}
				return
			}

			// Identity-контракт 404: чужой заказ неотличим от несуществующего,
			// чтобы перебор id не раскрывал чужие заказы. Ошибка возвращается
			// как есть, без обёрток вида «find order».
			if !errors.Is(err, postgres.ErrNotFound) {
				t.Fatalf("Get() err = %v, хочу postgres.ErrNotFound (проверка через errors.Is)", err)
			}
			if err != postgres.ErrNotFound {
				t.Errorf("сервис обернул ErrNotFound (%v), контракт — вернуть как есть для неотличимости от 404", err)
			}
			if !reflect.DeepEqual(got, domain.Order{}) {
				t.Errorf("при ошибке Get() = %+v, хочу нулевой Order", got)
			}
		})
	}

	t.Run("unknown id is not found as is", func(t *testing.T) {
		svc, orders, _, _, _ := newTestOrderService(t)
		seedOrder(t, orders, 1) // в хранилище есть заказ, но не с этим id

		got, err := svc.Get(ctx, 999, 1, domain.RoleUser)

		if !errors.Is(err, postgres.ErrNotFound) {
			t.Fatalf("Get(unknown id) err = %v, хочу postgres.ErrNotFound (проверка через errors.Is)", err)
		}
		if err != postgres.ErrNotFound {
			t.Errorf("сервис обернул ErrNotFound (%v), контракт — проброс как есть", err)
		}
		if !reflect.DeepEqual(got, domain.Order{}) {
			t.Errorf("при ошибке Get() = %+v, хочу нулевой Order", got)
		}
		if orders.getByIDCalls != 1 {
			t.Errorf("repo.GetByID вызван %d раз, ожидался 1", orders.getByIDCalls)
		}
	})
}

func TestOrderService_Place_Validation(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name  string
		items []OrderInputItem
	}{
		{name: "no items", items: nil},
		{name: "empty items slice", items: []OrderInputItem{}},
		{name: "zero quantity", items: []OrderInputItem{{ProductID: "p1", Quantity: 0}}},
		{name: "negative quantity", items: []OrderInputItem{{ProductID: "p1", Quantity: -1}}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc, orders, _, _, pub := newTestOrderService(t)

			got, err := svc.Place(ctx, 1, tc.items)

			if !errors.Is(err, ErrValidation) {
				t.Fatalf("Place() err = %v, хочу обёртку ErrValidation (проверка через errors.Is)", err)
			}
			if !reflect.DeepEqual(got, domain.Order{}) {
				t.Errorf("при ошибке Place() = %+v, хочу нулевой Order", got)
			}
			if orders.createCalls != 0 {
				t.Errorf("repo.Create вызван %d раз, ожидалось 0: невалидный заказ не должен доходить до хранилища", orders.createCalls)
			}
			if len(pub.routingKeys) != 0 {
				t.Errorf("Publish вызван %d раз, ожидалось 0: невалидный заказ не публикует события", len(pub.routingKeys))
			}
		})
	}
}

func TestOrderService_Place_UnknownUser(t *testing.T) {
	svc, orders, users, _, _ := newTestOrderService(t)

	_, err := svc.Place(context.Background(), 999, []OrderInputItem{{ProductID: "p1", Quantity: 1}})

	// Ошибка хранилища пробрасывается с wrap «find user»: виден этап, на котором сорвался заказ.
	if !errors.Is(err, postgres.ErrNotFound) {
		t.Fatalf("Place() err = %v, хочу postgres.ErrNotFound внутри обёртки (проверка через errors.Is)", err)
	}
	if !strings.Contains(err.Error(), "find user") {
		t.Errorf("err = %v, хочу wrap «find user»", err)
	}
	if users.getByIDCalls != 1 {
		t.Errorf("repo.GetByID (users) вызван %d раз, ожидался 1", users.getByIDCalls)
	}
	if orders.createCalls != 0 {
		t.Errorf("repo.Create вызван %d раз, ожидалось 0: заказ без существующего пользователя не создаётся", orders.createCalls)
	}
}

func TestOrderService_Place_UnknownProduct(t *testing.T) {
	svc, orders, users, _, _ := newTestOrderService(t)
	maria := seedUser(t, users, "maria@example.com", "Maria", "correct-horse-1", domain.RoleUser)

	missing := bson.NewObjectID().Hex() // валидный hex, но товара в каталоге нет

	_, err := svc.Place(context.Background(), maria.ID, []OrderInputItem{{ProductID: missing, Quantity: 1}})

	if !errors.Is(err, errFakeNotFound) {
		t.Fatalf("Place() err = %v, хочу errFakeNotFound внутри обёртки (проверка через errors.Is)", err)
	}
	if !strings.Contains(err.Error(), "find product") {
		t.Errorf("err = %v, хочу wrap «find product»", err)
	}
	if orders.createCalls != 0 {
		t.Errorf("repo.Create вызван %d раз, ожидалось 0: заказ без всех товаров не создаётся", orders.createCalls)
	}
}

func TestOrderService_Place_HappyPath(t *testing.T) {
	ctx := context.Background()
	svc, orders, users, products, pub := newTestOrderService(t)

	maria := seedUser(t, users, "maria@example.com", "Maria", "correct-horse-1", domain.RoleUser)
	bone := seedProduct(t, ctx, products, "Rubber bone", "toys", 590)
	food := seedProduct(t, ctx, products, "Dry food", "food", 2490)

	got, err := svc.Place(ctx, maria.ID, []OrderInputItem{
		{ProductID: bone.ID.Hex(), Quantity: 2},
		{ProductID: food.ID.Hex(), Quantity: 1},
	})
	if err != nil {
		t.Fatalf("Place() неожиданная ошибка: %v", err)
	}

	if got.ID == 0 {
		t.Error("ID заказа не сгенерирован")
	}
	if got.UserID != maria.ID {
		t.Errorf("UserID = %d, хочу %d", got.UserID, maria.ID)
	}
	if got.Status != "new" {
		t.Errorf("Status = %q, хочу %q", got.Status, "new")
	}
	// Снапшот каталога на момент покупки: 590×2 + 2490 = 3670.
	if got.TotalCents != 3670 {
		t.Errorf("TotalCents = %d, хочу %d", got.TotalCents, 3670)
	}

	if len(got.Items) != 2 {
		t.Fatalf("Place() вернул %d позиций, хочу 2: %+v", len(got.Items), got.Items)
	}
	if got.Items[0].ProductID != bone.ID.Hex() || got.Items[0].Name != "Rubber bone" ||
		got.Items[0].Quantity != 2 || got.Items[0].PriceCents != 590 {
		t.Errorf("позиция 0 = %+v, хочу снапшот товара из каталога", got.Items[0])
	}
	if got.Items[1].ProductID != food.ID.Hex() || got.Items[1].Name != "Dry food" ||
		got.Items[1].Quantity != 1 || got.Items[1].PriceCents != 2490 {
		t.Errorf("позиция 1 = %+v, хочу снапшот товара из каталога", got.Items[1])
	}

	// Заказ сохранён в хранилище ровно в том виде, в каком возвращён.
	if orders.createCalls != 1 {
		t.Fatalf("repo.Create вызван %d раз, ожидался 1", orders.createCalls)
	}
	stored, ok := orders.byID[got.ID]
	if !ok {
		t.Fatalf("заказ %d не сохранён в репозитории", got.ID)
	}
	if !reflect.DeepEqual(stored, got) {
		t.Errorf("сохранённый заказ = %+v, а возвращён %+v", stored, got)
	}

	// Ровно одно событие order.created с данными для notifier'а.
	if len(pub.routingKeys) != 1 {
		t.Fatalf("Publish вызван %d раз, ожидался 1: %v", len(pub.routingKeys), pub.routingKeys)
	}
	if pub.routingKeys[0] != "order.created" {
		t.Errorf("routing key = %q, хочу %q", pub.routingKeys[0], "order.created")
	}
	event, ok := pub.events[0].(domain.Event)
	if !ok {
		t.Fatalf("аргумент Publish = %T, хочу domain.Event", pub.events[0])
	}
	if event.Kind != domain.EventOrderCreated {
		t.Errorf("Kind = %q, хочу %q", event.Kind, domain.EventOrderCreated)
	}
	if event.OccurredAt.IsZero() {
		t.Error("OccurredAt не заполнен")
	}
	payload, ok := event.Payload.(domain.OrderCreatedPayload)
	if !ok {
		t.Fatalf("Payload = %T, хочу domain.OrderCreatedPayload", event.Payload)
	}
	if payload.OrderID != got.ID {
		t.Errorf("payload.OrderID = %d, хочу %d", payload.OrderID, got.ID)
	}
	if payload.UserID != maria.ID {
		t.Errorf("payload.UserID = %d, хочу %d", payload.UserID, maria.ID)
	}
	if payload.UserEmail != "maria@example.com" {
		t.Errorf("payload.UserEmail = %q, хочу %q", payload.UserEmail, "maria@example.com")
	}
	if payload.TotalCents != 3670 {
		t.Errorf("payload.TotalCents = %d, хочу %d", payload.TotalCents, 3670)
	}
}

func TestOrderService_Place_PublishFailureDoesNotFailOrder(t *testing.T) {
	ctx := context.Background()
	svc, orders, users, products, pub := newTestOrderService(t)

	maria := seedUser(t, users, "maria@example.com", "Maria", "correct-horse-1", domain.RoleUser)
	food := seedProduct(t, ctx, products, "Dry food", "food", 2490)
	pub.failErr = errors.New("rabbitmq is down")

	got, err := svc.Place(ctx, maria.ID, []OrderInputItem{{ProductID: food.ID.Hex(), Quantity: 1}})

	// Заказ уже записан в хранилище: фейлить запрос из-за брокера нельзя,
	// сервис логирует warning и возвращает оформленный заказ.
	if err != nil {
		t.Fatalf("Place() err = %v, хочу nil: сбой публикации не должен фейлить заказ", err)
	}
	if got.ID == 0 {
		t.Error("ID оформленного заказа потерян при сбое публикации")
	}
	if orders.createCalls != 1 {
		t.Errorf("repo.Create вызван %d раз, ожидался 1", orders.createCalls)
	}
	// Попытка публикации была ровно одна: сбой не порождает повторов.
	if len(pub.routingKeys) != 1 {
		t.Errorf("Publish вызван %d раз, ожидался 1", len(pub.routingKeys))
	}
}

func TestOrderService_GetList(t *testing.T) {
	svc, orders, _, _, _ := newTestOrderService(t)
	first := seedOrder(t, orders, 1)
	second := seedOrder(t, orders, 1)
	foreign := seedOrder(t, orders, 2) // чужой заказ в список не попадает

	got, err := svc.GetList(context.Background(), 1)
	if err != nil {
		t.Fatalf("GetList() неожиданная ошибка: %v", err)
	}
	if orders.listCalls != 1 {
		t.Errorf("repo.ListByUser вызван %d раз, ожидался 1", orders.listCalls)
	}
	if orders.lastUserID != 1 {
		t.Errorf("в репозиторий передан userID %d, хочу 1", orders.lastUserID)
	}
	if len(got) != 2 {
		t.Fatalf("GetList() вернул %d заказов, хочу 2: %+v", len(got), got)
	}
	// Фейк сохраняет порядок вставки, поэтому сравнение по индексам.
	if got[0].ID != first.ID || got[1].ID != second.ID {
		t.Errorf("GetList() = [%d, %d], хочу заказы пользователя 1: [%d, %d]",
			got[0].ID, got[1].ID, first.ID, second.ID)
	}
	for _, o := range got {
		if o.ID == foreign.ID {
			t.Errorf("чужой заказ %d попал в список пользователя 1", foreign.ID)
		}
	}
}
