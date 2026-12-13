//go:build integration

package api_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

// Contract testing: every response any integration test receives is validated against
// docs/api/openapi.yaml, and TestMain fails the run if a documented operation was never
// exercised. The spec is the product; drift in either direction fails CI.

var (
	contractRouter routers.Router
	contractDoc    *openapi3.T
	coverageMu     sync.Mutex
	covered        = map[string]bool{}
	violations     []string
)

func TestMain(m *testing.M) {
	ctx := context.Background()
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromFile("../../docs/api/openapi.yaml")
	if err != nil {
		fmt.Println("load openapi.yaml:", err)
		os.Exit(1)
	}
	if err := doc.Validate(ctx); err != nil {
		fmt.Println("openapi.yaml is invalid:", err)
		os.Exit(1)
	}
	doc.Servers = nil // match any host (httptest picks a random port)
	// Streaming export bodies are validated as opaque text against their declared media types.
	openapi3filter.RegisterBodyDecoder("application/x-ndjson", openapi3filter.FileBodyDecoder)
	openapi3filter.RegisterBodyDecoder("text/csv", openapi3filter.FileBodyDecoder)
	contractDoc = doc
	if contractRouter, err = gorillamux.NewRouter(doc); err != nil {
		fmt.Println("router:", err)
		os.Exit(1)
	}
	code := m.Run()
	if code == 0 && len(os.Args) > 0 && !strings.Contains(strings.Join(os.Args, " "), "-test.run") {
		var missing []string
		for path, item := range doc.Paths.Map() {
			for method := range item.Operations() {
				if !covered[method+" "+path] {
					missing = append(missing, method+" "+path)
				}
			}
		}
		sort.Strings(missing)
		total := 0
		for _, item := range doc.Paths.Map() {
			total += len(item.Operations())
		}
		fmt.Printf("contract: %d/%d operations exercised and validated\n", total-len(missing), total)
		if len(missing) > 0 {
			fmt.Println("contract: operations never exercised:\n  " + strings.Join(missing, "\n  "))
			code = 1
		}
	}
	if len(violations) > 0 {
		fmt.Println("contract violations:\n  " + strings.Join(violations, "\n  "))
		code = 1
	}
	os.Exit(code)
}

// validateResponse checks one exchange against the spec.
func validateResponse(t *testing.T, req *http.Request, status int, header http.Header, body []byte) {
	route, params, err := contractRouter.FindRoute(req)
	if err != nil {
		if status == 404 && strings.Contains(req.URL.Path, "does-not-exist") {
			return // deliberately undocumented route
		}
		recordViolation(t, fmt.Sprintf("%s %s: not in spec: %v", req.Method, req.URL.Path, err))
		return
	}
	coverageMu.Lock()
	covered[req.Method+" "+route.Path] = true
	coverageMu.Unlock()
	in := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{Request: req, PathParams: params, Route: route,
			Options: &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc}},
		Status: status, Header: header,
		Options: &openapi3filter.Options{IncludeResponseStatus: true, MultiError: true},
	}
	in.SetBodyBytes(body)
	if err := openapi3filter.ValidateResponse(context.Background(), in); err != nil {
		recordViolation(t, fmt.Sprintf("%s %s -> %d: %v", req.Method, route.Path, status, err))
	}
}

func recordViolation(t *testing.T, msg string) {
	t.Helper()
	coverageMu.Lock()
	violations = append(violations, msg)
	coverageMu.Unlock()
	t.Errorf("contract violation: %s", msg)
}

// contractTransport validates every response passing through the test HTTP client.
type contractTransport struct {
	t    *testing.T
	base http.RoundTripper
}

func (c contractTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := c.base.RoundTrip(req)
	if err != nil {
		return resp, err
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(body))
	validateResponse(c.t, req, resp.StatusCode, resp.Header, body)
	return resp, nil
}

// TestContractRemainingOperations exercises operations the behavioural suites do not.
func TestContractRemainingOperations(t *testing.T) {
	e := newEnv(t)
	c := e.signup(t)
	app := setupApp(t, c)
	c.must(200, "GET", "/v1/apps/"+app, nil)
	c.must(200, "PATCH", "/v1/apps/"+app, map[string]any{"name": "Billing v2", "external_uid": "billing"})
	ets := c.must(200, "GET", "/v1/event-types", nil).body["data"].([]any)
	etID := ets[0].(map[string]any)["id"].(string)
	arch := c.must(200, "PATCH", "/v1/event-types/"+etID, map[string]any{"archived": true})
	if arch.body["archived_at"] == nil {
		t.Fatal("archive did not set archived_at")
	}
	c.must(200, "PATCH", "/v1/event-types/"+etID, map[string]any{"archived": false})
	ep := c.must(201, "POST", "/v1/apps/"+app+"/endpoints", map[string]any{"url": "http://127.0.0.1:9/x"}).str("id")
	c.must(200, "GET", "/v1/apps/"+app+"/endpoints", nil)
	c.must(202, "POST", "/v1/apps/"+app+"/messages", map[string]any{"event_type": "invoice.paid", "payload": []int{1, 2}})
	since := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	until := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	pv := c.must(200, "GET", "/v1/apps/"+app+"/endpoints/"+ep+"/replay/preview?since="+since+"&until="+until+"&statuses=dead", nil)
	if pv.body["count"].(float64) != 0 {
		t.Fatalf("preview: %s", pv.raw)
	}
	ov := c.must(200, "GET", "/v1/overview", nil)
	if ov.body["current"].(map[string]any)["messages"].(float64) != 1 || ov.body["pending_tasks"].(float64) != 1 {
		t.Fatalf("overview must reflect real data: %s", ov.raw)
	}
	c.must(204, "DELETE", "/v1/apps/"+app, nil)
	c.must(404, "GET", "/v1/apps/"+app, nil)
}
