package service_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sync"
	"testing"
	"time"

	"order-service/internal/order"
	"order-service/internal/repository/memory"
	"order-service/internal/service"
)

var baseTime = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

func stepClock() func() time.Time {
	var mu sync.Mutex
	n := 0
	return func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		t := baseTime.Add(time.Duration(n) * time.Second)
		n++
		return t
	}
}

func seqIDs() func() (string, error) {
	var mu sync.Mutex
	n := 0
	return func() (string, error) {
		mu.Lock()
		defer mu.Unlock()
		n++
		return fmt.Sprintf("order-%d", n), nil
	}
}

func newService(t *testing.T) *service.OrderService {
	t.Helper()
	return service.New(memory.NewOrderRepository(),
		service.WithClock(stepClock()),
		service.WithIDGenerator(seqIDs()),
	)
}

func validItems() []order.Item {
	return []order.Item{{Name: "Keyboard", Quantity: 1, Price: 500000}}
}

func mustCreate(t *testing.T, svc *service.OrderService) *order.Order {
	t.Helper()
	o, err := svc.Create(context.Background(), validItems())
	if err != nil {
		t.Fatalf("create: unexpected error: %v", err)
	}
	return o
}

func moveTo(t *testing.T, svc *service.OrderService, id string, path ...order.Status) {
	t.Helper()
	for _, st := range path {
		if _, err := svc.UpdateStatus(context.Background(), id, st); err != nil {
			t.Fatalf("move to %s: %v", st, err)
		}
	}
}

type failingRepo struct{ err error }

func (f failingRepo) Create(context.Context, *order.Order) error { return f.err }
func (f failingRepo) GetByID(context.Context, string) (*order.Order, error) {
	return nil, f.err
}
func (f failingRepo) List(context.Context) ([]*order.Order, error) { return nil, f.err }
func (f failingRepo) Update(context.Context, string, order.UpdateFunc) (*order.Order, error) {
	return nil, f.err
}

func TestCreate(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		items     []order.Item
		wantErr   error
		wantField string
		wantTotal int64
	}{
		{
			name:      "успешное создание: одна позиция",
			items:     []order.Item{{Name: "Keyboard", Quantity: 1, Price: 500000}},
			wantTotal: 500000,
		},
		{
			name: "успешное создание: несколько позиций",
			items: []order.Item{
				{Name: "Keyboard", Quantity: 1, Price: 500000},
				{Name: "Mouse", Quantity: 2, Price: 150000},
				{Name: "Cable", Quantity: 3, Price: 999},
			},
			wantTotal: 500000 + 2*150000 + 3*999,
		},
		{name: "без позиций (nil)", items: nil, wantErr: order.ErrValidation, wantField: "items"},
		{name: "без позиций (пустой слайс)", items: []order.Item{}, wantErr: order.ErrValidation, wantField: "items"},
		{
			name:      "пустое название",
			items:     []order.Item{{Name: "", Quantity: 1, Price: 100}},
			wantErr:   order.ErrValidation,
			wantField: "items[0].name",
		},
		{
			name:      "название из пробелов",
			items:     []order.Item{{Name: "   \t", Quantity: 1, Price: 100}},
			wantErr:   order.ErrValidation,
			wantField: "items[0].name",
		},
		{
			name: "пустое название во второй позиции",
			items: []order.Item{
				{Name: "Keyboard", Quantity: 1, Price: 100},
				{Name: "", Quantity: 1, Price: 100},
			},
			wantErr:   order.ErrValidation,
			wantField: "items[1].name",
		},
		{
			name:      "нулевое количество",
			items:     []order.Item{{Name: "Keyboard", Quantity: 0, Price: 100}},
			wantErr:   order.ErrValidation,
			wantField: "items[0].quantity",
		},
		{
			name:      "отрицательное количество",
			items:     []order.Item{{Name: "Keyboard", Quantity: -5, Price: 100}},
			wantErr:   order.ErrValidation,
			wantField: "items[0].quantity",
		},
		{
			name:      "нулевая цена",
			items:     []order.Item{{Name: "Keyboard", Quantity: 1, Price: 0}},
			wantErr:   order.ErrValidation,
			wantField: "items[0].price",
		},
		{
			name:      "отрицательная цена",
			items:     []order.Item{{Name: "Keyboard", Quantity: 1, Price: -100}},
			wantErr:   order.ErrValidation,
			wantField: "items[0].price",
		},
		{
			name:      "переполнение price × quantity",
			items:     []order.Item{{Name: "Gold", Quantity: 2, Price: math.MaxInt64}},
			wantErr:   order.ErrValidation,
			wantField: "items[0]",
		},
		{
			name: "переполнение суммы",
			items: []order.Item{
				{Name: "A", Quantity: 1, Price: math.MaxInt64},
				{Name: "B", Quantity: 1, Price: 1},
			},
			wantErr:   order.ErrValidation,
			wantField: "items",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			svc := newService(t)
			got, err := svc.Create(context.Background(), tt.items)

			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				var vErr *order.ValidationError
				if !errors.As(err, &vErr) {
					t.Fatalf("err = %T, want *order.ValidationError", err)
				}
				if vErr.Field != tt.wantField {
					t.Errorf("field = %q, want %q", vErr.Field, tt.wantField)
				}
				if got != nil {
					t.Errorf("order = %+v, want nil", got)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.ID == "" {
				t.Error("ID is empty")
			}
			if got.Status != order.StatusNew {
				t.Errorf("status = %q, want %q", got.Status, order.StatusNew)
			}
			if got.TotalPrice != tt.wantTotal {
				t.Errorf("total = %d, want %d", got.TotalPrice, tt.wantTotal)
			}
			if !got.CreatedAt.Equal(baseTime) {
				t.Errorf("created_at = %v, want %v", got.CreatedAt, baseTime)
			}
			if len(got.Items) != len(tt.items) {
				t.Errorf("items = %d, want %d", len(got.Items), len(tt.items))
			}
			if len(got.History) != 1 || got.History[0].Status != order.StatusNew {
				t.Errorf("history = %+v, want one entry with status new", got.History)
			}
		})
	}
}

