//go:build integration

package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/api"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/auth"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/breaker"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/config"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/crypto"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/endpoints"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/messages"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/ratelimit"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/ssrf"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/testutil"
)

type env struct {
	t    *testing.T
	pool *pgxpool.Pool
	srv  *httptest.Server
}

func newEnv(t *testing.T, mutate ...func(*config.Config, *api.Deps)) *env {
	t.Helper()
	pool := testutil.NewDB(t)
	cfg := &config.Config{Env: "test", JWTSigningKey: bytes.Repeat([]byte("j"), 32),
		MasterKeys: map[int][]byte{1: bytes.Repeat([]byte("m"), 32)}, MasterKeyVer: 1,
		APIKeyRatePerSec: 1000, APIKeyBurst: 1000}
	kek, _ := crypto.NewLocalKEK(cfg.MasterKeys, 1)
	deps := api.Deps{Pool: pool, Signer: auth.NewSigner(cfg.JWTSigningKey), Secrets: endpoints.NewSecrets(crypto.NewEnvelope(kek)),
		Messages: messages.NewService(pool), Limiter: ratelimit.NewLocal(), Breaker: breaker.NewLocal(breaker.Defaults),
		SSRF: ssrf.Policy{AllowHTTP: true, AllowPrivate: true, AllowAnyPort: true}, Cfg: cfg,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	for _, m := range mutate {
		m(cfg, &deps)
	}
	srv := httptest.NewServer(api.New(deps).Handler())
	t.Cleanup(srv.Close)
	return &env{t: t, pool: pool, srv: srv}
}

type client struct {
	e     *env
	token string
	hc    *http.Client
}

func (e *env) client() *client {
	jar, _ := cookiejar.New(nil)
	return &client{e: e, hc: &http.Client{Jar: jar, Transport: contractTransport{t: e.t, base: http.DefaultTransport}}}
}

type resp struct {
	code   int
	header http.Header
	body   map[string]any
	raw    []byte
}

func (c *client) do(method, path string, body any, hdr ...string) resp {
	c.e.t.Helper()
	var rd io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		rd = strings.NewReader(b)
	default:
		j, _ := json.Marshal(b)
		rd = bytes.NewReader(j)
	}
	req, _ := http.NewRequest(method, c.e.srv.URL+path, rd)
	if rd != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	r, err := c.hc.Do(req)
	if err != nil {
		c.e.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = r.Body.Close() }()
	raw, _ := io.ReadAll(r.Body)
	out := resp{code: r.StatusCode, header: r.Header, raw: raw}
	_ = json.Unmarshal(raw, &out.body)
	return out
}

func (c *client) must(want int, method, path string, body any, hdr ...string) resp {
	c.e.t.Helper()
	r := c.do(method, path, body, hdr...)
	if r.code != want {
		c.e.t.Fatalf("%s %s: status %d want %d: %s", method, path, r.code, want, r.raw)
	}
	return r
}

func (r resp) str(k string) string { s, _ := r.body[k].(string); return s }

var userSeq int

func (e *env) signup(t *testing.T) *client {
	t.Helper()
	userSeq++
	c := e.client()
	r := c.must(201, "POST", "/v1/auth/signup", map[string]any{
		"email": fmt.Sprintf("user%d@example.com", userSeq), "password": "correct-horse-1", "tenant_name": fmt.Sprintf("Tenant %d", userSeq)})
	c.token = r.str("access_token")
	return c
}

func csrf(c *client, base string) string {
	u, _ := http.NewRequest("GET", base+"/", nil)
	for _, ck := range c.hc.Jar.Cookies(u.URL) {
		if ck.Name == "hl_csrf" {
			return ck.Value
		}
	}
	return ""
}

