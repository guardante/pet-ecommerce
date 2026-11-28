package service

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"pet-ecommerce/internal/auth"
	"pet-ecommerce/internal/domain"
	"pet-ecommerce/internal/storage/postgres"
)

// testSigningSecret — секрет подписи JWT для тестов UserService.
const testSigningSecret = "user-service-test-signing-secret"

// fakeUserRepo — in-memory реализация UserRepository для тестов.
// Ведёт себя как postgres.UserRepo: занятый email — postgres.ErrAlreadyExists,
// «нет записи» — postgres.ErrNotFound (контракт объявлен в UserRepository).
type fakeUserRepo struct {
	// users — пользователи по email (в нормализованном виде); id выдаются монотонно с 1.
	users  map[string]domain.User
	nextID int64

	createCalls     int
	getByEmailCalls int
	getByIDCalls    int

	// lastCreate* — аргументы последнего Create (проверка проброса полей).
	lastCreateEmail string
	lastCreateName  string
	lastCreateHash  string
	lastCreateRole  string
}

// Проверка на этапе компиляции: фейк удовлетворяет интерфейсу консумента.
var _ UserRepository = (*fakeUserRepo)(nil)

func newFakeUserRepo() *fakeUserRepo {
	return &fakeUserRepo{users: make(map[string]domain.User)}
}

func (f *fakeUserRepo) Create(_ context.Context, email, name, passwordHash, role string) (domain.User, error) {
	f.createCalls++
	f.lastCreateEmail = email
	f.lastCreateName = name
	f.lastCreateHash = passwordHash
	f.lastCreateRole = role

	if _, ok := f.users[email]; ok {
		// Контракт: занятый email — postgres.ErrAlreadyExists.
		return domain.User{}, postgres.ErrAlreadyExists
	}

	f.nextID++
	u := domain.User{
		ID:           f.nextID,
		Email:        email,
		Name:         name,
		Role:         role,
		PasswordHash: passwordHash,
		CreatedAt:    time.Now().UTC(),
	}
	f.users[email] = u
	return u, nil
}

func (f *fakeUserRepo) GetByEmail(_ context.Context, email string) (domain.User, error) {
	f.getByEmailCalls++
	u, ok := f.users[email]
	if !ok {
		// Контракт: нет записи — postgres.ErrNotFound.
		return domain.User{}, postgres.ErrNotFound
	}
	return u, nil
}

func (f *fakeUserRepo) GetByID(_ context.Context, id int64) (domain.User, error) {
	f.getByIDCalls++
	for _, u := range f.users {
		if u.ID == id {
			return u, nil
		}
	}
	return domain.User{}, postgres.ErrNotFound
}

// newTestUserService собирает сервис с fake-репозиторием, TokenManager
// и in-memory публикатором; все фейки возвращаются тестам для проверок.
// Публикация — интерфейс EventPublisher: покрыты Register happy path
// и путь сбоя публикации (сбой не фейлит регистрацию) — см. тесты ниже.
func newTestUserService(t *testing.T) (*UserService, *fakeUserRepo, *auth.TokenManager, *fakePublisher) {
	t.Helper()
	repo := newFakeUserRepo()
	pub := &fakePublisher{}
	tm := auth.NewTokenManager(testSigningSecret, time.Hour)
	return NewUserService(repo, tm, pub), repo, tm, pub
}

// fakePublisher — in-memory реализация EventPublisher: фиксирует каждую
// попытку публикации (routing key + событие как есть, без ремаршалинга)
// для проверок «что ушло в брокер». failErr имитирует недоступность RabbitMQ;
// вызов при этом всё равно записывается — тест видит и попытку, и её исход.
type fakePublisher struct {
	routingKeys []string
	events      []any

	failErr error
}

// Проверка на этапе компиляции: фейк удовлетворяет интерфейсу консумента.
var _ EventPublisher = (*fakePublisher)(nil)

func (f *fakePublisher) Publish(_ context.Context, routingKey string, event any) error {
	f.routingKeys = append(f.routingKeys, routingKey)
	f.events = append(f.events, event)
	return f.failErr
}

// seedUser вставляет пользователя напрямую в хранилище фейка, МИНУЯ
// repo.Create: тогда счётчик createCalls меряет только вызовы со стороны
// сервиса (seed его не двигает). Пароль хешируется тем же bcrypt, что
// и в production-коде Register.
func seedUser(t *testing.T, repo *fakeUserRepo, email, name, password, role string) domain.User {
	t.Helper()

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		t.Fatalf("seed: bcrypt вернул ошибку: %v", err)
	}
	repo.nextID++
	u := domain.User{
		ID:           repo.nextID,
		Email:        email,
		Name:         name,
		Role:         role,
		PasswordHash: string(hash),
		CreatedAt:    time.Now().UTC(),
	}
	repo.users[email] = u
	return u
}

