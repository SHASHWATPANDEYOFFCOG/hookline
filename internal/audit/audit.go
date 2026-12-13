// Package audit writes tenant audit-log entries. Entries are written in the same
// transaction as the change they describe whenever there is one, so the log cannot drift.
package audit

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/store"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/tenancy"
)

// Entry describes one auditable action.
type Entry struct {
	Action     string // e.g. "endpoint.secret_rotated"
	TargetType string
	TargetID   uuid.UUID
	Metadata   map[string]any
}

// Record writes an entry attributed to the request principal.
func Record(ctx context.Context, q *store.Queries, p tenancy.Principal, e Entry) error {
	actor := p.ActorID()
	return write(ctx, q, p.TenantID, string(p.Kind), &actor, e)
}

// System writes an entry attributed to Hookline itself (janitor, worker).
func System(ctx context.Context, q *store.Queries, tenantID uuid.UUID, e Entry) error {
	return write(ctx, q, tenantID, "system", nil, e)
}

func write(ctx context.Context, q *store.Queries, tenantID uuid.UUID, actorType string, actorID *uuid.UUID, e Entry) error {
	meta := e.Metadata
	if meta == nil {
		meta = map[string]any{}
	}
	b, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	var tt *string
	var tid *uuid.UUID
	if e.TargetType != "" {
		tt = &e.TargetType
	}
	if e.TargetID != uuid.Nil {
		tid = &e.TargetID
	}
	return q.InsertAudit(ctx, store.InsertAuditParams{
		TenantID: tenantID, ActorType: actorType, ActorID: actorID, Action: e.Action,
		TargetType: tt, TargetID: tid, Metadata: b,
	})
}