func TestAuthFlowAndRefreshReuse(t *testing.T) {
	e := newEnv(t)
	c := e.client()
	r := c.must(201, "POST", "/v1/auth/signup", map[string]any{"email": "Owner@Example.com", "password": "correct-horse-1", "tenant_name": "Acme"})
	c.token = r.str("access_token")
	if tenant := r.body["tenant"].(map[string]any); tenant["role"] != "owner" {
		t.Fatalf("signup must make the user owner: %v", tenant)
	}
	me := c.must(200, "GET", "/v1/me", nil)
	if me.body["user"].(map[string]any)["email"] != "owner@example.com" {
		t.Fatalf("email should be normalised: %s", me.raw)
	}
	c.must(409, "POST", "/v1/auth/signup", map[string]any{"email": "owner@example.com", "password": "correct-horse-1", "tenant_name": "Dup"})
	c.must(422, "POST", "/v1/auth/signup", map[string]any{"email": "bad", "password": "short", "tenant_name": ""})
	c.must(422, "POST", "/v1/auth/signup", map[string]any{"email": "x@example.com", "password": "correct-horse-1", "tenant_name": "x", "admin": true})

	login := e.client()
	login.must(401, "POST", "/v1/auth/login", map[string]any{"email": "owner@example.com", "password": "wrong-password"})
	login.must(401, "POST", "/v1/auth/login", map[string]any{"email": "nobody@example.com", "password": "wrong-password"})
	lr := login.must(200, "POST", "/v1/auth/login", map[string]any{"email": "owner@example.com", "password": "correct-horse-1"})
	if lr.str("access_token") == "" {
		t.Fatal("no access token")
	}

	// Refresh without CSRF header is refused.
	login.must(403, "POST", "/v1/auth/refresh", nil)
	// Capture the first refresh cookie so we can replay it later.
	u, _ := http.NewRequest("GET", e.srv.URL+"/v1/auth/refresh", nil)
	var first *http.Cookie
	for _, ck := range login.hc.Jar.Cookies(u.URL) {
		if ck.Name == "hl_refresh" {
			first = ck
		}
	}
	rr := login.must(200, "POST", "/v1/auth/refresh", nil, "X-CSRF-Token", csrf(login, e.srv.URL))
	if rr.str("access_token") == "" {
		t.Fatal("refresh returned no token")
	}
	// The rotated (second) token works once more.
	login.must(200, "POST", "/v1/auth/refresh", nil, "X-CSRF-Token", csrf(login, e.srv.URL))

	// Replaying the first (revoked) token revokes the whole family.
	thief := e.client()
	thief.hc.Jar.SetCookies(u.URL, []*http.Cookie{first, {Name: "hl_csrf", Value: "t", Path: "/"}})
	thief.must(401, "POST", "/v1/auth/refresh", nil, "X-CSRF-Token", "t")
	login.must(401, "POST", "/v1/auth/refresh", nil, "X-CSRF-Token", csrf(login, e.srv.URL))
	revoked := testutil.Scalar[int64](t, e.pool, "SELECT count(*) FROM refresh_tokens WHERE revoked_at IS NULL")
	if revoked != 1 { // only the signup session's token is still live
		t.Fatalf("expected the reused family to be fully revoked, %d live tokens remain", revoked)
	}

	// Logout revokes server-side, not just in the browser: replaying the pre-logout cookies fails.
	saved := c.hc.Jar.Cookies(u.URL)
	savedCSRF := csrf(c, e.srv.URL)
	c.must(204, "POST", "/v1/auth/logout", nil, "X-CSRF-Token", savedCSRF)
	if csrf(c, e.srv.URL) != "" {
		t.Fatal("logout must clear cookies")
	}
	replay := e.client()
	replay.hc.Jar.SetCookies(u.URL, append(saved, &http.Cookie{Name: "hl_csrf", Value: savedCSRF, Path: "/"}))
	replay.must(401, "POST", "/v1/auth/refresh", nil, "X-CSRF-Token", savedCSRF)

	// Garbage tokens.
	bad := e.client()
	bad.token = "not-a-jwt"
	if r := bad.do("GET", "/v1/me", nil); r.code != 401 || r.header.Get("WWW-Authenticate") == "" {
		t.Fatalf("bad token: %d %v", r.code, r.header)
	}
}

func setupApp(t *testing.T, c *client) (appID string) {
	t.Helper()
	c.must(201, "POST", "/v1/event-types", map[string]any{"name": "invoice.paid"})
	c.must(201, "POST", "/v1/event-types", map[string]any{"name": "invoice.voided"})
	return c.must(201, "POST", "/v1/apps", map[string]any{"name": "Billing"}).str("id")
}

