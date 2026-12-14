package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"order-service/internal/handler"
	"order-service/internal/order"
	"order-service/internal/repository/memory"
	"order-service/internal/service"
)

// missingID — корректный UUID, которого нет в хранилище.
const missingID = "00000000-0000-4000-8000-000000000000"

func discardLogger() *slog.Logger { return slog.New(slog.DiscardHandler) }

func newServer(t *testing.T) http.Handler {
	t.Helper()
	return handler.NewRouter(service.New(memory.NewOrderRepository()), discardLogger())
}

func do(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequestWithContext(t.Context(), method, path, r)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return v
}

func createOrder(t *testing.T, h http.Handler) order.Order {
	t.Helper()
	rec := do(t, h, http.MethodPost, "/api/v1/orders",
		`{"items":[{"name":"Keyboard","quantity":1,"price":500000},{"name":"Mouse","quantity":2,"price":150000}]}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: status %d, body %s", rec.Code, rec.Body)
	}
	return decode[order.Order](t, rec)
}

func TestHealth(t *testing.T) {
	t.Parallel()
	rec := do(t, newServer(t), http.MethodGet, "/health", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if got := decode[handler.HealthResponse](t, rec); got.Status != "ok" {
		t.Errorf("body = %+v", got)
	}
	if rec.Header().Get(handler.RequestIDHeader) == "" {
		t.Error("X-Request-ID header is missing")
	}
}

func TestCreateOrder(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		body       string
		wantStatus int
		wantCode   string
		wantTotal  int64
	}{
		{
			name:       "успешное создание",
			body:       `{"items":[{"name":"Keyboard","quantity":1,"price":500000},{"name":"Mouse","quantity":2,"price":150000}]}`,
			wantStatus: http.StatusCreated, wantTotal: 800000,
		},
		{name: "без позиций", body: `{"items":[]}`, wantStatus: 400, wantCode: handler.CodeValidation},
		{name: "items отсутствует", body: `{}`, wantStatus: 400, wantCode: handler.CodeValidation},
		{name: "пустое название", body: `{"items":[{"name":"","quantity":1,"price":1}]}`, wantStatus: 400, wantCode: handler.CodeValidation},
		{name: "quantity = 0", body: `{"items":[{"name":"A","quantity":0,"price":1}]}`, wantStatus: 400, wantCode: handler.CodeValidation},
		{name: "price < 0", body: `{"items":[{"name":"A","quantity":1,"price":-1}]}`, wantStatus: 400, wantCode: handler.CodeValidation},
		{name: "битый JSON", body: `{"items":[`, wantStatus: 400, wantCode: handler.CodeInvalidJSON},
		{name: "пустое тело", body: ``, wantStatus: 400, wantCode: handler.CodeInvalidJSON},
		{name: "дробное количество", body: `{"items":[{"name":"A","quantity":1.5,"price":1}]}`, wantStatus: 400, wantCode: handler.CodeInvalidJSON},
		{name: "неизвестное поле", body: `{"items":[],"foo":1}`, wantStatus: 400, wantCode: handler.CodeInvalidJSON},
		{name: "два JSON-объекта", body: `{"items":[]}{"items":[]}`, wantStatus: 400, wantCode: handler.CodeInvalidJSON},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rec := do(t, newServer(t), http.MethodPost, "/api/v1/orders", tt.body)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d, body %s", rec.Code, tt.wantStatus, rec.Body)
			}
			if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
				t.Errorf("content-type = %q", ct)
			}
			if tt.wantCode != "" {
				if got := decode[handler.ErrorResponse](t, rec); got.Code != tt.wantCode || got.Error == "" {
					t.Errorf("error = %+v, want code %s", got, tt.wantCode)
				}
				return
			}
			o := decode[order.Order](t, rec)
			if o.TotalPrice != tt.wantTotal || o.Status != order.StatusNew || o.ID == "" {
				t.Errorf("order = %+v", o)
			}
			if loc := rec.Header().Get("Location"); loc != "/api/v1/orders/"+o.ID {
				t.Errorf("Location = %q", loc)
			}
		})
	}
}

func TestGetAndListOrders(t *testing.T) {
	t.Parallel()
	h := newServer(t)

	rec := do(t, h, http.MethodGet, "/api/v1/orders", "")
	if rec.Code != 200 || len(decode[handler.ListOrdersResponse](t, rec).Orders) != 0 {
		t.Fatalf("empty list: status %d, body %s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), `"orders":[]`) {
		t.Errorf("empty list must be [] not null: %s", rec.Body)
	}

	o1, o2 := createOrder(t, h), createOrder(t, h)

	list := decode[handler.ListOrdersResponse](t, do(t, h, http.MethodGet, "/api/v1/orders", ""))
	if len(list.Orders) != 2 || list.Orders[0].ID != o1.ID || list.Orders[1].ID != o2.ID {
		t.Errorf("list = %+v", list)
	}

	tests := []struct {
		name       string
		id         string
		wantStatus int
		wantCode   string
	}{
		{name: "существующий", id: o1.ID, wantStatus: 200},
		{name: "отсутствующий", id: missingID, wantStatus: 404, wantCode: handler.CodeOrderNotFound},
		{name: "id не UUID", id: "nope", wantStatus: 400, wantCode: handler.CodeValidation},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rec := do(t, h, http.MethodGet, "/api/v1/orders/"+tt.id, "")
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if tt.wantCode != "" {
				if got := decode[handler.ErrorResponse](t, rec); got.Code != tt.wantCode {
					t.Errorf("code = %q, want %q", got.Code, tt.wantCode)
				}
				return
			}
			if got := decode[order.Order](t, rec); got.ID != tt.id || got.TotalPrice != 800000 {
				t.Errorf("order = %+v", got)
			}
		})
	}
}

// Шаги двигают один заказ по цепочке статусов, поэтому ни сам тест,
// ни его подтесты не параллельные.
func TestUpdateStatusAndHistory(t *testing.T) {
	h := newServer(t)
	o := createOrder(t, h)

	steps := []struct {
		name       string
		id         string
		body       string
		wantStatus int
		wantCode   string
	}{
		{name: "new -> processing", id: o.ID, body: `{"status":"processing"}`, wantStatus: 200},
		{name: "не найден: 404", id: missingID, body: `{"status":"processing"}`, wantStatus: 404, wantCode: handler.CodeOrderNotFound},
		{name: "id не UUID: 400", id: "nope", body: `{"status":"processing"}`, wantStatus: 400, wantCode: handler.CodeValidation},
		{name: "processing -> new: 409", id: o.ID, body: `{"status":"new"}`, wantStatus: 409, wantCode: handler.CodeInvalidStatusTransition},
		{name: "неизвестный статус: 400", id: o.ID, body: `{"status":"shipped"}`, wantStatus: 400, wantCode: handler.CodeValidation},
		{name: "битый JSON: 400", id: o.ID, body: `{"status":`, wantStatus: 400, wantCode: handler.CodeInvalidJSON},
		{name: "processing -> completed", id: o.ID, body: `{"status":"completed"}`, wantStatus: 200},
		{name: "completed -> cancelled: 409", id: o.ID, body: `{"status":"cancelled"}`, wantStatus: 409, wantCode: handler.CodeInvalidStatusTransition},
	}
	for _, s := range steps {
		t.Run(s.name, func(t *testing.T) {
			rec := do(t, h, http.MethodPatch, "/api/v1/orders/"+s.id+"/status", s.body)
			if rec.Code != s.wantStatus {
				t.Fatalf("status = %d, want %d, body %s", rec.Code, s.wantStatus, rec.Body)
			}
			if s.wantCode != "" {
				got := decode[handler.ErrorResponse](t, rec)
				if got.Code != s.wantCode {
					t.Errorf("code = %q, want %q", got.Code, s.wantCode)
				}
			}
		})
	}

	rec := do(t, h, http.MethodGet, "/api/v1/orders/"+o.ID+"/history", "")
	if rec.Code != 200 {
		t.Fatalf("history status = %d", rec.Code)
	}
	hist := decode[handler.HistoryResponse](t, rec)
	want := []order.Status{order.StatusNew, order.StatusProcessing, order.StatusCompleted}
	if hist.OrderID != o.ID || len(hist.History) != len(want) {
		t.Fatalf("history = %+v", hist)
	}
	for i, st := range want {
		if hist.History[i].Status != st {
			t.Errorf("history[%d] = %q, want %q", i, hist.History[i].Status, st)
		}
	}

	if rec := do(t, h, http.MethodGet, "/api/v1/orders/"+missingID+"/history", ""); rec.Code != 404 {
		t.Errorf("history of missing order: status %d", rec.Code)
	}

	if rec := do(t, h, http.MethodGet, "/api/v1/orders/nope/history", ""); rec.Code != 400 {
		t.Errorf("history with malformed id: status %d, want 400", rec.Code)
	}
}

// stubService позволяет смоделировать внутреннюю ошибку и панику.
type stubService struct {
	err   error
	panic bool
}

func (s stubService) Create(context.Context, []order.Item) (*order.Order, error) {
	if s.panic {
		panic("something terrible")
	}
	return nil, s.err
}
func (s stubService) Get(context.Context, string) (*order.Order, error) { return nil, s.err }
func (s stubService) List(context.Context) ([]*order.Order, error)      { return nil, s.err }
func (s stubService) UpdateStatus(context.Context, string, order.Status) (*order.Order, error) {
	return nil, s.err
}
func (s stubService) History(context.Context, string) ([]order.StatusChange, error) {
	return nil, s.err
}

func TestInternalErrorsAreHidden(t *testing.T) {
	t.Parallel()
	secret := errors.New("db password is hunter2")
	h := handler.NewRouter(stubService{err: secret}, discardLogger())

	tests := []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/orders", ""},
		{http.MethodGet, "/api/v1/orders/" + missingID, ""},
		{http.MethodGet, "/api/v1/orders/" + missingID + "/history", ""},
		{http.MethodPatch, "/api/v1/orders/" + missingID + "/status", `{"status":"processing"}`},
		{http.MethodPost, "/api/v1/orders", `{"items":[{"name":"A","quantity":1,"price":1}]}`},
	}
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			t.Parallel()
			rec := do(t, h, tt.method, tt.path, tt.body)
			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("status = %d", rec.Code)
			}
			if strings.Contains(rec.Body.String(), "hunter2") {
				t.Errorf("internal details leaked: %s", rec.Body)
			}
			if got := decode[handler.ErrorResponse](t, rec); got.Code != handler.CodeInternal {
				t.Errorf("code = %q", got.Code)
			}
		})
	}
}

func TestRecoveryAndLogging(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	h := handler.NewRouter(stubService{panic: true}, logger)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/orders", strings.NewReader(`{"items":[]}`))
	req.Header.Set(handler.RequestIDHeader, "req-123")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "something terrible") {
		t.Errorf("panic value leaked to client: %s", rec.Body)
	}
	if rec.Header().Get(handler.RequestIDHeader) != "req-123" {
		t.Errorf("request id not propagated")
	}

	out := logs.String()
	for _, want := range []string{
		`"msg":"panic recovered"`, `something terrible`,
		`"msg":"http request"`, `"method":"POST"`, `"path":"/api/v1/orders"`,
		`"status":500`, `"duration"`, `"request_id":"req-123"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log does not contain %s:\n%s", want, out)
		}
	}
}

func TestUnknownRouteAndMethod(t *testing.T) {
	t.Parallel()
	h := newServer(t)
	tests := []struct {
		method, path string
		wantStatus   int
		wantCode     string
	}{
		{http.MethodGet, "/nope", 404, handler.CodeNotFound},
		{http.MethodDelete, "/api/v1/orders", 405, handler.CodeMethodNotAllowed},
	}
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			t.Parallel()
			rec := do(t, h, tt.method, tt.path, "")
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if got := decode[handler.ErrorResponse](t, rec); got.Code != tt.wantCode {
				t.Errorf("code = %q, want %q", got.Code, tt.wantCode)
			}
		})
	}
}

