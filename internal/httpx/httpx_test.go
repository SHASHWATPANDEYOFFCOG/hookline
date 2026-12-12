package httpx

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type sample struct {
	Name string `json:"name"`
	N    int    `json:"n"`
}

func decode(body string, limit int64) error {
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	var s sample
	return DecodeJSON(httptest.NewRecorder(), r, &s, limit)
}

func TestDecodeJSON(t *testing.T) {
	cases := []struct {
		name   string
		body   string
		status int // 0 = success
	}{
		{"valid", `{"name":"a","n":1}`, 0},
		{"unknown field", `{"name":"a","extra":1}`, 422},
		{"wrong type", `{"n":"x"}`, 422},
		{"malformed", `{"name":`, 400},
		{"empty", ``, 400},
		{"two objects", `{"n":1}{"n":2}`, 400},
		{"too large", `{"name":"` + strings.Repeat("x", 200) + `"}`, 413},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := decode(tc.body, 100)
			if tc.status == 0 {
				if err != nil {
					t.Fatalf("unexpected error %v", err)
				}
				return
			}
			var p *Problem
			if !errors.As(err, &p) || p.Status != tc.status {
				t.Fatalf("want status %d, got %v", tc.status, err)
			}
		})
	}
}

func TestProblemRendering(t *testing.T) {
	h := Chain(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		WriteError(w, r, Unavailable("db down", 7))
	}), WithRequestID)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))
	if rec.Code != 503 || rec.Header().Get("Retry-After") != "7" {
		t.Fatalf("got %d retry-after=%q", rec.Code, rec.Header().Get("Retry-After"))
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("content-type %q", ct)
	}
	var p map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &p)
	for _, k := range []string{"type", "title", "status", "detail", "instance", "request_id"} {
		if _, ok := p[k]; !ok {
			t.Errorf("problem missing %q: %v", k, p)
		}
	}
}

func TestUnknownErrorsAreHidden(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteError(rec, httptest.NewRequest(http.MethodGet, "/", nil), errors.New("pq: secret internals"))
	if rec.Code != 500 || strings.Contains(rec.Body.String(), "secret internals") {
		t.Fatalf("internal error leaked: %d %s", rec.Code, rec.Body.String())
	}
}

func TestRecover(t *testing.T) {
	h := Chain(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }), WithRequestID, Recover)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != 500 {
		t.Fatalf("want 500, got %d", rec.Code)
	}
}

func TestRequestIDValidation(t *testing.T) {
	h := WithRequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("X-Request-ID", "bad id with spaces <script>")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	if got := rec.Header().Get("X-Request-ID"); !strings.HasPrefix(got, "req_") {
		t.Fatalf("unsafe inbound request id was echoed: %q", got)
	}
}