func TestIdempotentIngestAndFanOut(t *testing.T) {
	e := newEnv(t)
	c := e.signup(t)
	app := setupApp(t, c)
	ep := func(body map[string]any) string {
		return c.must(201, "POST", "/v1/apps/"+app+"/endpoints", body).str("id")
	}
	ep(map[string]any{"url": "http://127.0.0.1:9/a"})                                                  // all events
	ep(map[string]any{"url": "http://127.0.0.1:9/b", "event_type_filter": []string{"invoice.paid"}})   // matches
	ep(map[string]any{"url": "http://127.0.0.1:9/c", "event_type_filter": []string{"invoice.voided"}}) // filtered out
	disabled := ep(map[string]any{"url": "http://127.0.0.1:9/d"})
	testutil.MustExec(t, e.pool, "UPDATE endpoints SET status='disabled' WHERE id=$1", disabled)
	paused := ep(map[string]any{"url": "http://127.0.0.1:9/e"})
	c.must(200, "POST", "/v1/apps/"+app+"/endpoints/"+paused+"/pause", nil)

	body := map[string]any{"event_type": "invoice.paid", "payload": map[string]any{"invoice_id": "inv_123", "amount": 4999}}
	r1 := c.must(202, "POST", "/v1/apps/"+app+"/messages", body, "Idempotency-Key", "order-7781-paid")
	if got := r1.body["tasks_created"].(float64); got != 3 { // a, b, paused e
		t.Fatalf("tasks_created = %v, want 3 (all-events + matching filter + paused; not filtered, not disabled)", got)
	}
	// Same key, same logical body (different key order and whitespace) -> 200 replay.
	r2 := c.must(200, "POST", "/v1/apps/"+app+"/messages",
		`{ "payload": {"amount":4999, "invoice_id":"inv_123"}, "event_type":"invoice.paid" }`, "Idempotency-Key", "order-7781-paid")
	if r2.header.Get("Idempotent-Replayed") != "true" || r2.str("id") != r1.str("id") || r2.body["tasks_created"] != r1.body["tasks_created"] {
		t.Fatalf("replay must return the original response: %s vs %s", r2.raw, r1.raw)
	}
	// Same key, different body -> 422.
	r3 := c.must(422, "POST", "/v1/apps/"+app+"/messages",
		map[string]any{"event_type": "invoice.paid", "payload": map[string]any{"amount": 1}}, "Idempotency-Key", "order-7781-paid")
	if !strings.HasSuffix(r3.str("type"), "/idempotency-conflict") {
		t.Fatalf("wrong problem type: %s", r3.raw)
	}
	if n := testutil.Scalar[int64](t, e.pool, "SELECT count(*) FROM messages"); n != 1 {
		t.Fatalf("duplicate publishes must not create messages, have %d", n)
	}
	if n := testutil.Scalar[int64](t, e.pool, "SELECT count(*) FROM delivery_tasks"); n != 3 {
		t.Fatalf("want 3 tasks, have %d", n)
	}
	// Unknown event type -> 422; oversize payload -> 413; malformed -> 400.
	c.must(422, "POST", "/v1/apps/"+app+"/messages", map[string]any{"event_type": "nope", "payload": map[string]any{}})
	big := `{"event_type":"invoice.paid","payload":{"x":"` + strings.Repeat("a", 300*1024) + `"}}`
	c.must(413, "POST", "/v1/apps/"+app+"/messages", big)
	c.must(400, "POST", "/v1/apps/"+app+"/messages", `{"event_type":`)

	// Message detail shows the fan-out.
	msg := c.must(200, "GET", "/v1/messages/"+r1.str("id"), nil)
	if len(msg.body["tasks"].([]any)) != 3 || msg.str("webhook_id") != "msg_"+r1.str("id") {
		t.Fatalf("message detail: %s", msg.raw)
	}
	// Listing with keyset pagination.
	for i := 0; i < 4; i++ {
		c.must(202, "POST", "/v1/apps/"+app+"/messages", map[string]any{"event_type": "invoice.voided", "payload": map[string]any{"i": i}})
	}
	p1 := c.must(200, "GET", "/v1/apps/"+app+"/messages?limit=2", nil)
	cur := p1.str("next_cursor")
	p2 := c.must(200, "GET", "/v1/apps/"+app+"/messages?limit=2&cursor="+cur, nil)
	p3 := c.must(200, "GET", "/v1/apps/"+app+"/messages?limit=2&cursor="+p2.str("next_cursor"), nil)
	seen := map[string]bool{}
	for _, p := range []resp{p1, p2, p3} {
		for _, m := range p.body["data"].([]any) {
			seen[m.(map[string]any)["id"].(string)] = true
		}
	}
	if len(seen) != 5 || p3.str("next_cursor") != "" {
		t.Fatalf("pagination returned %d distinct messages (want 5), last cursor %q", len(seen), p3.str("next_cursor"))
	}
	f := c.must(200, "GET", "/v1/messages?event_type=invoice.paid", nil)
	if len(f.body["data"].([]any)) != 1 {
		t.Fatalf("event_type filter: %s", f.raw)
	}
}