func TestCreate_TrimsItemName(t *testing.T) {
	t.Parallel()
	svc := newService(t)
	o, err := svc.Create(context.Background(), []order.Item{{Name: "  Keyboard  ", Quantity: 1, Price: 1}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if o.Items[0].Name != "Keyboard" {
		t.Errorf("name = %q, want %q", o.Items[0].Name, "Keyboard")
	}
}

func TestCreate_DependencyErrors(t *testing.T) {
	t.Parallel()
	errBoom := errors.New("boom")
	tests := []struct {
		name string
		svc  *service.OrderService
	}{
		{
			name: "ошибка генератора ID",
			svc: service.New(memory.NewOrderRepository(),
				service.WithIDGenerator(func() (string, error) { return "", errBoom })),
		},
		{
			name: "ошибка репозитория",
			svc:  service.New(failingRepo{err: errBoom}),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := tt.svc.Create(context.Background(), validItems())
			if !errors.Is(err, errBoom) {
				t.Fatalf("err = %v, want %v", err, errBoom)
			}
			if errors.Is(err, order.ErrValidation) {
				t.Error("dependency error must not look like a validation error")
			}
		})
	}
}

func TestCalculateTotal(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		items   []order.Item
		want    int64
		wantErr bool
	}{
		{name: "пусто", items: nil, want: 0},
		{name: "одна позиция", items: []order.Item{{Quantity: 3, Price: 100}}, want: 300},
		{
			name:  "Σ price * quantity",
			items: []order.Item{{Quantity: 1, Price: 500000}, {Quantity: 2, Price: 150000}},
			want:  800000,
		},
		{name: "переполнение строки", items: []order.Item{{Quantity: 3, Price: math.MaxInt64 / 2}}, wantErr: true},
		{
			name:    "переполнение суммы",
			items:   []order.Item{{Quantity: 1, Price: math.MaxInt64 - 1}, {Quantity: 1, Price: 2}},
			wantErr: true,
		},
		{name: "ровно MaxInt64", items: []order.Item{{Quantity: 1, Price: math.MaxInt64}}, want: math.MaxInt64},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := service.CalculateTotal(tt.items)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr && got != tt.want {
				t.Errorf("total = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestGet(t *testing.T) {
	t.Parallel()
	svc := newService(t)
	created := mustCreate(t, svc)

	tests := []struct {
		name    string
		id      string
		wantErr error
	}{
		{name: "существующий заказ", id: created.ID},
		{name: "отсутствующий заказ", id: "does-not-exist", wantErr: order.ErrNotFound},
		{name: "пустой id", id: "", wantErr: order.ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := svc.Get(context.Background(), tt.id)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.ID != created.ID || got.TotalPrice != created.TotalPrice || got.Status != created.Status {
				t.Errorf("got %+v, want %+v", got, created)
			}
		})
	}
}

func TestList(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		count int
	}{
		{name: "пустой список", count: 0},
		{name: "один заказ", count: 1},
		{name: "несколько заказов в порядке создания", count: 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			svc := newService(t)
			var ids []string
			for i := 0; i < tt.count; i++ {
				ids = append(ids, mustCreate(t, svc).ID)
			}

			got, err := svc.List(context.Background())
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(got) != tt.count {
				t.Fatalf("len = %d, want %d", len(got), tt.count)
			}
			for i, o := range got {
				if o.ID != ids[i] {
					t.Errorf("orders[%d].ID = %q, want %q", i, o.ID, ids[i])
				}
			}
		})
	}
}

