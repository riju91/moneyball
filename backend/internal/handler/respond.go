package handler

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"moneyball/backend/internal/domain"
)

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

func writeError(w http.ResponseWriter, log *slog.Logger, err error) {
	var ve *domain.ValidationError
	switch {
	case errors.As(err, &ve):
		writeJSON(w, http.StatusBadRequest, errorBody{errorDetail{"VALIDATION_ERROR", "validation failed", ve.Fields}})
	case errors.Is(err, domain.ErrNoAccount):
		writeJSON(w, http.StatusConflict, errorBody{errorDetail{Code: "ACCOUNT_REQUIRED", Message: "select an account to work in first"}})
	case errors.Is(err, domain.ErrForbidden):
		writeJSON(w, http.StatusForbidden, errorBody{errorDetail{Code: "FORBIDDEN", Message: "you are not allowed to do this"}})
	case errors.Is(err, domain.ErrNotFound):
		writeJSON(w, http.StatusNotFound, errorBody{errorDetail{Code: "NOT_FOUND", Message: "resource not found"}})
	case errors.Is(err, domain.ErrConflict):
		var ce *domain.ConflictError
		if errors.As(err, &ce) {
			writeJSON(w, http.StatusConflict, errorBody{errorDetail{Code: "CONFLICT", Message: ce.Msg}})
			return
		}
		writeJSON(w, http.StatusConflict, errorBody{errorDetail{Code: "CONFLICT", Message: "operation conflicts with existing data (duplicate name or resource in use)"}})
	default:
		log.Error("internal error", "err", err)
		writeJSON(w, http.StatusInternalServerError, errorBody{errorDetail{Code: "INTERNAL", Message: "internal server error"}})
	}
}

func badRequest(w http.ResponseWriter, msg string) {
	writeJSON(w, http.StatusBadRequest, errorBody{errorDetail{Code: "BAD_REQUEST", Message: msg}})
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		badRequest(w, "invalid JSON body: "+err.Error())
		return false
	}
	return true
}
