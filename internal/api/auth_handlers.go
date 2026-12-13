package api

import (
	"crypto/subtle"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/audit"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/auth"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/httpx"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/store"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/tenancy"
)

const (
	refreshCookie = "hl_refresh"
	csrfCookie    = "hl_csrf"
	csrfHeader    = "X-CSRF-Token"
)

type userDTO struct {
	ID    uuid.UUID `json:"id"`
	Email string    `json:"email"`
}

type tenantDTO struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	Role string    `json:"role"`
}

type sessionResponse struct {
	AccessToken string    `json:"access_token"`
	ExpiresAt   time.Time `json:"expires_at"`
	User        userDTO   `json:"user"`
	Tenant      tenantDTO `json:"tenant"`
}

// startSession issues an access token and a new refresh-token family, setting the
// HttpOnly refresh cookie and the double-submit CSRF cookie.
func (s *Server) startSession(w http.ResponseWriter, r *http.Request, q *store.Queries, user store.User, tenant store.Tenant, role store.MemberRole, family uuid.UUID) (sessionResponse, error) {
	access, exp, err := s.Signer.Issue(user.ID, tenant.ID)
	if err != nil {
		return sessionResponse{}, err
	}
	refresh, hash, err := auth.NewOpaqueToken()
	if err != nil {
		return sessionResponse{}, err
	}
	if family == uuid.Nil {
		family = uuid.New()
	}
	if _, err := q.InsertRefreshToken(r.Context(), store.InsertRefreshTokenParams{UserID: user.ID, TenantID: tenant.ID,
		TokenHash: hash, FamilyID: family, ExpiresAt: s.now().Add(auth.RefreshTTL)}); err != nil {
		return sessionResponse{}, err
	}
	csrf, _, err := auth.NewOpaqueToken()
	if err != nil {
		return sessionResponse{}, err
	}
	s.setCookies(w, refresh, csrf, int(auth.RefreshTTL.Seconds()))
	return sessionResponse{AccessToken: access, ExpiresAt: exp, User: userDTO{user.ID, user.Email},
		Tenant: tenantDTO{tenant.ID, tenant.Name, string(role)}}, nil
}

func (s *Server) setCookies(w http.ResponseWriter, refresh, csrf string, maxAge int) {
	// Secure comes from COOKIE_SECURE (true by default in production; plain-http dev needs false).
	http.SetCookie(w, &http.Cookie{Name: refreshCookie, Value: refresh, Path: "/v1/auth", MaxAge: maxAge, //nolint:gosec // G124: Secure is config-driven
		HttpOnly: true, Secure: s.Cfg.CookieSecure, SameSite: http.SameSiteStrictMode})
	// The CSRF cookie is deliberately readable by JavaScript: double-submit needs the console to echo it.
	http.SetCookie(w, &http.Cookie{Name: csrfCookie, Value: csrf, Path: "/", MaxAge: maxAge, //nolint:gosec // G124: double-submit CSRF token
		HttpOnly: false, Secure: s.Cfg.CookieSecure, SameSite: http.SameSiteStrictMode})
}

func (s *Server) clearCookies(w http.ResponseWriter) { s.setCookies(w, "", "", -1) }

// checkCSRF enforces the double-submit token on cookie-authenticated endpoints.
func checkCSRF(r *http.Request) error {
	c, err := r.Cookie(csrfCookie)
	h := r.Header.Get(csrfHeader)
	if err != nil || c.Value == "" || h == "" || subtle.ConstantTimeCompare([]byte(c.Value), []byte(h)) != 1 {
		return httpx.Forbidden("Missing or invalid CSRF token.")
	}
	return nil
}

// throttle applies a login/signup token bucket and returns 429 when empty.
func (s *Server) throttle(r *http.Request, key string, perMinute float64, burst int) error {
	res, err := s.Limiter.Take(r.Context(), key, perMinute/60, burst)
	if err != nil {
		return err
	}
	if res.Wait > 0 {
		p := httpx.NewProblem(http.StatusTooManyRequests, "rate-limited", "Too many attempts",
			"Too many attempts. Wait and try again.")
		p.RetryAfter = max(int(res.Wait/time.Second)+1, 1)
		return p
	}
	return nil
}

