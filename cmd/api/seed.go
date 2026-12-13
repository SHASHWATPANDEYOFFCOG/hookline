package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/auth"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/endpoints"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/messages"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/store"
)

// seed creates a clearly labelled demo tenant for LOCAL use. It refuses to run in
// production. The receiver URL defaults to the local chaos receiver.
func seed(ctx context.Context, pool *pgxpool.Pool, secrets *endpoints.Secrets, logger *slog.Logger) error {
	if os.Getenv("HOOKLINE_ENV") == "production" {
		return fmt.Errorf("seed refuses to run with HOOKLINE_ENV=production")
	}
	email := envOr("SEED_EMAIL", "demo@hookline.local")
	password := envOr("SEED_PASSWORD", "demo-password-123")
	receiver := envOr("SEED_RECEIVER_URL", "http://localhost:9000/hooks")
	hash, err := auth.HashPassword(password, auth.DefaultArgon2)
	if err != nil {
		return err
	}
	var tenantID, appID uuid.UUID
	err = store.InTx(ctx, pool, func(q *store.Queries, _ pgx.Tx) error {
		if _, err := q.GetUserByEmail(ctx, email); err == nil {
			return fmt.Errorf("demo user %s already exists; nothing to do", email)
		}
		u, err := q.CreateUser(ctx, store.CreateUserParams{Email: email, PasswordHash: hash})
		if err != nil {
			return err
		}
		t, err := q.CreateTenant(ctx, "Demo tenant (seed data)")
		if err != nil {
			return err
		}
		tenantID = t.ID
		if err := q.CreateMembership(ctx, store.CreateMembershipParams{TenantID: t.ID, UserID: u.ID, Role: store.MemberRoleOwner}); err != nil {
			return err
		}
		for _, et := range []string{"invoice.paid", "invoice.voided", "customer.created"} {
			if _, err := q.CreateEventType(ctx, store.CreateEventTypeParams{TenantID: t.ID, Name: et, Description: ptr("Demo event type (seed data)")}); err != nil {
				return err
			}
		}
		app, err := q.CreateApp(ctx, store.CreateAppParams{TenantID: t.ID, Name: "Demo invoicing app (seed data)"})
		if err != nil {
			return err
		}
		appID = app.ID
		for i, path := range []string{"/hooks/a", "/hooks/b", "/hooks/c"} {
			ep, err := q.CreateEndpoint(ctx, store.CreateEndpointParams{TenantID: t.ID, ApplicationID: app.ID,
				Url: receiver + path[len("/hooks"):], Description: ptr(fmt.Sprintf("Demo receiver %d (seed data)", i+1)), RateLimitPerSec: 20})
			if err != nil {
				return err
			}
			if _, err := secrets.Create(ctx, q, ep.ID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	svc := messages.NewService(pool)
	for i := 0; i < 5; i++ {
		payload, _ := json.Marshal(map[string]any{"invoice_id": fmt.Sprintf("inv_demo_%d", i), "amount": 4999, "currency": "INR", "seed": true})
		if _, err := svc.Publish(ctx, messages.Request{TenantID: tenantID, ApplicationID: appID, EventType: "invoice.paid",
			Payload: payload, IdempotencyKey: fmt.Sprintf("seed-%d", i)}); err != nil {
			return err
		}
	}
	logger.Info("seeded demo data (local use only)", "email", email, "tenant_id", tenantID, "app_id", appID)
	return nil
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func ptr[T any](v T) *T { return &v }
