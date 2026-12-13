// Package api is the HTTP layer of the api binary: routing, authentication, authorisation
// and request/response mapping. Business rules live in the messages, endpoints, auth and
// delivery packages; persistence is the sqlc-generated store.
package api

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/trace"

	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/auth"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/breaker"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/config"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/endpoints"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/httpx"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/messages"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/ratelimit"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/ssrf"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/store"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/telemetry"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/tenancy"
)

// Deps are the API server's collaborators. Redis may be nil (degraded mode).
type Deps struct {
	Pool     *pgxpool.Pool
	Signer   *auth.Signer
	Secrets  *endpoints.Secrets
	Messages *messages.Service
	Limiter  ratelimit.Limiter
	Breaker  breaker.Breaker
	SSRF     ssrf.Policy
	Redis    redis.UniversalClient
	Cfg      *config.Config
	Logger   *slog.Logger
	Metrics  *telemetry.Metrics
}

type Server struct {
	Deps
	q   *store.Queries
	now func() time.Time
}

func New(d Deps) *Server { return &Server{Deps: d, q: store.New(d.Pool), now: time.Now} }

type publicFn func(w http.ResponseWriter, r *http.Request) error
type authedFn func(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error

// Permissions used by routes. Reads are viewer-level (ADR-0007), writes developer, key and
// secret management admin, membership owner. Scopes govern API keys.
var (
	permRead     = tenancy.Permission{MinRole: tenancy.RoleViewer, Scope: auth.ScopeConfigRead}
	permWrite    = tenancy.Permission{MinRole: tenancy.RoleDeveloper, Scope: auth.ScopeConfigWrite}
	permMsgRead  = tenancy.Permission{MinRole: tenancy.RoleViewer, Scope: auth.ScopeMessagesRead}
	permMsgWrite = tenancy.Permission{MinRole: tenancy.RoleDeveloper, Scope: auth.ScopeMessagesWrite}
	permAdmin    = tenancy.Permission{MinRole: tenancy.RoleAdmin}
	permOwner    = tenancy.Permission{MinRole: tenancy.RoleOwner}
	permAnyUser  = tenancy.Permission{MinRole: tenancy.RoleViewer}
	// Exports contain payloads in bulk: admin for users, messages:read for API keys.
	permExport = tenancy.Permission{MinRole: tenancy.RoleAdmin, Scope: auth.ScopeMessagesRead}
)

// Handler builds the full HTTP handler with middleware.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	pub := func(pattern string, fn publicFn) { mux.Handle(pattern, s.wrapPublic(pattern, fn)) }
	authed := func(pattern string, perm tenancy.Permission, fn authedFn) {
		mux.Handle(pattern, s.wrapAuthed(pattern, perm, fn))
	}

	pub("GET /healthz", s.healthz)
	pub("GET /readyz", s.readyz)

	pub("POST /v1/auth/signup", s.signup)
	pub("POST /v1/auth/login", s.login)
	pub("POST /v1/auth/refresh", s.refresh)
	pub("POST /v1/auth/logout", s.logout)
	authed("POST /v1/auth/switch-tenant", permAnyUser, s.switchTenant)
	authed("GET /v1/me", permAnyUser, s.me)

	authed("GET /v1/api-keys", permAdmin, s.listAPIKeys)
	authed("POST /v1/api-keys", permAdmin, s.createAPIKey)
	authed("DELETE /v1/api-keys/{id}", permAdmin, s.revokeAPIKey)

	authed("GET /v1/members", permOwner, s.listMembers)
	authed("POST /v1/members", permOwner, s.addMember)
	authed("PATCH /v1/members/{user_id}", permOwner, s.updateMember)
	authed("DELETE /v1/members/{user_id}", permOwner, s.removeMember)

	authed("GET /v1/event-types", permRead, s.listEventTypes)
	authed("POST /v1/event-types", permWrite, s.createEventType)
	authed("PATCH /v1/event-types/{id}", permWrite, s.updateEventType)

	authed("GET /v1/apps", permRead, s.listApps)
	authed("POST /v1/apps", permWrite, s.createApp)
	authed("GET /v1/apps/{app_id}", permRead, s.getApp)
	authed("PATCH /v1/apps/{app_id}", permWrite, s.updateApp)
	authed("DELETE /v1/apps/{app_id}", permWrite, s.deleteApp)

	authed("GET /v1/apps/{app_id}/endpoints", permRead, s.listEndpoints)
	authed("POST /v1/apps/{app_id}/endpoints", permWrite, s.createEndpoint)
	authed("GET /v1/apps/{app_id}/endpoints/{ep_id}", permRead, s.getEndpoint)
	authed("PATCH /v1/apps/{app_id}/endpoints/{ep_id}", permWrite, s.updateEndpoint)
	authed("DELETE /v1/apps/{app_id}/endpoints/{ep_id}", permWrite, s.deleteEndpoint)
	authed("POST /v1/apps/{app_id}/endpoints/{ep_id}/rotate-secret", permAdmin, s.rotateSecret)
	authed("GET /v1/apps/{app_id}/endpoints/{ep_id}/secret", permAdmin, s.revealSecret)
	authed("POST /v1/apps/{app_id}/endpoints/{ep_id}/pause", permWrite, s.pauseEndpoint)
	authed("POST /v1/apps/{app_id}/endpoints/{ep_id}/resume", permWrite, s.resumeEndpoint)
	authed("POST /v1/apps/{app_id}/endpoints/{ep_id}/test", permWrite, s.testEndpoint)
	authed("GET /v1/apps/{app_id}/endpoints/{ep_id}/stats", permRead, s.endpointStats)
	authed("POST /v1/apps/{app_id}/endpoints/{ep_id}/replay", permWrite, s.createReplay)
	authed("GET /v1/apps/{app_id}/endpoints/{ep_id}/replay/preview", permRead, s.previewReplay)

	authed("POST /v1/apps/{app_id}/messages", permMsgWrite, s.publish)
	authed("GET /v1/apps/{app_id}/messages", permMsgRead, s.listAppMessages)
	authed("GET /v1/messages", permMsgRead, s.listMessages)
	authed("GET /v1/messages/export", permExport, s.exportMessages)
	authed("GET /v1/messages/{msg_id}", permMsgRead, s.getMessage)
	authed("GET /v1/messages/{msg_id}/attempts", permMsgRead, s.messageAttempts)
	authed("GET /v1/endpoints/{ep_id}/attempts", permMsgRead, s.endpointAttempts)
	authed("GET /v1/replay-jobs/{id}", permRead, s.getReplayJob)
	authed("GET /v1/audit-log", permAdmin, s.listAudit)
	authed("GET /v1/overview", permRead, s.overview)
	authed("GET /v1/analytics", permRead, s.analytics)
	authed("GET /v1/incidents", permRead, s.incidents)

	mux.Handle("/", s.wrapPublic("notfound", func(w http.ResponseWriter, r *http.Request) error {
		return httpx.NotFound("Route")
	}))

	var h http.Handler = mux
	h = httpx.Chain(h, httpx.WithRequestID, httpx.AccessLog(s.Logger), httpx.Recover, httpx.SecurityHeaders)
	return otelhttp.NewHandler(h, "api", otelhttp.WithSpanNameFormatter(func(_ string, r *http.Request) string {
		if r.Pattern != "" {
			return r.Pattern
		}
		return r.Method + " " + r.URL.Path
	}))
}