// TestDummyHashIsValid — pin-тест пакетной константы dummyHash: она вбита
// литералом в user.go, и ручная правка могла бы молча испортить её, сломав
// выравнивание времени Login на неизвестном email при зелёных тестах.
// Пин: литерал парсится как валидный bcrypt, cost — DefaultCost, и хеш
// соответствует паролю, документированному в комментарии к константе.
// Любое изменение литерала завалит тест.
func TestDummyHashIsValid(t *testing.T) {
	if err := bcrypt.CompareHashAndPassword([]byte(dummyHash), []byte("timing-dummy-password")); err != nil {
		t.Fatalf("dummyHash не соответствует документированному паролю %q: %v — константа испорчена или комментарий о её происхождении лжив",
			"timing-dummy-password", err)
	}

	// Cost ровно DefaultCost: сравнение в ветке unknown email обязано стоить
	// столько же, сколько настоящая проверка пароля в ветке wrong password.
	cost, err := bcrypt.Cost([]byte(dummyHash))
	if err != nil {
		t.Fatalf("bcrypt.Cost(dummyHash) вернул ошибку: %v", err)
	}
	if cost != bcrypt.DefaultCost {
		t.Errorf("cost dummyHash = %d, хочу %d (DefaultCost): тайминг ветки unknown email разошёлся бы с веткой wrong password",
			cost, bcrypt.DefaultCost)
	}
}

func TestUserService_Login_UnknownEmail(t *testing.T) {
	svc, repo, _, _ := newTestUserService(t)
	// В хранилище есть пользователь, но не с этим email: путь GetByEmail → ErrNotFound.
	seedUser(t, repo, "maria@example.com", "Maria", "correct-horse-1", domain.RoleUser)

	user, token, err := svc.Login(context.Background(), "ghost@example.com", "correct-horse-1")

	// Контракт неразличимости: «нет email» обязан отвечать тем же сентинелом,
	// что и неверный пароль (ошибку проверяем через errors.Is в обоих кейсах).
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("Login() err = %v, хочу ErrInvalidCredentials (проверка через errors.Is)", err)
	}
	if !reflect.DeepEqual(user, domain.User{}) {
		t.Errorf("при ошибке Login() вернул пользователя %+v, хочу нулевой User", user)
	}
	if token != "" {
		t.Errorf("при ошибке Login() вернул токен %q, хочу пустую строку", token)
	}
	if repo.getByEmailCalls != 1 {
		t.Errorf("repo.GetByEmail вызван %d раз, ожидался 1", repo.getByEmailCalls)
	}
}

func TestUserService_Login_WrongPassword(t *testing.T) {
	svc, repo, _, _ := newTestUserService(t)
	seedUser(t, repo, "maria@example.com", "Maria", "correct-horse-1", domain.RoleUser)

	user, token, err := svc.Login(context.Background(), "maria@example.com", "wrong-password-9")

	// Тот же сентинел, что и для неизвестного email: ответ не раскрывает,
	// существует ли учётка с таким адресом.
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("Login() err = %v, хочу ErrInvalidCredentials (проверка через errors.Is)", err)
	}
	if !reflect.DeepEqual(user, domain.User{}) {
		t.Errorf("при ошибке Login() вернул пользователя %+v, хочу нулевой User", user)
	}
	if token != "" {
		t.Errorf("при ошибке Login() вернул токен %q, хочу пустую строку", token)
	}
	if repo.getByEmailCalls != 1 {
		t.Errorf("repo.GetByEmail вызван %d раз, ожидался 1", repo.getByEmailCalls)
	}
}

func TestUserService_Login_CorrectPassword(t *testing.T) {
	svc, repo, tm, _ := newTestUserService(t)
	seeded := seedUser(t, repo, "maria@example.com", "Maria", "correct-horse-1", domain.RoleUser)

	user, token, err := svc.Login(context.Background(), "maria@example.com", "correct-horse-1")

	if err != nil {
		t.Fatalf("Login() неожиданная ошибка: %v", err)
	}
	if !reflect.DeepEqual(user, seeded) {
		t.Errorf("Login() = %+v, хочу ровно то, что вернул fake: %+v", user, seeded)
	}
	if token == "" {
		t.Fatal("Login() вернул пустой JWT, хочу непустой токен")
	}

	// Токен обязан разбираться менеджером с тем же секретом и нести данные пользователя.
	claims, err := tm.Verify(token)
	if err != nil {
		t.Fatalf("Verify(token из Login) неожиданная ошибка: %v", err)
	}
	if claims.UserID != seeded.ID {
		t.Errorf("claims.UserID = %d, хочу %d", claims.UserID, seeded.ID)
	}
	if claims.Role != seeded.Role {
		t.Errorf("claims.Role = %q, хочу %q", claims.Role, seeded.Role)
	}
}

