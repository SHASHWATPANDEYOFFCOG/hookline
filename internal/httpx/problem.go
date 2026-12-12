// Package httpx holds HTTP plumbing shared by every handler: RFC 9457 problem details,
// strict JSON decoding, request IDs, structured access logs and panic recovery.
package httpx

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
)

const problemBase = "https://hookline.dev/errors/"

// Problem is an RFC 9457 problem details object. It also implements error, so services can
// return one and the handler layer renders it unchanged.
type Problem struct {
	Type      string            `json:"type"`
	Title     string            `json:"title"`
	Status    int               `json:"status"`
	Detail    string            `json:"detail,omitempty"`
	Instance  string            `json:"instance,omitempty"`
	RequestID string            `json:"request_id,omitempty"`
	Errors    map[string]string `json:"errors,omitempty"` // field -> message, for validation
	// RetryAfter, when > 0, is sent as a Retry-After header (seconds). Not serialised.
	RetryAfter int `json:"-"`
}

func (p *Problem) Error() string { return p.Title + ": " + p.Detail }

// NewProblem builds a problem with a stable type URI derived from slug.
func NewProblem(status int, slug, title, detail string) *Problem {
	return &Problem{Type: problemBase + slug, Title: title, Status: status, Detail: detail}
}

// Common problems. Slugs are part of the public API: never rename one.
func BadRequest(detail string) *Problem {
	return NewProblem(http.StatusBadRequest, "bad-request", "Bad request", detail)
}
func Validation(fields map[string]string) *Problem {
	p := NewProblem(http.StatusUnprocessableEntity, "validation", "Validation failed", "One or more fields are invalid.")
	p.Errors = fields
	return p
}
func Unauthorized(detail string) *Problem {
	return NewProblem(http.StatusUnauthorized, "unauthorized", "Unauthorized", detail)
}
func Forbidden(detail string) *Problem {
	return NewProblem(http.StatusForbidden, "forbidden", "Forbidden", detail)
}
func NotFound(what string) *Problem {
	return NewProblem(http.StatusNotFound, "not-found", "Not found", what+" was not found.")
}
func Conflict(slug, detail string) *Problem {
	return NewProblem(http.StatusConflict, slug, "Conflict", detail)
}
func Unavailable(detail string, retryAfter int) *Problem {
	p := NewProblem(http.StatusServiceUnavailable, "unavailable", "Service unavailable", detail)
	p.RetryAfter = retryAfter
	return p
}

// WriteProblem renders p, filling request_id and instance from the request.
func WriteProblem(w http.ResponseWriter, r *http.Request, p *Problem) {
	p.RequestID = RequestID(r.Context())
	if p.Instance == "" {
		p.Instance = r.URL.Path
	}
	if p.RetryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(p.RetryAfter))
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(p.Status)
	_ = json.NewEncoder(w).Encode(p)
}

// WriteError renders any error. Problems pass through; anything else is logged and hidden
// behind a generic 500 so internals never leak to clients.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	var p *Problem
	if errors.As(err, &p) {
		WriteProblem(w, r, p)
		return
	}
	if IsDBUnavailable(err) {
		WriteProblem(w, r, Unavailable("The database is temporarily unavailable.", 5))
		return
	}
	slog.ErrorContext(r.Context(), "unhandled error", "err", err, "path", r.URL.Path)
	WriteProblem(w, r, NewProblem(http.StatusInternalServerError, "internal", "Internal server error",
		"An unexpected error occurred. Quote the request_id when reporting it."))
}

// WriteJSON writes v as JSON with the given status.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