func (s *Server) observe(pattern string, start time.Time, w *codeWriter) {
	if s.Metrics != nil {
		s.Metrics.HTTPRequests.WithLabelValues(pattern, strconv.Itoa(w.code/100)+"xx").Observe(time.Since(start).Seconds())
	}
}

type codeWriter struct {
	http.ResponseWriter
	code int
}

func (c *codeWriter) WriteHeader(code int) { c.code = code; c.ResponseWriter.WriteHeader(code) }
func (c *codeWriter) Flush() {
	if f, ok := c.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (s *Server) wrapPublic(pattern string, fn publicFn) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start, cw := time.Now(), &codeWriter{ResponseWriter: w, code: 200}
		// otelhttp names the span before routing; use the route pattern for low cardinality.
		trace.SpanFromContext(r.Context()).SetName(pattern)
		defer s.observe(pattern, start, cw)
		if err := fn(cw, r); err != nil {
			httpx.WriteError(cw, r, err)
		}
	})
}

func (s *Server) wrapAuthed(pattern string, perm tenancy.Permission, fn authedFn) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start, cw := time.Now(), &codeWriter{ResponseWriter: w, code: 200}
		// otelhttp names the span before routing; use the route pattern for low cardinality.
		trace.SpanFromContext(r.Context()).SetName(pattern)
		defer s.observe(pattern, start, cw)
		p, err := s.authenticate(cw, r)
		if err != nil {
			httpx.WriteError(cw, r, err)
			return
		}
		httpx.AddLogAttrs(r.Context(), "tenant_id", p.TenantID.String(), "principal", string(p.Kind))
		if !p.Allows(perm) {
			httpx.WriteError(cw, r, httpx.Forbidden("Your role or API key scope does not allow this action."))
			return
		}
		ctx := tenancy.WithPrincipal(r.Context(), p)
		if err := fn(cw, r.WithContext(ctx), p); err != nil {
			httpx.WriteError(cw, r, err)
		}
	})
}

func unauthorized(w http.ResponseWriter, detail string) error {
	w.Header().Set("WWW-Authenticate", `Bearer realm="hookline"`)
	return httpx.Unauthorized(detail)
}