func TestCrossTenantIsolation(t *testing.T) {
	e := newEnv(t)
	a := e.signup(t)
	b := e.signup(t)
	app := setupApp(t, a)
	ep := a.must(201, "POST", "/v1/apps/"+app+"/endpoints", map[string]any{"url": "http://127.0.0.1:9/x"}).str("id")
	msg := a.must(202, "POST", "/v1/apps/"+app+"/messages", map[string]any{"event_type": "invoice.paid", "payload": map[string]any{}}).str("id")
	job := a.must(202, "POST", "/v1/apps/"+app+"/endpoints/"+ep+"/replay", map[string]any{
		"since": "2026-01-01T00:00:00Z", "until": "2026-01-02T00:00:00Z", "statuses": []string{"dead"}}).str("id")

	for _, path := range []string{
		"/v1/apps/" + app, "/v1/apps/" + app + "/endpoints", "/v1/apps/" + app + "/endpoints/" + ep,
		"/v1/apps/" + app + "/endpoints/" + ep + "/stats", "/v1/messages/" + msg, "/v1/messages/" + msg + "/attempts",
		"/v1/endpoints/" + ep + "/attempts", "/v1/replay-jobs/" + job, "/v1/apps/" + app + "/messages",
	} {
		if r := b.do("GET", path, nil); r.code != 404 {
			t.Errorf("tenant B read %s: status %d, want 404 (%s)", path, r.code, r.raw)
		}
	}
	for _, w := range []struct{ m, p string }{
		{"PATCH", "/v1/apps/" + app}, {"DELETE", "/v1/apps/" + app},
		{"POST", "/v1/apps/" + app + "/endpoints/" + ep + "/pause"}, {"GET", "/v1/apps/" + app + "/endpoints/" + ep + "/secret"},
		{"POST", "/v1/apps/" + app + "/endpoints/" + ep + "/rotate-secret"},
	} {
		var body any
		if w.m == "PATCH" {
			body = map[string]any{"name": "pwned"}
		}
		if r := b.do(w.m, w.p, body); r.code != 404 {
			t.Errorf("tenant B %s %s: status %d, want 404", w.m, w.p, r.code)
		}
	}
	if r := b.do("POST", "/v1/apps/"+app+"/messages", map[string]any{"event_type": "invoice.paid", "payload": map[string]any{}}); r.code != 404 {
		t.Errorf("tenant B publish into A's app: %d", r.code)
	}
	if n := len(b.must(200, "GET", "/v1/messages", nil).body["data"].([]any)); n != 0 {
		t.Errorf("tenant B sees %d of A's messages", n)
	}
	if n := len(b.must(200, "GET", "/v1/apps", nil).body["data"].([]any)); n != 0 {
		t.Errorf("tenant B sees %d of A's apps", n)
	}
}

