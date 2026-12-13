package handler

import (
	"encoding/json"
	"errors"
	"net/http"

	"order-service/internal/order"
)

// Машиночитаемые коды ошибок единого контракта.
const (
	CodeInvalidJSON             = "INVALID_JSON"
	CodeValidation              = "VALIDATION_ERROR"
	CodeOrderNotFound           = "ORDER_NOT_FOUND"
	CodeInvalidStatusTransition = "INVALID_STATUS_TRANSITION"
	CodeOrderAlreadyExists      = "ORDER_ALREADY_EXISTS"
	CodeNotFound                = "NOT_FOUND"
	CodeMethodNotAllowed        = "METHOD_NOT_ALLOWED"
	CodeInternal                = "INTERNAL_ERROR"
)

// ErrorResponse — единый формат ошибки.
type ErrorResponse struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, ErrorResponse{Error: message, Code: code})
}

// mapError переводит доменную ошибку в HTTP-статус, код и безопасное сообщение.
// Неизвестные ошибки превращаются в 500 без внутренних деталей.
func mapError(err error) (status int, code, message string) {
	var vErr *order.ValidationError
	switch {
	case errors.As(err, &vErr):
		return http.StatusBadRequest, CodeValidation, vErr.Error()
	case errors.Is(err, order.ErrNotFound):
		return http.StatusNotFound, CodeOrderNotFound, order.ErrNotFound.Error()
	case errors.Is(err, order.ErrInvalidStatusTransition):
		return http.StatusConflict, CodeInvalidStatusTransition, order.ErrInvalidStatusTransition.Error()
	case errors.Is(err, order.ErrAlreadyExists):
		return http.StatusConflict, CodeOrderAlreadyExists, order.ErrAlreadyExists.Error()
	default:
		return http.StatusInternalServerError, CodeInternal, "internal server error"
	}
}
