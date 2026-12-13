package postgres_test

// Интеграционные тесты: работают с PostgreSQL.
// Запускаются, только если задана переменная TEST_DATABASE_URL, а иначе пропускаются.

import (
	"context"
	"os"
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