func TestUserService_Login_NormalizesEmail(t *testing.T) {
	svc, repo, _, _ := newTestUserService(t)
	seeded := seedUser(t, repo, "maria@example.com", "Maria", "correct-horse-1", domain.RoleUser)

	// Пробелы и регистр email — не часть учётных данных: логин проходит
	// с «MARIA@Example.COM  » так же, как с каноничной записью.
	user, _, err := svc.Login(context.Background(), "  MARIA@Example.COM  ", "correct-horse-1")
	if err != nil {
		t.Fatalf("Login() с неканоничным регистром/пробелами неожиданно упал: %v", err)
	}
	if !reflect.DeepEqual(user, seeded) {
		t.Errorf("Login() = %+v, хочу пользователя %+v", user, seeded)
	}
}

func TestUserService_Register_Validation(t *testing.T) {
	tests := []struct {
		name     string
		email    string
		userName string
		password string
	}{
		{name: "empty email", email: "", userName: "Ivan", password: "password123"},
		{name: "whitespace email trims to empty", email: "   ", userName: "Ivan", password: "password123"},
		{name: "email without @", email: "ivan-at-example.com", userName: "Ivan", password: "password123"},
		{name: "empty name", email: "ivan@example.com", userName: "", password: "password123"},
		// 7 символов — на единицу короче минимума.
		{name: "password shorter than 8", email: "ivan@example.com", userName: "Ivan", password: "short12"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc, repo, _, pub := newTestUserService(t)

			user, err := svc.Register(context.Background(), tc.email, tc.userName, tc.password)

			if !errors.Is(err, ErrValidation) {
				t.Fatalf("Register() err = %v, хочу обёртку ErrValidation (проверка через errors.Is)", err)
			}
			if !reflect.DeepEqual(user, domain.User{}) {
				t.Errorf("при ошибке Register() = %+v, хочу нулевой User", user)
			}
			if repo.createCalls != 0 {
				t.Errorf("repo.Create вызван %d раз, ожидалось 0: невалидные данные не должны доходить до хранилища", repo.createCalls)
			}
			if len(pub.routingKeys) != 0 {
				t.Errorf("Publish вызван %d раз, ожидалось 0: невалидные данные не должны публиковать события", len(pub.routingKeys))
			}
		})
	}
}

// TestUserService_Register_DuplicateEmail — при ошибке Create сервис
// возвращается до публикации события: ошибку хранилища пробрасывает как есть,
// в брокер ничего не уходит. createCalls == 1 честный: seedUser вставляет
// пользователя мимо repo.Create, счётчик меряет только вызовы сервиса.
func TestUserService_Register_DuplicateEmail(t *testing.T) {
	svc, repo, _, pub := newTestUserService(t)
	seedUser(t, repo, "ivan@example.com", "Ivan", "password123", domain.RoleUser)

	user, err := svc.Register(context.Background(), "ivan@example.com", "Ivan the Second", "password456")

	if !errors.Is(err, postgres.ErrAlreadyExists) {
		t.Fatalf("Register() err = %v, хочу postgres.ErrAlreadyExists как есть (проверка через errors.Is)", err)
	}
	if !reflect.DeepEqual(user, domain.User{}) {
		t.Errorf("при ошибке Register() = %+v, хочу нулевой User", user)
	}
	if repo.createCalls != 1 {
		t.Errorf("repo.Create вызван %d раз, ожидался 1: решение о дубликате принимает хранилище", repo.createCalls)
	}
	if len(pub.routingKeys) != 0 {
		t.Errorf("Publish вызван %d раз, ожидалось 0: при ошибке Create событие не публикуется", len(pub.routingKeys))
	}
}

// TestUserService_Register_NormalizesEmailBeforeUniquenessCheck — нормализация
// видна через контракт занятого email: регистрация «  IVAN@Example.COM » обязана
// найти существующего ivan@example.com (без нормализации Create бы прошёл).
func TestUserService_Register_NormalizesEmailBeforeUniquenessCheck(t *testing.T) {
	svc, repo, _, pub := newTestUserService(t)
	seedUser(t, repo, "ivan@example.com", "Ivan", "password123", domain.RoleUser)

	_, err := svc.Register(context.Background(), "  IVAN@Example.COM ", "Ivan the Second", "password456")

	if !errors.Is(err, postgres.ErrAlreadyExists) {
		t.Fatalf("Register() err = %v, хочу postgres.ErrAlreadyExists: email должен нормализоваться до похода в хранилище", err)
	}
	if repo.lastCreateEmail != "ivan@example.com" {
		t.Errorf("в репозиторий ушёл email %q, хочу нормализованный %q", repo.lastCreateEmail, "ivan@example.com")
	}
	if len(pub.routingKeys) != 0 {
		t.Errorf("Publish вызван %d раз, ожидалось 0: дубликат не публикует события", len(pub.routingKeys))
	}
}

