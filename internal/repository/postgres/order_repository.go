package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"

	"order-service/internal/order"
)

const selectOrdersSQL = `SELECT o.id::text, o.status, o.total_price, o.created_at,
    COALESCE((SELECT json_agg(json_build_object(
                  'name', i.name, 'quantity', i.quantity, 'price', i.price)
                  ORDER BY i.position)
              FROM order_items i WHERE i.order_id = o.id), '[]')::text,
    COALESCE((SELECT json_agg(json_build_object(
                  'status', h.status, 'changed_at', h.changed_at)
                  ORDER BY h.changed_at, h.id)
              FROM order_status_history h WHERE h.order_id = o.id), '[]')::text
FROM orders o`

const (
	selectOrderByIDSQL = selectOrdersSQL + `
WHERE o.id = $1`

	selectOrderForUpdateSQL = selectOrderByIDSQL + `
FOR UPDATE OF o`

	listOrdersSQL = selectOrdersSQL + `
ORDER BY o.created_at, o.id`

	insertOrderSQL = `INSERT INTO orders (id, status, total_price, created_at)
VALUES ($1, $2, $3, $4)
ON CONFLICT (id) DO NOTHING`

	insertItemSQL = `INSERT INTO order_items (order_id, position, name, quantity, price)
VALUES ($1, $2, $3, $4, $5)`

	insertHistorySQL = `INSERT INTO order_status_history (order_id, status, changed_at)
VALUES ($1, $2, $3)`

	updateStatusSQL = `UPDATE orders SET status = $2 WHERE id = $1`
)

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

type OrderRepository struct {
	db *sql.DB
}

var _ order.Repository = (*OrderRepository)(nil)

func NewOrderRepository(db *sql.DB) *OrderRepository {
	return &OrderRepository{db: db}
}

func (r *OrderRepository) Create(ctx context.Context, o *order.Order) error {
	return r.inTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, insertOrderSQL, o.ID, string(o.Status), o.TotalPrice, o.CreatedAt)
		if err != nil {
			return fmt.Errorf("insert order: %w", err)
		}
		inserted, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("insert order: %w", err)
		}
		if inserted == 0 {
			return order.ErrAlreadyExists
		}

		for i, it := range o.Items {
			if _, err := tx.ExecContext(ctx, insertItemSQL, o.ID, i, it.Name, it.Quantity, it.Price); err != nil {
				return fmt.Errorf("insert item %d: %w", i, err)
			}
		}
		return insertHistory(ctx, tx, o.ID, o.History)
	})
}

func (r *OrderRepository) GetByID(ctx context.Context, id string) (*order.Order, error) {
	if !uuidRe.MatchString(id) {
		return nil, order.ErrNotFound
	}

	o, err := scanOrder(r.db.QueryRowContext(ctx, selectOrderByIDSQL, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, order.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("select order: %w", err)
	}
	return o, nil
}

func (r *OrderRepository) List(ctx context.Context) ([]*order.Order, error) {
	rows, err := r.db.QueryContext(ctx, listOrdersSQL)
	if err != nil {
		return nil, fmt.Errorf("select orders: %w", err)
	}
	defer rows.Close()

	orders := make([]*order.Order, 0)
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			return nil, fmt.Errorf("scan order: %w", err)
		}
		orders = append(orders, o)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate orders: %w", err)
	}
	return orders, nil
}

func (r *OrderRepository) Update(ctx context.Context, id string, fn order.UpdateFunc) (*order.Order, error) {
	if !uuidRe.MatchString(id) {
		return nil, order.ErrNotFound
	}

	var updated *order.Order
	err := r.inTx(ctx, func(tx *sql.Tx) error {
		current, err := scanOrder(tx.QueryRowContext(ctx, selectOrderForUpdateSQL, id))
		if errors.Is(err, sql.ErrNoRows) {
			return order.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("select order for update: %w", err)
		}

		next := current.Clone()
		if err := fn(next); err != nil {
			return err
		}

		if next.Status != current.Status {
			if _, err := tx.ExecContext(ctx, updateStatusSQL, id, string(next.Status)); err != nil {
				return fmt.Errorf("update status: %w", err)
			}
		}
		if len(next.History) < len(current.History) {
			return errors.New("update must not remove status history entries")
		}
		if err := insertHistory(ctx, tx, id, next.History[len(current.History):]); err != nil {
			return err
		}

		updated = next
		return nil
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

func (r *OrderRepository) inTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	return nil
}

func insertHistory(ctx context.Context, tx *sql.Tx, orderID string, changes []order.StatusChange) error {
	for _, ch := range changes {
		if _, err := tx.ExecContext(ctx, insertHistorySQL, orderID, string(ch.Status), ch.ChangedAt); err != nil {
			return fmt.Errorf("insert status history: %w", err)
		}
	}
	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanOrder(s rowScanner) (*order.Order, error) {
	var (
		o                      order.Order
		status                 string
		itemsJSON, historyJSON []byte
	)
	if err := s.Scan(&o.ID, &status, &o.TotalPrice, &o.CreatedAt, &itemsJSON, &historyJSON); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(itemsJSON, &o.Items); err != nil {
		return nil, fmt.Errorf("decode items: %w", err)
	}
	if err := json.Unmarshal(historyJSON, &o.History); err != nil {
		return nil, fmt.Errorf("decode status history: %w", err)
	}

	o.Status = order.Status(status)
	o.CreatedAt = o.CreatedAt.UTC()
	for i := range o.History {
		o.History[i].ChangedAt = o.History[i].ChangedAt.UTC()
	}
	return &o, nil
}