func validateCredentials(email, password string) (string, map[string]string) {
	errs := map[string]string{}
	email = strings.TrimSpace(strings.ToLower(email))
	if a, err := mail.ParseAddress(email); err != nil || a.Address != email || len(email) > 254 {
		errs["email"] = "must be a valid email address"
	}
	if len(password) < 10 {
		errs["password"] = "must be at least 10 characters"
	} else if len(password) > 256 {
		errs["password"] = "must be at most 256 characters"
	}
	return email, errs
}

func (s *Server) signup(w http.ResponseWriter, r *http.Request) error {
	if err := s.throttle(r, "signup:ip:"+clientIP(r), 10, 10); err != nil {
		return err
	}
	var in struct {
		Email      string `json:"email"`
		Password   string `json:"password"`
		TenantName string `json:"tenant_name"`
	}
	if err := httpx.DecodeJSON(w, r, &in, maxBody); err != nil {
		return err
	}
	email, errs := validateCredentials(in.Email, in.Password)
	in.TenantName = strings.TrimSpace(in.TenantName)
	if in.TenantName == "" || len(in.TenantName) > 200 {
		errs["tenant_name"] = "is required (1-200 characters)"
	}
	if len(errs) > 0 {
		return httpx.Validation(errs)
	}
	hash, err := auth.HashPassword(in.Password, auth.DefaultArgon2)
	if err != nil {
		return err
	}
	var resp sessionResponse
	err = store.InTx(r.Context(), s.Pool, func(q *store.Queries, _ pgx.Tx) error {
		user, err := q.CreateUser(r.Context(), store.CreateUserParams{Email: email, PasswordHash: hash})
		if err != nil {
			if store.IsUniqueViolation(err, "") {
				return httpx.Conflict("email-taken", "An account with this email already exists.")
			}
			return err
		}
		tenant, err := q.CreateTenant(r.Context(), in.TenantName)
		if err != nil {
			return err
		}
		if err := q.CreateMembership(r.Context(), store.CreateMembershipParams{TenantID: tenant.ID, UserID: user.ID, Role: store.MemberRoleOwner}); err != nil {
			return err
		}
		p := tenancy.Principal{Kind: tenancy.KindUser, TenantID: tenant.ID, UserID: user.ID, Role: tenancy.RoleOwner}
		if err := audit.Record(r.Context(), q, p, audit.Entry{Action: "tenant.created", TargetType: "tenant", TargetID: tenant.ID}); err != nil {
			return err
		}
		resp, err = s.startSession(w, r, q, user, tenant, store.MemberRoleOwner, uuid.Nil)
		return err
	})
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusCreated, resp)
	return nil
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Email    string     `json:"email"`
		Password string     `json:"password"`
		TenantID *uuid.UUID `json:"tenant_id"`
	}
	if err := httpx.DecodeJSON(w, r, &in, maxBody); err != nil {
		return err
	}
	email := strings.TrimSpace(strings.ToLower(in.Email))
	if err := s.throttle(r, "login:ip:"+clientIP(r), 20, 20); err != nil {
		return err
	}
	if err := s.throttle(r, "login:email:"+email, 5, 5); err != nil {
		return err
	}
	invalid := httpx.NewProblem(http.StatusUnauthorized, "invalid-credentials", "Invalid credentials", "Email or password is incorrect.")
	user, err := s.q.GetUserByEmail(r.Context(), email)
	if err != nil {
		if store.IsNotFound(err) {
			auth.BurnPasswordCheck(in.Password) // equalise timing for unknown emails
			return invalid
		}
		return err
	}
	if err := auth.VerifyPassword(in.Password, user.PasswordHash); err != nil {
		return invalid
	}
	memberships, err := s.q.ListMembershipsForUser(r.Context(), user.ID)
	if err != nil {
		return err
	}
	if len(memberships) == 0 {
		return httpx.Forbidden("This account is not a member of any tenant.")
	}
	chosen := memberships[0]
	if in.TenantID != nil {
		found := false
		for _, m := range memberships {
			if m.TenantID == *in.TenantID {
				chosen, found = m, true
			}
		}
		if !found {
			return httpx.Forbidden("You are not a member of that tenant.")
		}
	}
	tenant := store.Tenant{ID: chosen.TenantID, Name: chosen.TenantName}
	resp, err := s.startSession(w, r, s.q, user, tenant, chosen.Role, uuid.Nil)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
	return nil
}

