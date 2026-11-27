// Package handler — HTTP-слой сервиса: маршруты, хендлеры и middleware.
package handler

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"order-service/docs"
)

// NewRouter собирает chi-роутер со всеми маршрутами и middleware.
// Порядок middleware: RequestID -> Logging -> Recovery, поэтому
// паника превращается в 500 и всё равно попадает в лог запроса.
func NewRouter(svc OrderService, logger *slog.Logger) http.Handler {
	h := NewOrderHandler(svc, logger)

	r := chi.NewRouter()
	r.Use(RequestID)
	r.Use(Logging(logger))
	r.Use(Recovery(logger))

	r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, CodeNotFound, "route not found")
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusMethodNotAllowed, CodeMethodNotAllowed, "method not allowed")
	})

	r.Get("/health", Health)

	r.Post("/api/v1/orders", h.Create)
	r.Get("/api/v1/orders", h.List)
	r.Get("/api/v1/orders/{id}", h.Get)
	r.Patch("/api/v1/orders/{id}/status", h.UpdateStatus)
	r.Get("/api/v1/orders/{id}/history", h.History)

	// Swagger UI и спецификация OpenAPI.
	r.Get("/swagger", func(w http.ResponseWriter, req *http.Request) {
		http.Redirect(w, req, "/swagger/", http.StatusMovedPermanently)
	})
	r.Get("/swagger/", docs.UIHandler)
	r.Get("/swagger/openapi.yaml", docs.SpecHandler)

	return r
}
