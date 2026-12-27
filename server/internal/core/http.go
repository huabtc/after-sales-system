package core

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const maxBody = 1 << 20

// JSON adapts a function returning a value or an error to an HTTP handler.
func JSON(fn func(*http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, err := fn(r)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		if v == nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		write(w, http.StatusOK, v)
	}
}

func write(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Warn("write response", "err", err)
	}
}

func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	var e *Error
	var pg *pgconn.PgError
	switch {
	case errors.As(err, &e):
	case errors.Is(err, pgx.ErrNoRows):
		e = NotFound
	case errors.As(err, &pg) && pg.Code == "23505":
		e = Conflict("duplicate")
	case errors.As(err, &pg) && pg.Code == "42501":
		e = Forbidden // a row-level security check refused the write
	default:
		slog.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
		e = &Error{500, "internal", ""}
	}
	write(w, e.Status, e)
}

func Body[T any](r *http.Request) (v T, err error) {
	d := json.NewDecoder(io.LimitReader(r.Body, maxBody))
	d.DisallowUnknownFields()
	if err := d.Decode(&v); err != nil {
		return v, &Error{400, "bad_request", ""}
	}
	return v, nil
}

func PathID(r *http.Request, name string) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		return 0, NotFound
	}
	return id, nil
}

const PageSize = 50

// Page is one page of a list, with the total so a client can show page numbers.
type Page[T any] struct {
	Items []T   `json:"items"`
	Total int64 `json:"total"`
}

func Offset(r *http.Request) int {
	n, _ := strconv.Atoi(r.URL.Query().Get("page"))
	return min(max(n-1, 0), 1_000_000) * PageSize
}