// authenticate resolves the bearer token to a principal. JWTs must belong to a current
// member of the token's tenant (role read fresh); API keys must exist, match by hash in
// constant time and not be revoked. API keys are also rate limited here.
func (s *Server) authenticate(w http.ResponseWriter, r *http.Request) (tenancy.Principal, error) {
	h := r.Header.Get("Authorization")
	tok, ok := strings.CutPrefix(h, "Bearer ")
	if !ok || tok == "" {
		return tenancy.Principal{}, unauthorized(w, "Send Authorization: Bearer <token>.")
	}
	ctx := r.Context()
	if auth.IsAPIKey(tok) {
		prefix, ok := auth.ParseAPIKey(tok)
		if !ok {
			return tenancy.Principal{}, unauthorized(w, "Malformed API key.")
		}
		k, err := s.q.GetAPIKeyByPrefix(ctx, prefix)
		if err != nil {
			if store.IsNotFound(err) {
				return tenancy.Principal{}, unauthorized(w, "Invalid API key.")
			}
			return tenancy.Principal{}, err
		}
		if subtle.ConstantTimeCompare(k.KeyHash, auth.HashToken(tok)) != 1 || k.RevokedAt != nil {
			return tenancy.Principal{}, unauthorized(w, "Invalid or revoked API key.")
		}
		if err := s.rateLimitKey(ctx, w, k.ID); err != nil {
			return tenancy.Principal{}, err
		}
		_ = s.q.TouchAPIKey(ctx, k.ID)
		return tenancy.Principal{Kind: tenancy.KindAPIKey, TenantID: k.TenantID, APIKeyID: k.ID, Scopes: k.Scopes}, nil
	}
	userID, tenantID, err := s.Signer.Verify(tok)
	if err != nil {
		return tenancy.Principal{}, unauthorized(w, "Invalid or expired access token.")
	}
	role, err := s.q.GetMembershipRole(ctx, store.GetMembershipRoleParams{TenantID: tenantID, UserID: userID})
	if err != nil {
		if store.IsNotFound(err) {
			return tenancy.Principal{}, unauthorized(w, "You are no longer a member of this tenant.")
		}
		return tenancy.Principal{}, err
	}
	return tenancy.Principal{Kind: tenancy.KindUser, TenantID: tenantID, UserID: userID, Role: tenancy.Role(role)}, nil
}

// rateLimitKey applies the per-API-key token bucket and sets RateLimit-* headers.
func (s *Server) rateLimitKey(ctx context.Context, w http.ResponseWriter, keyID uuid.UUID) error {
	rate, burst := float64(s.Cfg.APIKeyRatePerSec), s.Cfg.APIKeyBurst
	res, err := s.Limiter.Take(ctx, "ak:"+keyID.String(), rate, burst)
	if err != nil {
		return err
	}
	w.Header().Set("RateLimit-Limit", strconv.Itoa(burst))
	w.Header().Set("RateLimit-Remaining", strconv.Itoa(max(res.Remaining, 0)))
	reset := 0
	if res.Wait > 0 {
		reset = int((res.Wait + time.Second - 1) / time.Second)
	}
	w.Header().Set("RateLimit-Reset", strconv.Itoa(reset))
	if res.Wait > 0 {
		p := httpx.NewProblem(http.StatusTooManyRequests, "rate-limited", "Too many requests",
			fmt.Sprintf("API key rate limit of %d requests/second exceeded.", s.Cfg.APIKeyRatePerSec))
		p.RetryAfter = max(reset, 1)
		return p
	}
	return nil
}

// clientIP uses the socket address, or the proxy-appended X-Forwarded-For entry when the
// socket peer is a private address (i.e. Caddy on the compose network).
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip, err := netip.ParseAddr(host); err == nil && (ip.IsPrivate() || ip.IsLoopback()) {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			return strings.TrimSpace(parts[len(parts)-1])
		}
	}
	return host
}

// ---- small helpers ----------------------------------------------------------------------

func pathID(r *http.Request, name, what string) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue(name))
	if err != nil {
		return uuid.Nil, httpx.NotFound(what)
	}
	return id, nil
}

func limitParam(r *http.Request) int32 {
	n, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || n <= 0 {
		return 50
	}
	return int32(min(n, 200))
}

// Page is the standard list envelope.
type Page[T any] struct {
	Data       []T    `json:"data"`
	NextCursor string `json:"next_cursor,omitempty"`
}

// Time+ID cursors are opaque to clients: base64url("<unix_nano>|<uuid>").
func encodeCursor(ts time.Time, id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(ts.UnixNano(), 10) + "|" + id.String()))
}

func decodeCursor(s string) (*time.Time, *uuid.UUID, error) {
	if s == "" {
		return nil, nil, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, nil, httpx.BadRequest("Invalid cursor.")
	}
	tsPart, idPart, ok := strings.Cut(string(b), "|")
	ns, err1 := strconv.ParseInt(tsPart, 10, 64)
	id, err2 := uuid.Parse(idPart)
	if !ok || err1 != nil || err2 != nil {
		return nil, nil, httpx.BadRequest("Invalid cursor.")
	}
	t := time.Unix(0, ns).UTC()
	return &t, &id, nil
}

func uuidCursor(s string) (*uuid.UUID, error) {
	if s == "" {
		return nil, nil
	}
	id, err := uuid.Parse(s)
	if err != nil {
		return nil, httpx.BadRequest("Invalid cursor.")
	}
	return &id, nil
}

func parseTimeParam(r *http.Request, name string) (*time.Time, error) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return nil, httpx.Validation(map[string]string{name: "must be an RFC 3339 timestamp"})
	}
	return &t, nil
}

func ptr[T any](v T) *T { return &v }

func strOrNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

const maxBody = 64 * 1024 // write endpoints other than publish