// refresh rotates the refresh token. Presenting an already-revoked token means it was
// stolen or replayed, so the entire family is revoked (both the thief's and the user's).
func (s *Server) refresh(w http.ResponseWriter, r *http.Request) error {
	if err := checkCSRF(r); err != nil {
		return err
	}
	c, err := r.Cookie(refreshCookie)
	if err != nil || c.Value == "" {
		return httpx.Unauthorized("No refresh token.")
	}
	var resp sessionResponse
	reused := false
	err = store.InTx(r.Context(), s.Pool, func(q *store.Queries, _ pgx.Tx) error {
		rt, err := q.GetRefreshTokenForUpdate(r.Context(), auth.HashToken(c.Value))
		if err != nil {
			if store.IsNotFound(err) {
				return httpx.Unauthorized("Unknown refresh token.")
			}
			return err
		}
		if rt.RevokedAt != nil {
			reused = true
			_, err := q.RevokeRefreshFamily(r.Context(), rt.FamilyID)
			return err // commit the family revocation
		}
		if !rt.ExpiresAt.After(s.now()) {
			return httpx.Unauthorized("Refresh token expired.")
		}
		if err := q.RevokeRefreshToken(r.Context(), rt.ID); err != nil {
			return err
		}
		role, err := q.GetMembershipRole(r.Context(), store.GetMembershipRoleParams{TenantID: rt.TenantID, UserID: rt.UserID})
		if err != nil {
			if store.IsNotFound(err) {
				return httpx.Unauthorized("Membership revoked.")
			}
			return err
		}
		user, err := q.GetUserByID(r.Context(), rt.UserID)
		if err != nil {
			return err
		}
		tenant, err := q.GetTenant(r.Context(), rt.TenantID)
		if err != nil {
			return err
		}
		resp, err = s.startSession(w, r, q, user, tenant, role, rt.FamilyID)
		return err
	})
	if err != nil {
		return err
	}
	if reused {
		s.clearCookies(w)
		s.Logger.WarnContext(r.Context(), "refresh token reuse detected; family revoked", httpx.LogAttrs(r.Context())...)
		return httpx.NewProblem(http.StatusUnauthorized, "refresh-reuse", "Session revoked",
			"This refresh token was already used. All sessions in its family were signed out.")
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
	return nil
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) error {
	if err := checkCSRF(r); err != nil {
		return err
	}
	if c, err := r.Cookie(refreshCookie); err == nil && c.Value != "" {
		err := store.InTx(r.Context(), s.Pool, func(q *store.Queries, _ pgx.Tx) error {
			rt, err := q.GetRefreshTokenForUpdate(r.Context(), auth.HashToken(c.Value))
			if err != nil {
				if store.IsNotFound(err) {
					return nil
				}
				return err
			}
			_, err = q.RevokeRefreshFamily(r.Context(), rt.FamilyID)
			return err
		})
		if err != nil {
			return err
		}
	}
	s.clearCookies(w)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) switchTenant(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	var in struct {
		TenantID uuid.UUID `json:"tenant_id"`
	}
	if err := httpx.DecodeJSON(w, r, &in, maxBody); err != nil {
		return err
	}
	role, err := s.q.GetMembershipRole(r.Context(), store.GetMembershipRoleParams{TenantID: in.TenantID, UserID: p.UserID})
	if err != nil {
		if store.IsNotFound(err) {
			return httpx.NotFound("Tenant")
		}
		return err
	}
	user, err := s.q.GetUserByID(r.Context(), p.UserID)
	if err != nil {
		return err
	}
	tenant, err := s.q.GetTenant(r.Context(), in.TenantID)
	if err != nil {
		return err
	}
	resp, err := s.startSession(w, r, s.q, user, tenant, role, uuid.Nil)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
	return nil
}

func (s *Server) me(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	user, err := s.q.GetUserByID(r.Context(), p.UserID)
	if err != nil {
		return err
	}
	ms, err := s.q.ListMembershipsForUser(r.Context(), p.UserID)
	if err != nil {
		return err
	}
	tenants := make([]tenantDTO, 0, len(ms))
	for _, m := range ms {
		tenants = append(tenants, tenantDTO{m.TenantID, m.TenantName, string(m.Role)})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"user": userDTO{user.ID, user.Email}, "tenant_id": p.TenantID, "role": p.Role, "tenants": tenants,
	})
	return nil
}
