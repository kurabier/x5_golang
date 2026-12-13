package postgres_test

// Интеграционные тесты: работают с PostgreSQL.
// Запускаются, только если задана переменная TEST_DATABASE_URL, а иначе пропускаются.

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"order-service/internal/order"
	"order-service/internal/repository/postgres"
	"order-service/internal/service"
	"order-service/migrations"
)

func newRepo(t *testing.T) *postgres.OrderRepository {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set: skipping PostgreSQL integration test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	db, err := postgres.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	if err := migrations.Up(ctx, db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if _, err := db.ExecContext(ctx, "TRUNCATE orders CASCADE"); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	return postgres.NewOrderRepository(db)
}

var testTime = time.Date(2026, 12, 1, 10, 0, 0, 123456000, time.UTC)

// newOrder собирает тестовый заказ с новым UUID.
func newOrder(t *testing.T, createdAt time.Time) *order.Order {
	t.Helper()
	id, err := service.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	return &order.Order{
		ID: id,
		Items: []order.Item{
			{Name: "Keyboard", Quantity: 1, Price: 500000},
			{Name: "Mouse", Quantity: 2, Price: 150000},
		},
		TotalPrice: 800000,
		Status:     order.StatusNew,
		CreatedAt:  createdAt,
		History:    []order.StatusChange{{Status: order.StatusNew, ChangedAt: createdAt}},
	}
}

// assertOrderEqual сравнивает заказы поле за полем, включая позиции и историю.
func assertOrderEqual(t *testing.T, got, want *order.Order) {
	t.Helper()
	if got.ID != want.ID || got.Status != want.Status || got.TotalPrice != want.TotalPrice ||
		!got.CreatedAt.Equal(want.CreatedAt) {
		t.Fatalf("order mismatch:\n got  %+v\n want %+v", got, want)
	}
	if len(got.Items) != len(want.Items) {
		t.Fatalf("items = %+v, want %+v", got.Items, want.Items)
	}
	for i := range want.Items {
		if got.Items[i] != want.Items[i] {
			t.Errorf("items[%d] = %+v, want %+v", i, got.Items[i], want.Items[i])
		}
	}
	if len(got.History) != len(want.History) {
		t.Fatalf("history = %+v, want %+v", got.History, want.History)
	}
	for i := range want.History {
		if got.History[i].Status != want.History[i].Status ||
			!got.History[i].ChangedAt.Equal(want.History[i].ChangedAt) {
			t.Errorf("history[%d] = %+v, want %+v", i, got.History[i], want.History[i])
		}
	}
}

// Заказ сохраняется и читается без потерь: поля, порядок позиций, история, время.
func TestCreateAndGet(t *testing.T) {
	repo := newRepo(t)
	ctx := context.Background()
	want := newOrder(t, testTime)

	if err := repo.Create(ctx, want); err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := repo.GetByID(ctx, want.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	assertOrderEqual(t, got, want)
}

func TestCreate_Duplicate(t *testing.T) {
	repo := newRepo(t)
	ctx := context.Background()
	o := newOrder(t, testTime)

	if err := repo.Create(ctx, o); err != nil {
		t.Fatalf("create: %v", err)
	}
	dup := o.Clone()
	dup.Items = append(dup.Items, order.Item{Name: "Extra", Quantity: 1, Price: 1})
	if err := repo.Create(ctx, dup); !errors.Is(err, order.ErrAlreadyExists) {
		t.Fatalf("err = %v, want %v", err, order.ErrAlreadyExists)
	}
	got, _ := repo.GetByID(ctx, o.ID)
	assertOrderEqual(t, got, o)
}

func TestGetByID_NotFound(t *testing.T) {
	repo := newRepo(t)
	tests := []struct{ name, id string }{
		{"несуществующий UUID", "00000000-0000-4000-8000-000000000000"},
		{"не UUID", "nope"},
		{"пустой id", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := repo.GetByID(context.Background(), tt.id); !errors.Is(err, order.ErrNotFound) {
				t.Fatalf("err = %v, want %v", err, order.ErrNotFound)
			}
		})
	}
}

// Список отсортирован по дате создания, и у каждого заказа свои позиции и история.
func TestList(t *testing.T) {
	repo := newRepo(t)
	ctx := context.Background()

	empty, err := repo.List(ctx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("len = %d, want 0", len(empty))
	}

	later := newOrder(t, testTime.Add(time.Minute))
	earlier := newOrder(t, testTime)
	earlier.Items = []order.Item{{Name: "Cable", Quantity: 3, Price: 999}}
	earlier.TotalPrice = 2997
	for _, o := range []*order.Order{later, earlier} { // вставляем в обратном порядке
		if err := repo.Create(ctx, o); err != nil {
			t.Fatalf("create: %v", err)
		}
	}

	got, err := repo.List(ctx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	assertOrderEqual(t, got[0], earlier)
	assertOrderEqual(t, got[1], later)
}

func TestUpdate(t *testing.T) {
	errReject := errors.New("rejected")
	changedAt := testTime.Add(time.Second)

	tests := []struct {
		name       string
		id         func(o *order.Order) string
		fn         order.UpdateFunc
		wantErr    error
		wantStatus order.Status
		wantLen    int
	}{
		{
			name: "смена статуса и запись в историю",
			id:   func(o *order.Order) string { return o.ID },
			fn: func(o *order.Order) error {
				o.Status = order.StatusProcessing
				o.History = append(o.History, order.StatusChange{Status: order.StatusProcessing, ChangedAt: changedAt})
				return nil
			},
			wantStatus: order.StatusProcessing,
			wantLen:    2,
		},
		{
			name: "ошибка fn — транзакция откатывается",
			id:   func(o *order.Order) string { return o.ID },
			fn: func(o *order.Order) error {
				o.Status = order.StatusCancelled
				o.History = append(o.History, order.StatusChange{Status: order.StatusCancelled, ChangedAt: changedAt})
				return errReject
			},
			wantErr:    errReject,
			wantStatus: order.StatusNew,
			wantLen:    1,
		},
		{
			name:       "заказ не найден",
			id:         func(*order.Order) string { return "00000000-0000-4000-8000-000000000000" },
			fn:         func(*order.Order) error { return nil },
			wantErr:    order.ErrNotFound,
			wantStatus: order.StatusNew,
			wantLen:    1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newRepo(t)
			ctx := context.Background()
			o := newOrder(t, testTime)
			if err := repo.Create(ctx, o); err != nil {
				t.Fatalf("create: %v", err)
			}

			_, err := repo.Update(ctx, tt.id(o), tt.fn)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}

			stored, err := repo.GetByID(ctx, o.ID)
			if err != nil {
				t.Fatalf("get: %v", err)
			}
			if stored.Status != tt.wantStatus || len(stored.History) != tt.wantLen {
				t.Errorf("stored status=%q history=%d, want %q and %d",
					stored.Status, len(stored.History), tt.wantStatus, tt.wantLen)
			}
		})
	}
}

func TestUpdate_ConcurrentIsSerialized(t *testing.T) {
	repo := newRepo(t)
	ctx := context.Background()
	o := newOrder(t, testTime)
	if err := repo.Create(ctx, o); err != nil {
		t.Fatalf("create: %v", err)
	}

	const workers = 20
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		success int
	)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := repo.Update(ctx, o.ID, func(cur *order.Order) error {
				if cur.Status != order.StatusNew {
					return order.ErrInvalidStatusTransition
				}
				cur.Status = order.StatusProcessing
				cur.History = append(cur.History, order.StatusChange{
					Status: order.StatusProcessing, ChangedAt: testTime.Add(time.Second),
				})
				return nil
			})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				success++
			case errors.Is(err, order.ErrInvalidStatusTransition):
			default:
				t.Errorf("unexpected error: %v", err)
			}
		}()
	}
	wg.Wait()

	if success != 1 {
		t.Fatalf("successful updates = %d, want 1", success)
	}
	stored, _ := repo.GetByID(ctx, o.ID)
	if len(stored.History) != 2 {
		t.Errorf("history len = %d, want 2", len(stored.History))
	}
}