func TestRBACAndMembers(t *testing.T) {
	e := newEnv(t)
	owner := e.signup(t)
	viewer := e.signup(t) // has their own tenant; we add them to owner's tenant as viewer
	vEmail := viewer.must(200, "GET", "/v1/me", nil).body["user"].(map[string]any)["email"].(string)
	ownerTenant := owner.must(200, "GET", "/v1/me", nil).str("tenant_id")
	owner.must(201, "POST", "/v1/members", map[string]any{"email": vEmail, "role": "viewer"})
	owner.must(409, "POST", "/v1/members", map[string]any{"email": vEmail, "role": "viewer"})
	owner.must(422, "POST", "/v1/members", map[string]any{"email": "ghost@example.com", "role": "viewer"})
	owner.must(422, "POST", "/v1/members", map[string]any{"email": vEmail, "role": "god"})
	sw := viewer.must(200, "POST", "/v1/auth/switch-tenant", map[string]any{"tenant_id": ownerTenant})
	viewer.token = sw.str("access_token")

	app := setupApp(t, owner)
	viewer.must(200, "GET", "/v1/apps", nil)
	viewer.must(200, "GET", "/v1/apps/"+app, nil)
	viewer.must(403, "POST", "/v1/apps", map[string]any{"name": "x"})
	viewer.must(403, "GET", "/v1/api-keys", nil)
	viewer.must(403, "GET", "/v1/members", nil)
	viewer.must(403, "GET", "/v1/audit-log", nil)

	members := owner.must(200, "GET", "/v1/members", nil).body["data"].([]any)
	var ownerID, viewerID string
	for _, m := range members {
		mm := m.(map[string]any)
		if mm["role"] == "owner" {
			ownerID = mm["user_id"].(string)
		} else {
			viewerID = mm["user_id"].(string)
		}
	}
	// Promote to developer: can now write config immediately (role read per request).
	owner.must(200, "PATCH", "/v1/members/"+viewerID, map[string]any{"role": "developer"})
	viewer.must(201, "POST", "/v1/apps", map[string]any{"name": "dev app"})
	viewer.must(403, "POST", "/v1/api-keys", map[string]any{"name": "k", "scopes": []string{"messages:write"}})
	// Last owner cannot be demoted or removed.
	owner.must(409, "PATCH", "/v1/members/"+ownerID, map[string]any{"role": "admin"})
	owner.must(409, "DELETE", "/v1/members/"+ownerID, nil)
	// Removing the member revokes access at once, even with a valid JWT.
	owner.must(204, "DELETE", "/v1/members/"+viewerID, nil)
	viewer.must(401, "GET", "/v1/apps", nil)
	// The audit log recorded it all.
	audit := owner.must(200, "GET", "/v1/audit-log?limit=100", nil).body["data"].([]any)
	actions := map[string]bool{}
	for _, a := range audit {
		actions[a.(map[string]any)["action"].(string)] = true
	}
	for _, want := range []string{"member.added", "member.role_changed", "member.removed", "app.created", "tenant.created"} {
		if !actions[want] {
			t.Errorf("audit log missing %s", want)
		}
	}
}

func TestAPIKeys(t *testing.T) {
	e := newEnv(t, func(c *config.Config, _ *api.Deps) { c.APIKeyRatePerSec, c.APIKeyBurst = 1, 4 })
	owner := e.signup(t)
	app := setupApp(t, owner)
	created := owner.must(201, "POST", "/v1/api-keys", map[string]any{"name": "producer", "scopes": []string{"messages:write"}})
	key := created.str("key")
	if !strings.HasPrefix(key, "hl_live_") {
		t.Fatalf("key format: %q", key)
	}
	list := owner.must(200, "GET", "/v1/api-keys", nil)
	if strings.Contains(string(list.raw), key) || strings.Contains(string(list.raw), "key_hash") {
		t.Fatal("key secret or hash leaked in list")
	}
	if n := testutil.Scalar[int64](t, e.pool, "SELECT count(*) FROM api_keys WHERE key_hash = sha256($1::bytea)", []byte(key)); n != 1 {
		t.Fatal("API key must be stored as SHA-256")
	}
	owner.must(422, "POST", "/v1/api-keys", map[string]any{"name": "x", "scopes": []string{"root"}})

	k := e.client()
	k.token = key
	r := k.must(202, "POST", "/v1/apps/"+app+"/messages", map[string]any{"event_type": "invoice.paid", "payload": map[string]any{"a": 1}})
	if r.header.Get("RateLimit-Limit") != "4" || r.header.Get("RateLimit-Remaining") == "" || r.header.Get("RateLimit-Reset") == "" {
		t.Fatalf("missing RateLimit headers: %v", r.header)
	}
	k.must(403, "GET", "/v1/apps", nil) // scope config:read missing
	k.must(403, "GET", "/v1/me", nil)   // dashboard-only route
	k.must(403, "POST", "/v1/api-keys", map[string]any{"name": "x", "scopes": []string{"messages:write"}})
	r = k.do("POST", "/v1/apps/"+app+"/messages", map[string]any{"event_type": "invoice.paid", "payload": map[string]any{}})
	if r.code != 429 || r.header.Get("Retry-After") == "" {
		t.Fatalf("burst of 4 exhausted (403s still spend tokens: limits run before authorisation): want 429 with Retry-After, got %d %v", r.code, r.header)
	}
	wrong := e.client()
	wrong.token = key[:len(key)-2] + "xx"
	wrong.must(401, "GET", "/v1/messages", nil)

	owner.must(204, "DELETE", "/v1/api-keys/"+created.str("id"), nil)
	k.must(401, "POST", "/v1/apps/"+app+"/messages", map[string]any{"event_type": "invoice.paid", "payload": map[string]any{}})
}

