package postgres_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"order-service/internal/handler"
	"order-service/internal/order"
	"order-service/internal/service"
)

func TestAPIWithPostgres(t *testing.T) {
	repo := newRepo(t)
	logger := slog.New(slog.DiscardHandler)
	srv := httptest.NewServer(handler.NewRouter(service.New(repo), logger))
	defer srv.Close()

	call := func(t *testing.T, method, path, body string) (int, []byte) {
		t.Helper()
		var r io.Reader
		if body != "" {
			r = strings.NewReader(body)
		}
		req, err := http.NewRequestWithContext(t.Context(), method, srv.URL+path, r)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		b, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, b
	}

	// Создание заказа.
	code, body := call(t, http.MethodPost, "/api/v1/orders",
		`{"items":[{"name":"Keyboard","quantity":1,"price":500000},{"name":"Mouse","quantity":2,"price":150000}]}`)
	if code != http.StatusCreated {
		t.Fatalf("create: status %d, body %s", code, body)
	}
	var created order.Order
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	if created.TotalPrice != 800000 || created.Status != order.StatusNew {
		t.Fatalf("created = %+v", created)
	}

	// Получение заказа: из БД приходит ровно то, что вернул POST.
	code, body = call(t, http.MethodGet, "/api/v1/orders/"+created.ID, "")
	if code != http.StatusOK {
		t.Fatalf("get: status %d, body %s", code, body)
	}
	var got order.Order
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	assertOrderEqual(t, &got, &created)

	// Список заказов.
	code, body = call(t, http.MethodGet, "/api/v1/orders", "")
	var list handler.ListOrdersResponse
	if err := json.Unmarshal(body, &list); err != nil || code != http.StatusOK {
		t.Fatalf("list: status %d, err %v, body %s", code, err, body)
	}
	if len(list.Orders) != 1 || list.Orders[0].ID != created.ID {
		t.Fatalf("list = %+v", list.Orders)
	}

	// Смена статуса и коды ошибок.
	steps := []struct {
		name       string
		id         string
		body       string
		wantStatus int
	}{
		{"new -> processing", created.ID, `{"status":"processing"}`, http.StatusOK},
		{"processing -> new: недопустимый переход", created.ID, `{"status":"new"}`, http.StatusConflict},
		{"неизвестный статус", created.ID, `{"status":"shipped"}`, http.StatusBadRequest},
		{"processing -> completed", created.ID, `{"status":"completed"}`, http.StatusOK},
		{"конечный статус менять нельзя", created.ID, `{"status":"cancelled"}`, http.StatusConflict},
		{"заказ не найден", "00000000-0000-4000-8000-000000000000", `{"status":"processing"}`, http.StatusNotFound},
		{"id не UUID", "nope", `{"status":"processing"}`, http.StatusBadRequest},
	}
	for _, s := range steps {
		t.Run(s.name, func(t *testing.T) {
			code, body := call(t, http.MethodPatch, "/api/v1/orders/"+s.id+"/status", s.body)
			if code != s.wantStatus {
				t.Errorf("status %d, want %d, body %s", code, s.wantStatus, body)
			}
		})
	}

	code, body = call(t, http.MethodGet, "/api/v1/orders/"+created.ID+"/history", "")
	var hist handler.HistoryResponse
	if err := json.Unmarshal(body, &hist); err != nil || code != http.StatusOK {
		t.Fatalf("history: status %d, err %v, body %s", code, err, body)
	}
	want := []order.Status{order.StatusNew, order.StatusProcessing, order.StatusCompleted}
	if len(hist.History) != len(want) {
		t.Fatalf("history = %+v", hist.History)
	}
	for i, st := range want {
		if hist.History[i].Status != st {
			t.Errorf("history[%d] = %q, want %q", i, hist.History[i].Status, st)
		}
		if i > 0 && hist.History[i].ChangedAt.Before(hist.History[i-1].ChangedAt) {
			t.Errorf("history is not chronological at %d", i)
		}
	}

	// Невалидный запрос на создание не доходит до БД.
	code, _ = call(t, http.MethodPost, "/api/v1/orders", `{"items":[]}`)
	if code != http.StatusBadRequest {
		t.Errorf("create without items: status %d, want 400", code)
	}
	code, body = call(t, http.MethodGet, "/api/v1/orders", "")
	if err := json.Unmarshal(body, &list); err != nil || code != http.StatusOK || len(list.Orders) != 1 {
		t.Errorf("invalid create must not be stored: status %d, body %s", code, body)
	}
}