// TestUserService_Register_HappyPath — полный путь: валидация, bcrypt-хеш,
// запись в хранилище и публикация user.registered. Раньше был недостижим
// для юнит-теста: зависимость от конкретного *broker.Publisher требовала
// живой amqp-канал, теперь публикация — интерфейс EventPublisher.
func TestUserService_Register_HappyPath(t *testing.T) {
	svc, repo, _, pub := newTestUserService(t)

	user, err := svc.Register(context.Background(), "  Ivan@Example.COM ", "Ivan", "password123")
	if err != nil {
		t.Fatalf("Register() неожиданная ошибка: %v", err)
	}

	if user.ID == 0 {
		t.Error("ID не сгенерирован")
	}
	if user.Role != domain.RoleUser {
		t.Errorf("Role = %q, хочу %q: регистрация всегда даёт обычного пользователя", user.Role, domain.RoleUser)
	}
	if user.Email != "ivan@example.com" {
		t.Errorf("Email = %q, хочу нормализованный %q", user.Email, "ivan@example.com")
	}

	// В хранилище лежит bcrypt-хеш пароля. Проверка через CompareHashAndPassword,
	// НЕ сравнением строк: соль у каждого хеша своя, а заодно отклоняется и
	// не-bcrypt строка — сохранённый в открытом виде пароль тест бы завалил.
	if len(repo.users) != 1 {
		t.Fatalf("в fake-репозитории %d пользователей, ожидался 1", len(repo.users))
	}
	if err := bcrypt.CompareHashAndPassword([]byte(repo.lastCreateHash), []byte("password123")); err != nil {
		t.Errorf("сохранённый хеш не соответствует паролю: %v — в хранилище не bcrypt-хеш пароля", err)
	}

	// Ровно одна публикация с routing key user.registered.
	if len(pub.routingKeys) != 1 {
		t.Fatalf("Publish вызван %d раз, ожидался 1: %v", len(pub.routingKeys), pub.routingKeys)
	}
	if pub.routingKeys[0] != "user.registered" {
		t.Errorf("routing key = %q, хочу %q", pub.routingKeys[0], "user.registered")
	}

	// Fake хранит аргумент как есть: type assert на domain.Event, затем на payload.
	event, ok := pub.events[0].(domain.Event)
	if !ok {
		t.Fatalf("аргумент Publish = %T, хочу domain.Event", pub.events[0])
	}
	if event.Kind != domain.EventUserRegistered {
		t.Errorf("Kind = %q, хочу %q", event.Kind, domain.EventUserRegistered)
	}
	if event.OccurredAt.IsZero() {
		t.Error("OccurredAt не заполнен")
	}
	payload, ok := event.Payload.(domain.UserRegisteredPayload)
	if !ok {
		t.Fatalf("Payload = %T, хочу domain.UserRegisteredPayload", event.Payload)
	}
	if payload.UserID != user.ID {
		t.Errorf("payload.UserID = %d, хочу %d (id созданного пользователя)", payload.UserID, user.ID)
	}
	if payload.UserEmail != "ivan@example.com" {
		t.Errorf("payload.UserEmail = %q, хочу %q", payload.UserEmail, "ivan@example.com")
	}
	if payload.Name != "Ivan" {
		t.Errorf("payload.Name = %q, хочу %q", payload.Name, "Ivan")
	}
}

// TestUserService_Register_PublishFailureDoesNotFailRegistration — сбой
// публикации не откатывает регистрацию: пользователь уже создан в хранилище,
// откат и ошибка клиенту сделали бы только хуже; сервис логирует warning
// и возвращает успех.
func TestUserService_Register_PublishFailureDoesNotFailRegistration(t *testing.T) {
	svc, repo, _, pub := newTestUserService(t)
	pub.failErr = errors.New("rabbitmq is down")

	user, err := svc.Register(context.Background(), "ivan@example.com", "Ivan", "password123")

	if err != nil {
		t.Fatalf("Register() err = %v, хочу nil: сбой публикации не должен фейлить регистрацию", err)
	}
	if user.ID == 0 {
		t.Error("ID созданного пользователя потерян при сбое публикации")
	}
	if repo.createCalls != 1 {
		t.Errorf("repo.Create вызван %d раз, ожидался 1", repo.createCalls)
	}
	// Попытка публикации была ровно одна: сбой не порождает повторов.
	if len(pub.routingKeys) != 1 {
		t.Errorf("Publish вызван %d раз, ожидался 1", len(pub.routingKeys))
	}
}
