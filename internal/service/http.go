package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"geo-by-alpha/internal/contract"
)

type Index interface {
	Search(context.Context, contract.SearchRequest) ([]contract.Place, error)
	Place(context.Context, int64, string) (contract.Place, error)
	Ready(context.Context) error
	Metadata() contract.Metadata
}
type handler struct {
	index   Index
	timeout time.Duration
}

func NewHandler(index Index, timeout time.Duration) http.Handler { return &handler{index, timeout} }
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func writeError(w http.ResponseWriter, err error) {
	status, code := http.StatusInternalServerError, "internal_error"
	switch {
	case errors.Is(err, contract.ErrInvalidRequest):
		status, code = 400, "invalid_request"
	case errors.Is(err, contract.ErrNotFound):
		status, code = 404, "not_found"
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		status, code = 503, "unavailable"
	}
	writeJSON(w, status, map[string]string{"code": code})
}
func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		writeJSON(w, 405, map[string]string{"code": "method_not_allowed"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()
	switch {
	case r.URL.Path == "/v1/search":
		q := r.URL.Query()
		limit := 0
		if values, ok := q["limit"]; ok {
			if len(values) != 1 {
				writeError(w, contract.ErrInvalidRequest)
				return
			}
			n, err := strconv.Atoi(values[0])
			if err != nil || n <= 0 {
				writeError(w, contract.ErrInvalidRequest)
				return
			}
			limit = n
		}
		places, err := h.index.Search(ctx, contract.SearchRequest{Query: q.Get("q"), Language: q.Get("lang"), Country: q.Get("country"), Limit: limit})
		if err != nil {
			writeError(w, err)
			return
		}
		if places == nil {
			places = []contract.Place{}
		}
		writeJSON(w, 200, struct {
			Results []contract.Place `json:"results"`
		}{places})
	case strings.HasPrefix(r.URL.Path, "/v1/places/"):
		id, err := strconv.ParseInt(strings.TrimPrefix(r.URL.Path, "/v1/places/"), 10, 64)
		if err != nil || id <= 0 {
			writeError(w, contract.ErrInvalidRequest)
			return
		}
		p, err := h.index.Place(ctx, id, r.URL.Query().Get("lang"))
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, 200, p)
	case r.URL.Path == "/healthz":
		if err := h.index.Ready(ctx); err != nil {
			writeJSON(w, 503, map[string]string{"code": "unavailable"})
			return
		}
		writeJSON(w, 200, map[string]string{"status": "ok"})
	case r.URL.Path == "/v1/meta":
		writeJSON(w, 200, h.index.Metadata())
	default:
		writeError(w, contract.ErrNotFound)
	}
}