func TestCanTransition(t *testing.T) {
	t.Parallel()
	all := []order.Status{order.StatusNew, order.StatusProcessing, order.StatusCompleted, order.StatusCancelled}
	allowed := map[[2]order.Status]bool{
		{order.StatusNew, order.StatusProcessing}:       true,
		{order.StatusNew, order.StatusCancelled}:        true,
		{order.StatusProcessing, order.StatusCompleted}: true,
		{order.StatusProcessing, order.StatusCancelled}: true,
	}

	for _, from := range all {
		for _, to := range all {
			want := allowed[[2]order.Status{from, to}]
			t.Run(fmt.Sprintf("%s->%s", from, to), func(t *testing.T) {
				if got := service.CanTransition(from, to); got != want {
					t.Errorf("CanTransition(%s, %s) = %v, want %v", from, to, got, want)
				}
			})
		}
	}
}

func TestUpdateStatus(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		prepare []order.Status
		next    order.Status
		wantErr error
	}{
		// допустимые переходы
		{name: "new -> processing", next: order.StatusProcessing},
		{name: "new -> cancelled", next: order.StatusCancelled},
		{name: "processing -> completed", prepare: []order.Status{order.StatusProcessing}, next: order.StatusCompleted},
		{name: "processing -> cancelled", prepare: []order.Status{order.StatusProcessing}, next: order.StatusCancelled},

		// недопустимые переходы
		{name: "new -> new", next: order.StatusNew, wantErr: order.ErrInvalidStatusTransition},
		{name: "new -> completed (перескок)", next: order.StatusCompleted, wantErr: order.ErrInvalidStatusTransition},
		{
			name: "processing -> new (назад)", prepare: []order.Status{order.StatusProcessing},
			next: order.StatusNew, wantErr: order.ErrInvalidStatusTransition,
		},
		{
			name: "processing -> processing", prepare: []order.Status{order.StatusProcessing},
			next: order.StatusProcessing, wantErr: order.ErrInvalidStatusTransition,
		},

		{
			name:    "completed -> cancelled",
			prepare: []order.Status{order.StatusProcessing, order.StatusCompleted},
			next:    order.StatusCancelled, wantErr: order.ErrInvalidStatusTransition,
		},
		{
			name:    "completed -> processing",
			prepare: []order.Status{order.StatusProcessing, order.StatusCompleted},
			next:    order.StatusProcessing, wantErr: order.ErrInvalidStatusTransition,
		},
		{
			name: "cancelled -> processing", prepare: []order.Status{order.StatusCancelled},
			next: order.StatusProcessing, wantErr: order.ErrInvalidStatusTransition,
		},
		{
			name: "cancelled -> new", prepare: []order.Status{order.StatusCancelled},
			next: order.StatusNew, wantErr: order.ErrInvalidStatusTransition,
		},

		{name: "неизвестный статус", next: "shipped", wantErr: order.ErrValidation},
		{name: "пустой статус", next: "", wantErr: order.ErrValidation},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			svc := newService(t)
			created := mustCreate(t, svc)
			moveTo(t, svc, created.ID, tt.prepare...)

			before, _ := svc.Get(context.Background(), created.ID)
			got, err := svc.UpdateStatus(context.Background(), created.ID, tt.next)

			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				after, _ := svc.Get(context.Background(), created.ID)
				if after.Status != before.Status || len(after.History) != len(before.History) {
					t.Errorf("order changed after failed update: before %+v, after %+v", before, after)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Status != tt.next {
				t.Errorf("status = %q, want %q", got.Status, tt.next)
			}
			stored, _ := svc.Get(context.Background(), created.ID)
			if stored.Status != tt.next {
				t.Errorf("stored status = %q, want %q", stored.Status, tt.next)
			}
		})
	}
}

func TestUpdateStatus_NotFound(t *testing.T) {
	t.Parallel()
	svc := newService(t)
	_, err := svc.UpdateStatus(context.Background(), "missing", order.StatusProcessing)
	if !errors.Is(err, order.ErrNotFound) {
		t.Fatalf("err = %v, want %v", err, order.ErrNotFound)
	}
}

