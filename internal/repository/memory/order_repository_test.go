package memory

import (
	"context"
	"errors"
	"testing"
	"time"

	"order-service/internal/order"
)

func sampleOrder(id string) *order.Order {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	return &order.Order{
		ID:         id,
		Items:      []order.Item{{Name: "Keyboard", Quantity: 1, Price: 100}},
		TotalPrice: 100,
		Status:     order.StatusNew,
		CreatedAt:  now,
		History:    []order.StatusChange{{Status: order.StatusNew, ChangedAt: now}},
	}
}

func TestOrderRepository_CreateAndGet(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		seed    []string
		create  string
		get     string
		wantErr error
	}{
		{name: "создание и чтение", create: "a", get: "a"},
		{name: "дубликат id", seed: []string{"a"}, create: "a", wantErr: order.ErrAlreadyExists},
		{name: "чтение отсутствующего", create: "a", get: "b", wantErr: order.ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := NewOrderRepository()
			ctx := context.Background()
			for _, id := range tt.seed {
				if err := r.Create(ctx, sampleOrder(id)); err != nil {
					t.Fatal(err)
				}
			}
			err := r.Create(ctx, sampleOrder(tt.create))
			if tt.get == "" {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("create err = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := r.GetByID(ctx, tt.get)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("get err = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr == nil && got.ID != tt.get {
				t.Errorf("id = %q, want %q", got.ID, tt.get)
			}
		})
	}
}

func TestOrderRepository_ReturnsCopies(t *testing.T) {
	t.Parallel()
	r := NewOrderRepository()
	ctx := context.Background()
	src := sampleOrder("a")
	if err := r.Create(ctx, src); err != nil {
		t.Fatal(err)
	}

	src.Items[0].Name = "hacked"
	got, _ := r.GetByID(ctx, "a")
	got.Status = order.StatusCompleted
	got.History[0].Status = order.StatusCancelled
	list, _ := r.List(ctx)
	list[0].Items[0].Quantity = 999

	fresh, _ := r.GetByID(ctx, "a")
	if fresh.Items[0].Name != "Keyboard" || fresh.Items[0].Quantity != 1 ||
		fresh.Status != order.StatusNew || fresh.History[0].Status != order.StatusNew {
		t.Errorf("storage was mutated from outside: %+v", fresh)
	}
}

func TestOrderRepository_ListKeepsInsertionOrder(t *testing.T) {
	t.Parallel()
	r := NewOrderRepository()
	ctx := context.Background()
	ids := []string{"c", "a", "b"}
	for _, id := range ids {
		if err := r.Create(ctx, sampleOrder(id)); err != nil {
			t.Fatal(err)
		}
	}
	list, err := r.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for i, o := range list {
		if o.ID != ids[i] {
			t.Errorf("list[%d] = %q, want %q", i, o.ID, ids[i])
		}
	}
}

func TestOrderRepository_Update(t *testing.T) {
	t.Parallel()
	errReject := errors.New("rejected")
	tests := []struct {
		name       string
		id         string
		fn         order.UpdateFunc
		wantErr    error
		wantStatus order.Status
	}{
		{
			name:       "успешное обновление",
			id:         "a",
			fn:         func(o *order.Order) error { o.Status = order.StatusProcessing; return nil },
			wantStatus: order.StatusProcessing,
		},
		{
			name: "fn вернула ошибку — изменения не сохраняются",
			id:   "a",
			fn: func(o *order.Order) error {
				o.Status = order.StatusCompleted
				return errReject
			},
			wantErr:    errReject,
			wantStatus: order.StatusNew,
		},
		{
			name:       "заказ не найден",
			id:         "missing",
			fn:         func(*order.Order) error { return nil },
			wantErr:    order.ErrNotFound,
			wantStatus: order.StatusNew,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := NewOrderRepository()
			ctx := context.Background()
			if err := r.Create(ctx, sampleOrder("a")); err != nil {
				t.Fatal(err)
			}
			_, err := r.Update(ctx, tt.id, tt.fn)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			stored, _ := r.GetByID(ctx, "a")
			if stored.Status != tt.wantStatus {
				t.Errorf("stored status = %q, want %q", stored.Status, tt.wantStatus)
			}
		})
	}
}

func TestOrderRepository_CancelledContext(t *testing.T) {
	t.Parallel()
	r := NewOrderRepository()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	tests := []struct {
		name string
		call func() error
	}{
		{"Create", func() error { return r.Create(ctx, sampleOrder("a")) }},
		{"GetByID", func() error { _, err := r.GetByID(ctx, "a"); return err }},
		{"List", func() error { _, err := r.List(ctx); return err }},
		{"Update", func() error {
			_, err := r.Update(ctx, "a", func(*order.Order) error { return nil })
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if err := tt.call(); !errors.Is(err, context.Canceled) {
				t.Errorf("err = %v, want context.Canceled", err)
			}
		})
	}
}
