package order

import (
	"regexp"
	"time"
)

type Status string

const (
	StatusNew        Status = "new"
	StatusProcessing Status = "processing"
	StatusCompleted  Status = "completed"
	StatusCancelled  Status = "cancelled"
)

func (s Status) Valid() bool {
	switch s {
	case StatusNew, StatusProcessing, StatusCompleted, StatusCancelled:
		return true
	default:
		return false
	}
}

var idRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// IsValidID сообщает, похожа ли строка на идентификатор заказа (UUID).
func IsValidID(id string) bool {
	return idRe.MatchString(id)
}

type Item struct {
	Name     string `json:"name"`
	Quantity int64  `json:"quantity"`
	Price    int64  `json:"price"`
}

type StatusChange struct {
	Status    Status    `json:"status"`
	ChangedAt time.Time `json:"changed_at"`
}

type Order struct {
	ID         string         `json:"id"`
	Items      []Item         `json:"items"`
	TotalPrice int64          `json:"total_price"`
	Status     Status         `json:"status"`
	CreatedAt  time.Time      `json:"created_at"`
	History    []StatusChange `json:"history"`
}

func (o *Order) Clone() *Order {
	if o == nil {
		return nil
	}
	c := *o
	c.Items = append([]Item(nil), o.Items...)
	c.History = append([]StatusChange(nil), o.History...)
	return &c
}