func TestHistory(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		path []order.Status
		want []order.Status
	}{
		{name: "только создание", want: []order.Status{order.StatusNew}},
		{
			name: "new -> processing -> completed",
			path: []order.Status{order.StatusProcessing, order.StatusCompleted},
			want: []order.Status{order.StatusNew, order.StatusProcessing, order.StatusCompleted},
		},
		{
			name: "new -> cancelled",
			path: []order.Status{order.StatusCancelled},
			want: []order.Status{order.StatusNew, order.StatusCancelled},
		},
		{
			name: "неудачный переход не пишется в историю",
			path: []order.Status{order.StatusProcessing, order.StatusNew /* отклонится */},
			want: []order.Status{order.StatusNew, order.StatusProcessing},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			svc := newService(t)
			o := mustCreate(t, svc)
			for _, st := range tt.path {
				_, _ = svc.UpdateStatus(context.Background(), o.ID, st)
			}

			history, err := svc.History(context.Background(), o.ID)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(history) != len(tt.want) {
				t.Fatalf("history len = %d, want %d (%+v)", len(history), len(tt.want), history)
			}
			for i, ch := range history {
				// добавление записей: статусы совпадают с ожидаемой цепочкой
				if ch.Status != tt.want[i] {
					t.Errorf("history[%d].Status = %q, want %q", i, ch.Status, tt.want[i])
				}
				if ch.ChangedAt.IsZero() {
					t.Errorf("history[%d].ChangedAt is zero", i)
				}

				if i > 0 && !ch.ChangedAt.After(history[i-1].ChangedAt) {
					t.Errorf("history not chronological at %d: %v <= %v", i, ch.ChangedAt, history[i-1].ChangedAt)
				}
			}

			if !history[0].ChangedAt.Equal(o.CreatedAt) {
				t.Errorf("history[0].ChangedAt = %v, want created_at %v", history[0].ChangedAt, o.CreatedAt)
			}
		})
	}
}

func TestHistory_NotFound(t *testing.T) {
	t.Parallel()
	svc := newService(t)
	if _, err := svc.History(context.Background(), "missing"); !errors.Is(err, order.ErrNotFound) {
		t.Fatalf("err = %v, want %v", err, order.ErrNotFound)
	}
}

func TestRepositoryErrorsArePropagated(t *testing.T) {
	t.Parallel()
	errBoom := errors.New("storage is down")
	svc := service.New(failingRepo{err: errBoom})
	ctx := context.Background()

	tests := []struct {
		name string
		call func() error
	}{
		{"Get", func() error { _, err := svc.Get(ctx, "x"); return err }},
		{"List", func() error { _, err := svc.List(ctx); return err }},
		{"UpdateStatus", func() error { _, err := svc.UpdateStatus(ctx, "x", order.StatusProcessing); return err }},
		{"History", func() error { _, err := svc.History(ctx, "x"); return err }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if err := tt.call(); !errors.Is(err, errBoom) {
				t.Fatalf("err = %v, want %v", err, errBoom)
			}
		})
	}
}

func TestUpdateStatus_Concurrent(t *testing.T) {
	t.Parallel()
	svc := newService(t)
	o := mustCreate(t, svc)

	const workers = 50
	var wg sync.WaitGroup
	var mu sync.Mutex
	success, conflicts := 0, 0

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			next := order.StatusProcessing
			if i%2 == 0 {
				next = order.StatusCancelled
			}
			_, err := svc.UpdateStatus(context.Background(), o.ID, next)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				success++
			case errors.Is(err, order.ErrInvalidStatusTransition):
				conflicts++
			default:
				t.Errorf("unexpected error: %v", err)
			}
		}(i)
	}
	wg.Wait()

	history, _ := svc.History(context.Background(), o.ID)

	if success < 1 || success > 2 {
		t.Errorf("success = %d, want 1..2", success)
	}
	if success+conflicts != workers {
		t.Errorf("success+conflicts = %d, want %d", success+conflicts, workers)
	}
	if len(history) != 1+success {
		t.Errorf("history len = %d, want %d", len(history), 1+success)
	}
}

func TestNew_DefaultsProduceUUIDAndUTC(t *testing.T) {
	t.Parallel()
	svc := service.New(memory.NewOrderRepository())
	o, err := svc.Create(context.Background(), validItems())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	uuidRe := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	if !uuidRe.MatchString(o.ID) {
		t.Errorf("id %q is not a UUID v4", o.ID)
	}
	if o.CreatedAt.Location() != time.UTC {
		t.Errorf("created_at location = %v, want UTC", o.CreatedAt.Location())
	}
}

func TestNewUUID_Unique(t *testing.T) {
	t.Parallel()
	seen := make(map[string]struct{})
	for i := 0; i < 1000; i++ {
		id, err := service.NewUUID()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if _, dup := seen[id]; dup {
			t.Fatalf("duplicate id %q", id)
		}
		seen[id] = struct{}{}
	}
}
