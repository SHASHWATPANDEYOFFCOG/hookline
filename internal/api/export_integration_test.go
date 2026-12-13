//go:build integration

package api_test

import (
	"encoding/csv"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/testutil"
)

func TestMessageExport(t *testing.T) {
	e := newEnv(t)
	owner := e.signup(t)
	app := setupApp(t, owner)
	for i := 0; i < 5; i++ {
		owner.must(202, "POST", "/v1/apps/"+app+"/messages", map[string]any{"event_type": "invoice.paid", "payload": map[string]any{"i": i, "note": "comma, \"quote\""}})
	}
	// 1,500 more rows so the export crosses keyset page boundaries (1,000 per page).
	testutil.MustExec(t, e.pool, `INSERT INTO messages (tenant_id, application_id, event_type, payload, created_at)
		SELECT a.tenant_id, a.id, 'invoice.voided', jsonb_build_object('bulk', g), now() - g * interval '1 second'
		FROM applications a, generate_series(1, 1500) g WHERE a.id = $1`, app)

	r := owner.must(200, "GET", "/v1/messages/export?format=ndjson", nil)
	if !strings.HasPrefix(r.header.Get("Content-Type"), "application/x-ndjson") || !strings.Contains(r.header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("headers: %v", r.header)
	}
	lines := strings.Split(strings.TrimSpace(string(r.raw)), "\n")
	if len(lines) != 1505 {
		t.Fatalf("ndjson rows = %d, want 1505", len(lines))
	}
	seen := map[string]bool{}
	for _, l := range lines {
		var m struct {
			ID      string          `json:"id"`
			Payload json.RawMessage `json:"payload"`
		}
		if err := json.Unmarshal([]byte(l), &m); err != nil || m.ID == "" || len(m.Payload) == 0 {
			t.Fatalf("bad line %q: %v", l, err)
		}
		if seen[m.ID] {
			t.Fatalf("duplicate id %s across pages", m.ID)
		}
		seen[m.ID] = true
	}

	c := owner.must(200, "GET", "/v1/messages/export?format=csv&event_type=invoice.paid", nil)
	recs, err := csv.NewReader(strings.NewReader(string(c.raw))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 6 || strings.Join(recs[0], ",") != "id,application_id,event_type,created_at,payload" {
		t.Fatalf("csv: %d records, header %v", len(recs), recs[0])
	}
	var p map[string]any
	if err := json.Unmarshal([]byte(recs[1][4]), &p); err != nil || p["note"] != `comma, "quote"` {
		t.Fatalf("payload column must round-trip through CSV quoting: %v %v", recs[1][4], err)
	}
	owner.must(422, "GET", "/v1/messages/export?format=xml", nil)

	// Trailer carries the row count (read via a raw request).
	req, _ := http.NewRequest("GET", e.srv.URL+"/v1/messages/export?event_type=invoice.paid", nil)
	req.Header.Set("Authorization", "Bearer "+owner.token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 1<<16)
	for {
		if _, err := res.Body.Read(buf); err != nil {
			break
		}
	}
	_ = res.Body.Close()
	if res.Trailer.Get("X-Hookline-Rows") != "5" || res.Trailer.Get("X-Hookline-Truncated") != "false" {
		t.Fatalf("trailers: %v", res.Trailer)
	}

	// Permissions: API keys need messages:read; publish-only keys are refused.
	writer := owner.must(201, "POST", "/v1/api-keys", map[string]any{"name": "w", "scopes": []string{"messages:write"}}).str("key")
	reader := owner.must(201, "POST", "/v1/api-keys", map[string]any{"name": "r", "scopes": []string{"messages:read"}}).str("key")
	kw, kr := e.client(), e.client()
	kw.token, kr.token = writer, reader
	kw.must(403, "GET", "/v1/messages/export", nil)
	if n := len(strings.Split(strings.TrimSpace(string(kr.must(200, "GET", "/v1/messages/export?event_type=invoice.paid", nil).raw)), "\n")); n != 5 {
		t.Fatalf("api key export rows = %d", n)
	}

	// Tenant isolation: another tenant's export is empty.
	other := e.signup(t)
	if body := strings.TrimSpace(string(other.must(200, "GET", "/v1/messages/export", nil).raw)); body != "" {
		t.Fatalf("other tenant exported data: %.80s", body)
	}
	if n := testutil.Scalar[int64](t, e.pool, "SELECT count(*) FROM audit_log WHERE action = 'messages.exported'"); n < 4 {
		t.Fatalf("exports must be audited, found %d entries", n)
	}
}
