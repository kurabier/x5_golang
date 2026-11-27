package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"order-service/internal/order"
)

const maxBodyBytes = 1 << 20 // 1 MiB

// OrderService — то, что хендлеру нужно от слоя бизнес-логики.
// Интерфейс объявлен на стороне потребителя, чтобы хендлер можно было
// тестировать с подменой сервиса.
type OrderService interface {
	Create(ctx context.Context, items []order.Item) (*order.Order, error)
	Get(ctx context.Context, id string) (*order.Order, error)
	List(ctx context.Context) ([]*order.Order, error)
	UpdateStatus(ctx context.Context, id string, status order.Status) (*order.Order, error)
	History(ctx context.Context, id string) ([]order.StatusChange, error)
}

// OrderHandler — HTTP-слой: разбирает запрос, вызывает сервис, формирует ответ.
type OrderHandler struct {
	svc    OrderService
	logger *slog.Logger
}

// NewOrderHandler создаёт хендлер заказов.
func NewOrderHandler(svc OrderService, logger *slog.Logger) *OrderHandler {
	return &OrderHandler{svc: svc, logger: logger}
}

// --- DTO ---

// CreateOrderRequest — тело POST /api/v1/orders.
type CreateOrderRequest struct {
	Items []ItemRequest `json:"items"`
}

// ItemRequest — позиция в запросе на создание.
type ItemRequest struct {
	Name     string `json:"name"`
	Quantity int64  `json:"quantity"`
	Price    int64  `json:"price"`
}

// UpdateStatusRequest — тело PATCH /api/v1/orders/{id}/status.
type UpdateStatusRequest struct {
	Status order.Status `json:"status"`
}

// ListOrdersResponse — ответ GET /api/v1/orders.
type ListOrdersResponse struct {
	Orders []*order.Order `json:"orders"`
}

// HistoryResponse — ответ GET /api/v1/orders/{id}/history.
type HistoryResponse struct {
	OrderID string               `json:"order_id"`
	History []order.StatusChange `json:"history"`
}

// HealthResponse — ответ GET /health.
type HealthResponse struct {
	Status string `json:"status"`
}

// --- handlers ---

// Health — проверка доступности сервиса.
func Health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, HealthResponse{Status: "ok"})
}

// Create — POST /api/v1/orders.
func (h *OrderHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req CreateOrderRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, CodeInvalidJSON, err.Error())
		return
	}

	items := make([]order.Item, len(req.Items))
	for i, it := range req.Items {
		items[i] = order.Item{Name: it.Name, Quantity: it.Quantity, Price: it.Price}
	}

	o, err := h.svc.Create(r.Context(), items)
	if err != nil {
		h.respondError(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/orders/"+o.ID)
	writeJSON(w, http.StatusCreated, o)
}

// List — GET /api/v1/orders.
func (h *OrderHandler) List(w http.ResponseWriter, r *http.Request) {
	orders, err := h.svc.List(r.Context())
	if err != nil {
		h.respondError(w, r, err)
		return
	}
	if orders == nil {
		orders = []*order.Order{}
	}
	writeJSON(w, http.StatusOK, ListOrdersResponse{Orders: orders})
}

// Get — GET /api/v1/orders/{id}.
func (h *OrderHandler) Get(w http.ResponseWriter, r *http.Request) {
	o, err := h.svc.Get(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		h.respondError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, o)
}

// UpdateStatus — PATCH /api/v1/orders/{id}/status.
func (h *OrderHandler) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	var req UpdateStatusRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, CodeInvalidJSON, err.Error())
		return
	}
	o, err := h.svc.UpdateStatus(r.Context(), chi.URLParam(r, "id"), req.Status)
	if err != nil {
		h.respondError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, o)
}

// History — GET /api/v1/orders/{id}/history.
func (h *OrderHandler) History(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	history, err := h.svc.History(r.Context(), id)
	if err != nil {
		h.respondError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, HistoryResponse{OrderID: id, History: history})
}

// respondError пишет ошибку в едином формате; неожиданные ошибки логируются
// целиком, а клиенту уходит только безопасное сообщение.
func (h *OrderHandler) respondError(w http.ResponseWriter, r *http.Request, err error) {
	status, code, msg := mapError(err)
	if status >= http.StatusInternalServerError {
		h.logger.ErrorContext(r.Context(), "request failed",
			slog.String("error", err.Error()),
			slog.String("request_id", RequestIDFromContext(r.Context())),
		)
	}
	writeError(w, status, code, msg)
}

// decodeJSON строго разбирает тело: ограничение размера, запрет
// неизвестных полей и мусора после JSON-объекта.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		switch {
		case errors.Is(err, io.EOF):
			return errors.New("request body is empty")
		case errors.As(err, &maxErr):
			return fmt.Errorf("request body is larger than %d bytes", maxErr.Limit)
		default:
			return fmt.Errorf("invalid JSON: %s", err.Error())
		}
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("invalid JSON: body must contain a single JSON object")
	}
	return nil
}
