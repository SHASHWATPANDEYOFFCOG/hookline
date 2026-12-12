// Package tenancy defines the authenticated principal and the RBAC policy.
package tenancy

import (
	"context"

	"github.com/google/uuid"
)

// Role is ordered: owner > admin > developer > viewer.
type Role string

const (
	RoleOwner     Role = "owner"
	RoleAdmin     Role = "admin"
	RoleDeveloper Role = "developer"
	RoleViewer    Role = "viewer"
)

var rank = map[Role]int{RoleViewer: 1, RoleDeveloper: 2, RoleAdmin: 3, RoleOwner: 4}

func (r Role) Valid() bool { return rank[r] > 0 }

// AtLeast reports whether r meets the minimum role min.
func (r Role) AtLeast(min Role) bool { return rank[r] > 0 && rank[r] >= rank[min] }

// PrincipalKind distinguishes dashboard users from API keys.
type PrincipalKind string

const (
	KindUser   PrincipalKind = "user"
	KindAPIKey PrincipalKind = "api_key"
)

// Principal is who is calling. TenantID always comes from here, never from the request body.
type Principal struct {
	Kind     PrincipalKind
	TenantID uuid.UUID
	UserID   uuid.UUID // users only
	Role     Role      // users only
	APIKeyID uuid.UUID // api keys only
	Scopes   []string  // api keys only
}

// ActorID is what gets written to audit_log.actor_id.
func (p Principal) ActorID() uuid.UUID {
	if p.Kind == KindAPIKey {
		return p.APIKeyID
	}
	return p.UserID
}

// Permission describes what a route requires: a minimum role for users and/or a scope for
// API keys. An empty Scope means API keys may not call the route at all.
type Permission struct {
	MinRole Role
	Scope   string
}

// Allows is the whole RBAC policy in one function, so it can be tested as a matrix.
func (p Principal) Allows(perm Permission) bool {
	switch p.Kind {
	case KindUser:
		return perm.MinRole != "" && p.Role.AtLeast(perm.MinRole)
	case KindAPIKey:
		if perm.Scope == "" {
			return false
		}
		for _, s := range p.Scopes {
			if s == perm.Scope {
				return true
			}
		}
	}
	return false
}

type ctxKey struct{}

func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, ctxKey{}, p)
}

// FromContext returns the principal; ok is false on unauthenticated requests.
func FromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(ctxKey{}).(Principal)
	return p, ok
}
