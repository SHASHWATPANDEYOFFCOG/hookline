package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"syscall"

	"github.com/jackc/pgx/v5/pgconn"
)

// DecodeJSON strictly decodes a JSON body: unknown fields are rejected (spec: "reject
// unknown JSON fields on write endpoints"), the body is size-limited and must hold exactly
// one JSON value.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any, maxBytes int64) error {
	if ct := r.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(ct, "application/json") {
		return NewProblem(http.StatusUnsupportedMediaType, "unsupported-media-type", "Unsupported media type",
			"Content-Type must be application/json.")
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return decodeProblem(err)
	}
	if dec.More() {
		return BadRequest("Body must contain a single JSON object.")
	}
	if _, err := dec.Token(); err != io.EOF {
		return BadRequest("Body must contain a single JSON object.")
	}
	return nil
}

func decodeProblem(err error) *Problem {
	var syntaxErr *json.SyntaxError
	var typeErr *json.UnmarshalTypeError
	var maxErr *http.MaxBytesError
	switch {
	case errors.As(err, &maxErr):
		return NewProblem(http.StatusRequestEntityTooLarge, "payload-too-large", "Payload too large",
			fmt.Sprintf("Request body must not exceed %d bytes.", maxErr.Limit))
	case errors.As(err, &syntaxErr):
		return BadRequest(fmt.Sprintf("Malformed JSON at offset %d.", syntaxErr.Offset))
	case errors.As(err, &typeErr):
		return Validation(map[string]string{typeErr.Field: "has the wrong type, expected " + typeErr.Type.String()})
	case errors.Is(err, io.EOF):
		return BadRequest("Request body is empty.")
	case strings.HasPrefix(err.Error(), "json: unknown field "):
		field := strings.Trim(strings.TrimPrefix(err.Error(), "json: unknown field "), `"`)
		return Validation(map[string]string{field: "is not a recognised field"})
	default:
		return BadRequest("Malformed JSON body.")
	}
}

// IsDBUnavailable reports whether err means PostgreSQL could not be reached (as opposed to
// a query error). Handlers turn it into 503 + Retry-After.
func IsDBUnavailable(err error) bool {
	var netErr net.Error
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		// Class 08: connection exception; 57P01-03: admin shutdown / crash / cannot connect now.
		return strings.HasPrefix(pgErr.Code, "08") || pgErr.Code == "57P01" || pgErr.Code == "57P02" || pgErr.Code == "57P03"
	}
	if errors.As(err, &netErr) || errors.Is(err, syscall.ECONNREFUSED) {
		return true
	}
	var connErr *pgconn.ConnectError
	return errors.As(err, &connErr)
}