func TestEndpointSecretsAndSSRF(t *testing.T) {
	prod := newEnv(t, func(_ *config.Config, d *api.Deps) { d.SSRF = ssrf.Policy{} })
	c := prod.signup(t)
	app := setupApp(t, c)
	for _, u := range []string{"http://1.1.1.1/x", "https://127.0.0.1/x", "https://169.254.169.254/latest", "https://[::1]/x",
		"https://10.1.2.3/x", "https://localhost/x", "https://1.1.1.1:8443/x", "ftp://1.1.1.1/x"} {
		r := c.do("POST", "/v1/apps/"+app+"/endpoints", map[string]any{"url": u})
		if r.code != 422 {
			t.Errorf("url %s accepted (%d)", u, r.code)
		}
	}
	ep := c.must(201, "POST", "/v1/apps/"+app+"/endpoints", map[string]any{"url": "https://1.1.1.1/hooks", "rate_limit_per_sec": 5}).str("id")
	base := "/v1/apps/" + app + "/endpoints/" + ep
	c.must(422, "PATCH", base, map[string]any{"rate_limit_per_sec": 5000})
	c.must(422, "PATCH", base, map[string]any{"event_type_filter": []string{"ghost.event"}})
	up := c.must(200, "PATCH", base, map[string]any{"event_type_filter": []string{"invoice.paid"}})
	if f := up.body["event_type_filter"].([]any); len(f) != 1 {
		t.Fatalf("filter not saved: %s", up.raw)
	}
	cleared := c.must(200, "PATCH", base, map[string]any{"event_type_filter": nil})
	if cleared.body["event_type_filter"] != nil {
		t.Fatalf("null must clear the filter: %s", cleared.raw)
	}

	s1 := c.must(200, "GET", base+"/secret", nil).str("secret")
	if !strings.HasPrefix(s1, "whsec_") {
		t.Fatalf("secret format %q", s1)
	}
	stored := testutil.Scalar[int64](t, prod.pool, "SELECT count(*) FROM endpoint_secrets WHERE position($1::bytea in ciphertext) > 0", []byte(s1))
	if stored != 0 {
		t.Fatal("plaintext secret found in ciphertext")
	}
	rot := c.must(200, "POST", base+"/rotate-secret", nil)
	s2 := rot.str("secret")
	if s2 == s1 || rot.str("previous_secret_expires_at") == "" {
		t.Fatalf("rotation: %s", rot.raw)
	}
	reveal := c.must(200, "GET", base+"/secret", nil)
	if reveal.str("secret") != s2 || len(reveal.body["previous"].([]any)) != 1 {
		t.Fatalf("after rotation the new secret is current and the old one still valid: %s", reveal.raw)
	}
	n := testutil.Scalar[int64](t, prod.pool, "SELECT count(*) FROM audit_log WHERE action='endpoint.secret_revealed' AND target_id=$1", ep)
	if n != 2 {
		t.Fatalf("secret reveals must be audited, found %d", n)
	}
	// Pause/resume/test.
	c.must(200, "POST", base+"/pause", nil)
	st := c.must(200, "GET", base, nil)
	if st.str("status") != "paused" {
		t.Fatalf("pause: %s", st.raw)
	}
	c.must(200, "POST", base+"/resume", nil)
	tr := c.must(202, "POST", base+"/test", nil)
	if tr.str("message_id") == "" {
		t.Fatalf("test event: %s", tr.raw)
	}
	stats := c.must(200, "GET", base+"/stats?window=1h", nil)
	if stats.body["tasks"].(map[string]any)["pending"].(float64) != 1 {
		t.Fatalf("stats: %s", stats.raw)
	}
	c.must(422, "GET", base+"/stats?window=99y", nil)
	c.must(204, "DELETE", base, nil)
	c.must(404, "GET", base, nil)
}

func TestProblemDetailsAndHealth(t *testing.T) {
	e := newEnv(t)
	c := e.client()
	r := c.must(404, "GET", "/v1/does-not-exist", nil)
	for _, k := range []string{"type", "title", "status", "instance", "request_id"} {
		if _, ok := r.body[k]; !ok {
			t.Errorf("problem missing %s: %s", k, r.raw)
		}
	}
	if r.header.Get("Content-Type") != "application/problem+json" {
		t.Errorf("content-type %q", r.header.Get("Content-Type"))
	}
	c.must(401, "GET", "/v1/apps", nil)
	c.must(200, "GET", "/healthz", nil)
	ready := c.must(200, "GET", "/readyz", nil)
	if ready.body["checks"].(map[string]any)["postgres"] != "ok" {
		t.Fatalf("readyz: %s", ready.raw)
	}
	_ = context.Background
}
