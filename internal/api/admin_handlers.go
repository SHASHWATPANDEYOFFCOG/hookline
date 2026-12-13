package api

import (
	"encoding/json"
	"net/http"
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

type apiKeyDTO struct {
	ID         uuid.UUID  `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	Scopes     []string   `json:"scopes"`
	LastUsedAt *time.Time `json:"last_used_at"`
	RevokedAt  *time.Time `json:"revoked_at"`
	CreatedAt  time.Time  `json:"created_at"`
	Key        string     `json:"key,omitempty"` // only in the create response
}

func toAPIKeyDTO(k store.ApiKey) apiKeyDTO {
	return apiKeyDTO{ID: k.ID, Name: k.Name, Prefix: "hl_live_" + k.Prefix, Scopes: k.Scopes,
		LastUsedAt: k.LastUsedAt, RevokedAt: k.RevokedAt, CreatedAt: k.CreatedAt}
}

func (s *Server) listAPIKeys(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	keys, err := s.q.ListAPIKeys(r.Context(), p.TenantID)
	if err != nil {
		return err
	}
	out := make([]apiKeyDTO, 0, len(keys))
	for _, k := range keys {
		out = append(out, toAPIKeyDTO(k))
	}
	httpx.WriteJSON(w, http.StatusOK, Page[apiKeyDTO]{Data: out})
	return nil
}

func (s *Server) createAPIKey(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	var in struct {
		Name   string   `json:"name"`
		Scopes []string `json:"scopes"`
	}
	if err := httpx.DecodeJSON(w, r, &in, maxBody); err != nil {
		return err
	}
	errs := map[string]string{}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 200 {
		errs["name"] = "is required (1-200 characters)"
	}
	if len(in.Scopes) == 0 {
		errs["scopes"] = "must list at least one scope"
	}
	seen := map[string]bool{}
	for _, sc := range in.Scopes {
		if !auth.ValidScope(sc) {
			errs["scopes"] = "unknown scope " + sc + "; valid: " + strings.Join(auth.AllScopes, ", ")
		}
		seen[sc] = true
	}
	if len(errs) > 0 {
		return httpx.Validation(errs)
	}
	scopes := make([]string, 0, len(seen))
	for _, sc := range auth.AllScopes {
		if seen[sc] {
			scopes = append(scopes, sc)
		}
	}
	key, err := auth.NewAPIKey()
	if err != nil {
		return err
	}
	var row store.ApiKey
	err = store.InTx(r.Context(), s.Pool, func(q *store.Queries, _ pgx.Tx) error {
		row, err = q.CreateAPIKey(r.Context(), store.CreateAPIKeyParams{TenantID: p.TenantID, Name: in.Name,
			Prefix: key.Prefix, KeyHash: key.Hash, Scopes: scopes})
		if err != nil {
			return err
		}
		return audit.Record(r.Context(), q, p, audit.Entry{Action: "api_key.created", TargetType: "api_key",
			TargetID: row.ID, Metadata: map[string]any{"name": in.Name, "scopes": scopes}})
	})
	if err != nil {
		return err
	}
	dto := toAPIKeyDTO(row)
	dto.Key = key.Full
	httpx.WriteJSON(w, http.StatusCreated, dto)
	return nil
}

func (s *Server) revokeAPIKey(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	id, err := pathID(r, "id", "API key")
	if err != nil {
		return err
	}
	err = store.InTx(r.Context(), s.Pool, func(q *store.Queries, _ pgx.Tx) error {
		n, err := q.RevokeAPIKey(r.Context(), store.RevokeAPIKeyParams{TenantID: p.TenantID, ID: id})
		if err != nil {
			return err
		}
		if n == 0 {
			return httpx.NotFound("API key")
		}
		return audit.Record(r.Context(), q, p, audit.Entry{Action: "api_key.revoked", TargetType: "api_key", TargetID: id})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type memberDTO struct {
	UserID    uuid.UUID `json:"user_id"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"created_at"`
}

func (s *Server) listMembers(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	ms, err := s.q.ListMembers(r.Context(), p.TenantID)
	if err != nil {
		return err
	}
	out := make([]memberDTO, 0, len(ms))
	for _, m := range ms {
		out = append(out, memberDTO{m.UserID, m.Email, string(m.Role), m.CreatedAt})
	}
	httpx.WriteJSON(w, http.StatusOK, Page[memberDTO]{Data: out})
	return nil
}

func parseRole(s string) (store.MemberRole, bool) {
	r := tenancy.Role(s)
	return store.MemberRole(s), r.Valid()
}

// addMember adds an existing Hookline account to the tenant. There is no email delivery in
// v1, so invitees sign up first (documented limitation).
func (s *Server) addMember(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	var in struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if err := httpx.DecodeJSON(w, r, &in, maxBody); err != nil {
		return err
	}
	role, ok := parseRole(in.Role)
	if !ok {
		return httpx.Validation(map[string]string{"role": "must be owner, admin, developer or viewer"})
	}
	user, err := s.q.GetUserByEmail(r.Context(), strings.TrimSpace(strings.ToLower(in.Email)))
	if err != nil {
		if store.IsNotFound(err) {
			return httpx.Validation(map[string]string{"email": "no Hookline account uses this email; ask them to sign up first"})
		}
		return err
	}
	err = store.InTx(r.Context(), s.Pool, func(q *store.Queries, _ pgx.Tx) error {
		if err := q.CreateMembership(r.Context(), store.CreateMembershipParams{TenantID: p.TenantID, UserID: user.ID, Role: role}); err != nil {
			if store.IsUniqueViolation(err, "") {
				return httpx.Conflict("already-member", "This user is already a member.")
			}
			return err
		}
		return audit.Record(r.Context(), q, p, audit.Entry{Action: "member.added", TargetType: "user", TargetID: user.ID,
			Metadata: map[string]any{"role": role, "email": user.Email}})
	})
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusCreated, memberDTO{user.ID, user.Email, string(role), time.Now()})
	return nil
}

// errLastOwner protects tenants from losing their last owner.
var errLastOwner = httpx.Conflict("last-owner", "A tenant must keep at least one owner.")

func (s *Server) updateMember(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	uid, err := pathID(r, "user_id", "Member")
	if err != nil {
		return err
	}
	var in struct {
		Role string `json:"role"`
	}
	if err := httpx.DecodeJSON(w, r, &in, maxBody); err != nil {
		return err
	}
	role, ok := parseRole(in.Role)
	if !ok {
		return httpx.Validation(map[string]string{"role": "must be owner, admin, developer or viewer"})
	}
	err = store.InTx(r.Context(), s.Pool, func(q *store.Queries, tx pgx.Tx) error {
		// Serialise owner changes per tenant so two concurrent demotions cannot both pass.
		if _, err := tx.Exec(r.Context(), "SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))", p.TenantID.String()); err != nil {
			return err
		}
		current, err := q.GetMembershipRole(r.Context(), store.GetMembershipRoleParams{TenantID: p.TenantID, UserID: uid})
		if err != nil {
			if store.IsNotFound(err) {
				return httpx.NotFound("Member")
			}
			return err
		}
		if current == store.MemberRoleOwner && role != store.MemberRoleOwner {
			if n, err := q.CountOwners(r.Context(), p.TenantID); err != nil {
				return err
			} else if n <= 1 {
				return errLastOwner
			}
		}
		if _, err := q.UpdateMemberRole(r.Context(), store.UpdateMemberRoleParams{Role: role, TenantID: p.TenantID, UserID: uid}); err != nil {
			return err
		}
		return audit.Record(r.Context(), q, p, audit.Entry{Action: "member.role_changed", TargetType: "user", TargetID: uid,
			Metadata: map[string]any{"from": current, "to": role}})
	})
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"user_id": uid, "role": role})
	return nil
}

func (s *Server) removeMember(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	uid, err := pathID(r, "user_id", "Member")
	if err != nil {
		return err
	}
	err = store.InTx(r.Context(), s.Pool, func(q *store.Queries, tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), "SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))", p.TenantID.String()); err != nil {
			return err
		}
		current, err := q.GetMembershipRole(r.Context(), store.GetMembershipRoleParams{TenantID: p.TenantID, UserID: uid})
		if err != nil {
			if store.IsNotFound(err) {
				return httpx.NotFound("Member")
			}
			return err
		}
		if current == store.MemberRoleOwner {
			if n, err := q.CountOwners(r.Context(), p.TenantID); err != nil {
				return err
			} else if n <= 1 {
				return errLastOwner
			}
		}
		if _, err := q.DeleteMember(r.Context(), store.DeleteMemberParams{TenantID: p.TenantID, UserID: uid}); err != nil {
			return err
		}
		return audit.Record(r.Context(), q, p, audit.Entry{Action: "member.removed", TargetType: "user", TargetID: uid})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type auditDTO struct {
	ID         uuid.UUID       `json:"id"`
	ActorType  string          `json:"actor_type"`
	ActorID    *uuid.UUID      `json:"actor_id"`
	ActorEmail *string         `json:"actor_email"`
	Action     string          `json:"action"`
	TargetType *string         `json:"target_type"`
	TargetID   *uuid.UUID      `json:"target_id"`
	Metadata   json.RawMessage `json:"metadata"`
	CreatedAt  time.Time       `json:"created_at"`
}

func (s *Server) listAudit(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	cursor, err := uuidCursor(r.URL.Query().Get("cursor"))
	if err != nil {
		return err
	}
	lim := limitParam(r)
	rows, err := s.q.ListAudit(r.Context(), store.ListAuditParams{TenantID: p.TenantID, Cursor: cursor, Lim: lim + 1})
	if err != nil {
		return err
	}
	page := Page[auditDTO]{Data: []auditDTO{}}
	for i, a := range rows {
		if int32(i) == lim {
			page.NextCursor = rows[i-1].ID.String()
			break
		}
		page.Data = append(page.Data, auditDTO{a.ID, a.ActorType, a.ActorID, a.ActorEmail, a.Action, a.TargetType, a.TargetID, a.Metadata, a.CreatedAt})
	}
	httpx.WriteJSON(w, http.StatusOK, page)
	return nil
}