func TestSwagger(t *testing.T) {
	t.Parallel()
	h := newServer(t)
	tests := []struct {
		path, contains string
		wantStatus     int
	}{
		{"/swagger/openapi.yaml", "openapi: 3.0.3", 200},
		{"/swagger/", "swagger-ui", 200},
		{"/swagger", "", http.StatusMovedPermanently},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			t.Parallel()
			rec := do(t, h, http.MethodGet, tt.path, "")
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if !strings.Contains(rec.Body.String(), tt.contains) {
				t.Errorf("body does not contain %q", tt.contains)
			}
		})
	}
}

// Доменные ошибки превращаются в HTTP-коды, в том числе обёрнутые через %w,
// как их возвращают сервис и репозиторий.
func TestErrorMapping(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{"ошибка валидации", order.NewValidationError("status", "unknown"), http.StatusBadRequest, handler.CodeValidation},
		{"заказ не найден", order.ErrNotFound, http.StatusNotFound, handler.CodeOrderNotFound},
		{"недопустимый переход", order.ErrInvalidStatusTransition, http.StatusConflict, handler.CodeInvalidStatusTransition},
		{"заказ уже существует", order.ErrAlreadyExists, http.StatusConflict, handler.CodeOrderAlreadyExists},
		{"обёрнутая ошибка", fmt.Errorf("get order: %w", order.ErrNotFound), http.StatusNotFound, handler.CodeOrderNotFound},
		{"неизвестная ошибка", errors.New("boom"), http.StatusInternalServerError, handler.CodeInternal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := handler.NewRouter(stubService{err: tt.err}, discardLogger())
			rec := do(t, h, http.MethodGet, "/api/v1/orders/"+missingID, "")
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if got := decode[handler.ErrorResponse](t, rec); got.Code != tt.wantCode {
				t.Errorf("code = %q, want %q", got.Code, tt.wantCode)
			}
		})
	}
}
