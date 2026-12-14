package service

import (
	"context"
	"crypto/rand"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"order-service/internal/order"
)

var transitions = map[order.Status][]order.Status{
	order.StatusNew:        {order.StatusProcessing, order.StatusCancelled},
	order.StatusProcessing: {order.StatusCompleted, order.StatusCancelled},
}

func CanTransition(from, to order.Status) bool {
	return slices.Contains(transitions[from], to)
}

func now() time.Time {
	return time.Now().UTC().Truncate(time.Microsecond)
}

type Option func(*OrderService)

func WithClock(now func() time.Time) Option {
	return func(s *OrderService) { s.now = now }
}

func WithIDGenerator(gen func() (string, error)) Option {
	return func(s *OrderService) { s.newID = gen }
}

type OrderService struct {
	repo  order.Repository
	now   func() time.Time
	newID func() (string, error)
}

func New(repo order.Repository, opts ...Option) *OrderService {
	s := &OrderService{
		repo:  repo,
		now:   now,
		newID: NewUUID,
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

func (s *OrderService) Create(ctx context.Context, items []order.Item) (*order.Order, error) {
	normalized, err := ValidateItems(items)
	if err != nil {
		return nil, err
	}
	total, err := CalculateTotal(normalized)
	if err != nil {
		return nil, err
	}
	id, err := s.newID()
	if err != nil {
		return nil, fmt.Errorf("generate order id: %w", err)
	}

	now := s.now()
	o := &order.Order{
		ID:         id,
		Items:      normalized,
		TotalPrice: total,
		Status:     order.StatusNew,
		CreatedAt:  now,
		History:    []order.StatusChange{{Status: order.StatusNew, ChangedAt: now}},
	}
	if err := s.repo.Create(ctx, o); err != nil {
		return nil, fmt.Errorf("save order: %w", err)
	}
	return o, nil
}

func (s *OrderService) Get(ctx context.Context, id string) (*order.Order, error) {
	o, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get order %q: %w", id, err)
	}
	return o, nil
}

func (s *OrderService) List(ctx context.Context) ([]*order.Order, error) {
	orders, err := s.repo.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list orders: %w", err)
	}
	return orders, nil
}

func (s *OrderService) UpdateStatus(ctx context.Context, id string, next order.Status) (*order.Order, error) {
	if !next.Valid() {
		return nil, order.NewValidationError("status",
			"must be one of: new, processing, completed, cancelled")
	}

	updated, err := s.repo.Update(ctx, id, func(o *order.Order) error {
		if !CanTransition(o.Status, next) {
			return fmt.Errorf("%w: %s -> %s", order.ErrInvalidStatusTransition, o.Status, next)
		}
		o.Status = next
		o.History = append(o.History, order.StatusChange{Status: next, ChangedAt: s.now()})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("update status of order %q: %w", id, err)
	}
	return updated, nil
}

func (s *OrderService) History(ctx context.Context, id string) ([]order.StatusChange, error) {
	o, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return o.History, nil
}

func ValidateItems(items []order.Item) ([]order.Item, error) {
	if len(items) == 0 {
		return nil, order.NewValidationError("items", "must contain at least one item")
	}
	result := make([]order.Item, len(items))
	for i, it := range items {
		field := fmt.Sprintf("items[%d]", i)
		name := strings.TrimSpace(it.Name)
		switch {
		case name == "":
			return nil, order.NewValidationError(field+".name", "must not be empty")
		case it.Quantity <= 0:
			return nil, order.NewValidationError(field+".quantity", "must be greater than 0")
		case it.Price <= 0:
			return nil, order.NewValidationError(field+".price", "must be greater than 0")
		}
		result[i] = order.Item{Name: name, Quantity: it.Quantity, Price: it.Price}
	}
	return result, nil
}

func CalculateTotal(items []order.Item) (int64, error) {
	var total int64
	for i, it := range items {
		if it.Quantity > 0 && it.Price > math.MaxInt64/it.Quantity {
			return 0, order.NewValidationError(fmt.Sprintf("items[%d]", i), "price × quantity is too large")
		}
		line := it.Price * it.Quantity
		if total > math.MaxInt64-line {
			return 0, order.NewValidationError("items", "total price is too large")
		}
		total += line
	}
	return total, nil
}

// Биты, которые по RFC 4122 отличают UUID версии 4 от случайных 16 байт.
const (
	uuidVersionMask = 0x0f // байт 6: обнуляем старшие 4 бита...
	uuidVersion4    = 0x40 // ...и записываем туда версию 4
	uuidVariantMask = 0x3f // байт 8: обнуляем старшие 2 бита...
	uuidVariantRFC  = 0x80 // ...и записываем туда вариант RFC 4122 (10xx)
)

func NewUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & uuidVersionMask) | uuidVersion4
	b[8] = (b[8] & uuidVariantMask) | uuidVariantRFC
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}
