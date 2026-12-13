//go:build integration

package api_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/testutil"
)

func TestAnalyticsAndIncidents(t *testing.T) {
	e := newEnv(t)
	owner := e.signup(t)
	app := setupApp(t, owner)
	good := owner.must(201, "POST", "/v1/apps/"+app+"/endpoints", map[string]any{"url": "http://127.0.0.1:9/good"}).str("id")
	bad := owner.must(201, "POST", "/v1/apps/"+app+"/endpoints", map[string]any{"url": "http://127.0.0.1:9/bad"}).str("id")
	// Known attempts: good 3/3 success; bad 1 success + 3 failures.
	ins := `INSERT INTO delivery_attempts (task_id, tenant_id, endpoint_id, attempt_no, started_at, duration_ms, outcome)
		SELECT gen_random_uuid(), e.tenant_id, e.id, 1, now() - interval '1 minute', $2, $3::attempt_outcome FROM endpoints e WHERE e.id = $1`
	for i := 0; i < 3; i++ {
		testutil.MustExec(t, e.pool, ins, good, 20, "success")
		testutil.MustExec(t, e.pool, ins, bad, 900, "http_5xx")
	}
	testutil.MustExec(t, e.pool, ins, bad, 40, "success")
	audit := `INSERT INTO audit_log (tenant_id, actor_type, action, target_type, target_id)
		SELECT tenant_id, 'system', $2, 'endpoint', $1 FROM endpoints WHERE id = $3`
	testutil.MustExec(t, e.pool, audit, bad, "breaker.opened", bad)
	testutil.MustExec(t, e.pool, audit, uuid.New(), "endpoint.auto_disabled", bad) // endpoint since deleted
	testutil.MustExec(t, e.pool, audit, bad, "endpoint.paused", bad)               // operator action, not an incident

	a := owner.must(200, "GET", "/v1/analytics?window=24h", nil)
	eps := a.body["endpoints"].([]any)
	first := eps[0].(map[string]any)
	if first["endpoint_id"] != bad || first["success_rate"].(float64) != 0.25 || first["attempts"].(float64) != 4 {
		t.Fatalf("worst endpoint must rank first with 1/4 success: %v", first)
	}
	if second := eps[1].(map[string]any); second["endpoint_id"] != good || second["success_rate"].(float64) != 1 {
		t.Fatalf("second: %v", second)
	}
	if a.body["attempts"].(float64) != 7 || a.body["latency_ms"].(map[string]any)["p99"].(float64) < 800 {
		t.Fatalf("tenant totals: %s", a.raw)
	}
	owner.must(200, "GET", "/v1/analytics?window=7d", nil)
	owner.must(422, "GET", "/v1/analytics?window=1y", nil)

	inc := owner.must(200, "GET", "/v1/incidents", nil).body["data"].([]any)
	if len(inc) != 2 {
		t.Fatalf("want 2 incidents (operator pause excluded), got %d", len(inc))
	}
	byAction := map[string]map[string]any{}
	for _, x := range inc {
		m := x.(map[string]any)
		byAction[m["action"].(string)] = m
	}
	if byAction["breaker.opened"]["endpoint_url"] != "http://127.0.0.1:9/bad" || byAction["endpoint.auto_disabled"]["endpoint_url"] != nil {
		t.Fatalf("incident endpoint join: %v", byAction)
	}
	// Viewers can read incidents (the audit log itself is admin-only).
	viewer := e.signup(t)
	vEmail := viewer.must(200, "GET", "/v1/me", nil).body["user"].(map[string]any)["email"].(string)
	owner.must(201, "POST", "/v1/members", map[string]any{"email": vEmail, "role": "viewer"})
	if n := len(viewer.must(200, "GET", "/v1/incidents", nil).body["data"].([]any)); n != 0 {
		t.Fatalf("viewer's own tenant must have no incidents, got %d", n)
	}
	viewer.token = viewer.must(200, "POST", "/v1/auth/switch-tenant", map[string]any{"tenant_id": owner.must(200, "GET", "/v1/me", nil).str("tenant_id")}).str("access_token")
	viewer.must(200, "GET", "/v1/incidents", nil)
	viewer.must(200, "GET", "/v1/analytics", nil)
	viewer.must(403, "GET", "/v1/audit-log", nil)
}
