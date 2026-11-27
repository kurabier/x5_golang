package order

import "context"

type UpdateFunc func(o *Order) error

type Repository interface {
	Create(ctx context.Context, o *Order) error
	GetByID(ctx context.Context, id string) (*Order, error)
	List(ctx context.Context) ([]*Order, error)
	Update(ctx context.Context, id string, fn UpdateFunc) (*Order, error)
}
