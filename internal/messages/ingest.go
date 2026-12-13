// Package messages implements idempotent ingest with transactional fan-out.
package messages

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/httpx"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/store"
)

const MaxPayloadBytes = 256 * 1024

// Request is a validated publish request.
type Request struct {
	TenantID       uuid.UUID
	ApplicationID  uuid.UUID
	EventType      string
	Payload        json.RawMessage
	IdempotencyKey string // optional
	Traceparent    string // W3C trace context to continue in the worker
}

// Result is the publish response. Replayed is true when an idempotency key matched.
type Result struct {
	ID           uuid.UUID `json:"id"`
	EventType    string    `json:"event_type"`
	TasksCreated int64     `json:"tasks_created"`
	CreatedAt    time.Time `json:"created_at"`
	Replayed     bool      `json:"-"`
}

var (
	ErrIdempotencyConflict = httpx.NewProblem(http.StatusUnprocessableEntity, "idempotency-conflict",
		"Idempotency key reused", "This Idempotency-Key was already used with a different request body.")
	ErrUnknownEventType = httpx.NewProblem(http.StatusUnprocessableEntity, "unknown-event-type",
		"Unknown event type", "Define the event type with POST /v1/event-types before publishing it.")
)

// Service publishes messages.
type Service struct {
	pool *pgxpool.Pool
	now  func() time.Time
}

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool, now: time.Now} }

// RequestHash is SHA-256 over a canonical form of the request, so the same logical body
// with different whitespace or key order matches, while a different app or body does not.
func RequestHash(appID uuid.UUID, eventType string, payload json.RawMessage) ([]byte, error) {
	canon, err := Canonicalize(payload)
	if err != nil {
		return nil, err
	}
	h := sha256.New()
	h.Write([]byte(appID.String()))
	h.Write([]byte{0})
	h.Write([]byte(eventType))
	h.Write([]byte{0})
	h.Write(canon)
	return h.Sum(nil), nil
}

// Canonicalize re-encodes JSON with sorted object keys and no insignificant whitespace.
// Numbers are kept as their literal text (json.Number) so 1.0 and 1 stay distinct and large
// integers are not rounded through float64.
func Canonicalize(raw json.RawMessage) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	// encoding/json sorts map keys when marshalling map[string]any.
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// Publish runs the whole ingest in one transaction:
//  1. claim the idempotency key (ON CONFLICT DO NOTHING RETURNING message_id)
//  2. if it already existed: same hash -> replay the original result, else 422
//  3. insert the message and fan out one task per subscribed endpoint (INSERT ... SELECT)
//  4. pg_notify('delivery_ready'), which PostgreSQL delivers only when the tx commits
//
// Message and tasks commit together, so there is no window where an event exists without
// its deliveries (no dual write).
func (s *Service) Publish(ctx context.Context, r Request) (Result, error) {
	hash, err := RequestHash(r.ApplicationID, r.EventType, r.Payload)
	if err != nil {
		return Result{}, httpx.Validation(map[string]string{"payload": "must be valid JSON"})
	}
	msgID, err := uuid.NewV7()
	if err != nil {
		return Result{}, err
	}
	var res Result
	err = store.InTx(ctx, s.pool, func(q *store.Queries, _ pgx.Tx) error {
		if _, err := q.GetApp(ctx, store.GetAppParams{TenantID: r.TenantID, ID: r.ApplicationID}); err != nil {
			if store.IsNotFound(err) {
				return httpx.NotFound("Application")
			}
			return err
		}
		if r.IdempotencyKey != "" {
			_, err := q.ClaimIdempotencyKey(ctx, store.ClaimIdempotencyKeyParams{
				TenantID: r.TenantID, Key: r.IdempotencyKey, MessageID: msgID, RequestHash: hash})
			if store.IsNotFound(err) {
				res, err = s.replay(ctx, q, r, hash)
				return err
			}
			if err != nil {
				return err
			}
		}
		ok, err := q.EventTypeExists(ctx, store.EventTypeExistsParams{TenantID: r.TenantID, Name: r.EventType})
		if err != nil {
			return err
		}
		if !ok {
			return ErrUnknownEventType
		}
		m, err := q.InsertMessage(ctx, store.InsertMessageParams{ID: msgID, TenantID: r.TenantID,
			ApplicationID: r.ApplicationID, EventType: r.EventType, Payload: r.Payload})
		if err != nil {
			return err
		}
		var tp *string
		if r.Traceparent != "" {
			tp = &r.Traceparent
		}
		n, err := q.FanOutTasks(ctx, store.FanOutTasksParams{MessageID: m.ID, MessageCreatedAt: m.CreatedAt,
			Traceparent: tp, TenantID: r.TenantID, ApplicationID: r.ApplicationID, EventType: r.EventType})
		if err != nil {
			return err
		}
		if n > 0 {
			if err := q.NotifyDeliveryReady(ctx); err != nil {
				return err
			}
		}
		res = Result{ID: m.ID, EventType: m.EventType, TasksCreated: n, CreatedAt: m.CreatedAt}
		return nil
	})
	return res, err
}

func (s *Service) replay(ctx context.Context, q *store.Queries, r Request, hash []byte) (Result, error) {
	k, err := q.GetIdempotencyKey(ctx, store.GetIdempotencyKeyParams{TenantID: r.TenantID, Key: r.IdempotencyKey})
	if err != nil {
		return Result{}, err
	}
	if !bytes.Equal(k.RequestHash, hash) {
		return Result{}, ErrIdempotencyConflict
	}
	m, err := q.GetMessage(ctx, store.GetMessageParams{TenantID: r.TenantID, ID: k.MessageID})
	if err != nil {
		if store.IsNotFound(err) { // message aged out of retention while the key survived
			return Result{}, errors.New("idempotency key refers to a message past retention")
		}
		return Result{}, err
	}
	n, err := q.CountIngestTasks(ctx, store.CountIngestTasksParams{TenantID: r.TenantID, MessageID: m.ID})
	if err != nil {
		return Result{}, err
	}
	return Result{ID: m.ID, EventType: m.EventType, TasksCreated: n, CreatedAt: m.CreatedAt, Replayed: true}, nil
}
