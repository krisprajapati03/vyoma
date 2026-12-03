// Package httpx holds small JSON helpers shared by all handlers.
package httpx

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type errBody struct {
	Error string `json:"error"`
}

func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func Error(w http.ResponseWriter, status int, msg string) {
	JSON(w, status, errBody{Error: msg})
}

// Fail maps a database error to a clean HTTP answer. Details are logged, never sent to the client.
func Fail(w http.ResponseWriter, err error) {
	var pe *pgconn.PgError
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		Error(w, http.StatusNotFound, "not found")
	case errors.As(err, &pe) && pe.Code == "22P02", errors.As(err, &pe) && pe.Code == "22003":
		// a text that is not a valid id (or a number too large) reached a bigint column
		Error(w, http.StatusBadRequest, "invalid id")
	case errors.As(err, &pe) && pe.Code == "23505":
		Error(w, http.StatusConflict, "this already exists")
	case errors.As(err, &pe) && pe.Code == "23503":
		Error(w, http.StatusConflict, "it is still in use by other records")
	default:
		log.Printf("internal error: %v", err)
		Error(w, http.StatusInternalServerError, "server error")
	}
}

// IsID reports whether s is a valid record id: a positive whole number that fits a bigint (no sign, no leading zero).
// Ids travel as strings in the API ("12"), so large numbers can never lose digits in JavaScript.
func IsID(s string) bool {
	if len(s) == 0 || len(s) > 19 || s[0] == '0' {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	_, err := strconv.ParseInt(s, 10, 64)
	return err == nil
}

// ID reads an id path parameter; writes a 400 and returns false when it is not valid.
func ID(w http.ResponseWriter, r *http.Request, name string) (string, bool) {
	v := chi.URLParam(r, name)
	if !IsID(v) {
		Error(w, http.StatusBadRequest, "invalid id")
		return "", false
	}
	return v, true
}

// Decode reads a JSON body (max 1MB) and rejects unknown fields.
func Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		Error(w, http.StatusBadRequest, "invalid request body")
		return false
	}
	return true
}
