package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/audit"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/breaker"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/httpx"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/messages"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/store"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/telemetry"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/tenancy"
)

func traceparent(r *http.Request) string { return telemetry.InjectTraceparent(r.Context()) }

func (s *Server) publish(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	appID, err := pathID(r, "app_id", "Application")
	if err != nil {
		return err
	}
	var in struct {
		EventType string          `json:"event_type"`
		Payload   json.RawMessage `json:"payload"`
	}
	// The whole request body is capped at 256 KB (+ a little for the envelope): 413 beyond.
	if err := httpx.DecodeJSON(w, r, &in, messages.MaxPayloadBytes+1024); err != nil {
		return err
	}
	if len(in.Payload) > messages.MaxPayloadBytes {
		return httpx.NewProblem(http.StatusRequestEntityTooLarge, "payload-too-large", "Payload too large", "payload must not exceed 256 KB.")
	}
	errs := map[string]string{}
	if !eventTypeRe.MatchString(in.EventType) {
		errs["event_type"] = "is required (1-100 characters of letters, digits, '.', '_' or '-')"
	}
	if len(in.Payload) == 0 || string(in.Payload) == "null" {
		errs["payload"] = "is required"
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if len(key) > 255 {
		errs["Idempotency-Key"] = "must be at most 255 characters"
	}
	if len(errs) > 0 {
		return httpx.Validation(errs)
	}
	res, err := s.Messages.Publish(r.Context(), messages.Request{TenantID: p.TenantID, ApplicationID: appID,
		EventType: in.EventType, Payload: in.Payload, IdempotencyKey: key, Traceparent: traceparent(r)})
	if err != nil {
		return err
	}
	if res.Replayed {
		w.Header().Set("Idempotent-Replayed", "true")
		httpx.WriteJSON(w, http.StatusOK, res)
		return nil
	}
	if s.Metrics != nil {
		s.Metrics.MessagesIngested.Inc()
	}
	httpx.WriteJSON(w, http.StatusAccepted, res)
	return nil
}

type messageDTO struct {
	ID            uuid.UUID       `json:"id"`
	ApplicationID uuid.UUID       `json:"application_id"`
	EventType     string          `json:"event_type"`
	Payload       json.RawMessage `json:"payload,omitempty"`
	CreatedAt     time.Time       `json:"created_at"`
}

func (s *Server) listAppMessages(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	app, err := s.loadApp(r, p)
	if err != nil {
		return err
	}
	return s.writeMessagePage(w, r, p, &app.ID)
}

func (s *Server) listMessages(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	var appID *uuid.UUID
	if v := r.URL.Query().Get("app_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return httpx.Validation(map[string]string{"app_id": "must be a UUID"})
		}
		appID = &id
	}
	return s.writeMessagePage(w, r, p, appID)
}

func (s *Server) writeMessagePage(w http.ResponseWriter, r *http.Request, p tenancy.Principal, appID *uuid.UUID) error {
	qv := r.URL.Query()
	after, err := parseTimeParam(r, "after")
	if err != nil {
		return err
	}
	before, err := parseTimeParam(r, "before")
	if err != nil {
		return err
	}
	cts, cid, err := decodeCursor(qv.Get("cursor"))
	if err != nil {
		return err
	}
	lim := limitParam(r)
	rows, err := s.q.ListMessages(r.Context(), store.ListMessagesParams{TenantID: p.TenantID, ApplicationID: appID,
		EventType: strOrNil(qv.Get("event_type")), After: after, Before: before, CursorTs: cts, CursorID: cid, Lim: lim + 1})
	if err != nil {
		return err
	}
	page := Page[messageDTO]{Data: []messageDTO{}}
	for i, m := range rows {
		if int32(i) == lim {
			prev := rows[i-1]
			page.NextCursor = encodeCursor(prev.CreatedAt, prev.ID)
			break
		}
		page.Data = append(page.Data, messageDTO{m.ID, m.ApplicationID, m.EventType, nil, m.CreatedAt})
	}
	httpx.WriteJSON(w, http.StatusOK, page)
	return nil
}

type taskDTO struct {
	ID             uuid.UUID  `json:"id"`
	EndpointID     uuid.UUID  `json:"endpoint_id"`
	EndpointURL    string     `json:"endpoint_url"`
	EndpointStatus string     `json:"endpoint_status"`
	Status         string     `json:"status"`
	AttemptCount   int32      `json:"attempt_count"`
	NextAttemptAt  time.Time  `json:"next_attempt_at"`
	LastOutcome    *string    `json:"last_outcome"`
	LastStatusCode *int32     `json:"last_status_code"`
	ReplayOf       *uuid.UUID `json:"replay_of"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

func (s *Server) loadMessage(r *http.Request, p tenancy.Principal) (store.Message, error) {
	id, err := pathID(r, "msg_id", "Message")
	if err != nil {
		return store.Message{}, err
	}
	m, err := s.q.GetMessage(r.Context(), store.GetMessageParams{TenantID: p.TenantID, ID: id})
	if store.IsNotFound(err) {
		return m, httpx.NotFound("Message")
	}
	return m, err
}

func (s *Server) getMessage(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	m, err := s.loadMessage(r, p)
	if err != nil {
		return err
	}
	tasks, err := s.q.ListTasksForMessage(r.Context(), store.ListTasksForMessageParams{TenantID: p.TenantID, MessageID: m.ID})
	if err != nil {
		return err
	}
	out := make([]taskDTO, 0, len(tasks))
	for _, t := range tasks {
		var lo *string
		if t.LastOutcome != nil {
			lo = ptr(string(*t.LastOutcome))
		}
		out = append(out, taskDTO{t.ID, t.EndpointID, t.EndpointUrl, string(t.EndpointStatus), string(t.Status), t.AttemptCount,
			t.NextAttemptAt, lo, t.LastStatusCode, t.ReplayOf, t.CreatedAt, t.UpdatedAt})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"id": m.ID, "application_id": m.ApplicationID, "event_type": m.EventType, "payload": m.Payload,
		"created_at": m.CreatedAt, "webhook_id": "msg_" + m.ID.String(), "tasks": out,
	})
	return nil
}

type attemptDTO struct {
	ID              uuid.UUID       `json:"id"`
	TaskID          uuid.UUID       `json:"task_id"`
	EndpointID      uuid.UUID       `json:"endpoint_id"`
	MessageID       *uuid.UUID      `json:"message_id,omitempty"`
	AttemptNo       int32           `json:"attempt_no"`
	StartedAt       time.Time       `json:"started_at"`
	DurationMs      *int32          `json:"duration_ms"`
	Outcome         string          `json:"outcome"`
	StatusCode      *int32          `json:"status_code"`
	ResponseSnippet *string         `json:"response_snippet"`
	ErrorDetail     *string         `json:"error_detail"`
	RequestHeaders  json.RawMessage `json:"request_headers"`
}

func (s *Server) messageAttempts(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	m, err := s.loadMessage(r, p)
	if err != nil {
		return err
	}
	rows, err := s.q.ListAttemptsForMessage(r.Context(), store.ListAttemptsForMessageParams{TenantID: p.TenantID,
		MessageID: m.ID, MessageCreatedAt: m.CreatedAt.Add(-time.Minute)})
	if err != nil {
		return err
	}
	out := make([]attemptDTO, 0, len(rows))
	for _, a := range rows {
		out = append(out, attemptDTO{a.ID, a.TaskID, a.EndpointID, &m.ID, a.AttemptNo, a.StartedAt, a.DurationMs,
			string(a.Outcome), a.StatusCode, a.ResponseSnippet, a.ErrorDetail, a.RequestHeaders})
	}
	httpx.WriteJSON(w, http.StatusOK, Page[attemptDTO]{Data: out})
	return nil
}

func (s *Server) endpointAttempts(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	epID, err := pathID(r, "ep_id", "Endpoint")
	if err != nil {
		return err
	}
	if _, err := s.q.GetEndpointByID(r.Context(), store.GetEndpointByIDParams{TenantID: p.TenantID, ID: epID}); err != nil {
		if store.IsNotFound(err) {
			return httpx.NotFound("Endpoint")
		}
		return err
	}
	var outcome *store.AttemptOutcome
	if v := r.URL.Query().Get("outcome"); v != "" {
		o := store.AttemptOutcome(v)
		if !o.Valid() {
			return httpx.Validation(map[string]string{"outcome": "unknown outcome"})
		}
		outcome = &o
	}
	cts, cid, err := decodeCursor(r.URL.Query().Get("cursor"))
	if err != nil {
		return err
	}
	lim := limitParam(r)
	rows, err := s.q.ListAttemptsForEndpoint(r.Context(), store.ListAttemptsForEndpointParams{TenantID: p.TenantID,
		EndpointID: epID, Outcome: outcome, CursorTs: cts, CursorID: cid, Lim: lim + 1})
	if err != nil {
		return err
	}
	page := Page[attemptDTO]{Data: []attemptDTO{}}
	for i, a := range rows {
		if int32(i) == lim {
			prev := rows[i-1]
			page.NextCursor = encodeCursor(prev.StartedAt, prev.ID)
			break
		}
		page.Data = append(page.Data, attemptDTO{a.ID, a.TaskID, a.EndpointID, ptr(a.MessageID), a.AttemptNo, a.StartedAt,
			a.DurationMs, string(a.Outcome), a.StatusCode, a.ResponseSnippet, a.ErrorDetail, a.RequestHeaders})
	}
	httpx.WriteJSON(w, http.StatusOK, page)
	return nil
}

// ---- replay -----------------------------------------------------------------------------

type replayInput struct {
	Since    time.Time `json:"since"`
	Until    time.Time `json:"until"`
	Statuses []string  `json:"statuses"`
}

const maxReplayWindow = 31 * 24 * time.Hour

func parseReplay(since, until time.Time, statuses []string) ([]store.TaskStatus, error) {
	errs := map[string]string{}
	if since.IsZero() || until.IsZero() || !since.Before(until) {
		errs["since"] = "since and until are required and since must be before until"
	} else if until.Sub(since) > maxReplayWindow {
		errs["until"] = "the window must be at most 31 days"
	}
	var out []store.TaskStatus
	for _, s := range statuses {
		st := store.TaskStatus(s)
		if st != store.TaskStatusDead && st != store.TaskStatusSucceeded && st != store.TaskStatusCancelled {
			errs["statuses"] = "only dead, succeeded and cancelled tasks can be replayed"
		}
		out = append(out, st)
	}
	if len(statuses) == 0 {
		errs["statuses"] = "at least one status is required"
	}
	if len(errs) > 0 {
		return nil, httpx.Validation(errs)
	}
	return out, nil
}

type replayJobDTO struct {
	ID           uuid.UUID  `json:"id"`
	EndpointID   uuid.UUID  `json:"endpoint_id"`
	Since        time.Time  `json:"since"`
	Until        time.Time  `json:"until"`
	Statuses     []string   `json:"statuses"`
	State        string     `json:"state"`
	TasksCreated int32      `json:"tasks_created"`
	Error        *string    `json:"error"`
	CreatedAt    time.Time  `json:"created_at"`
	StartedAt    *time.Time `json:"started_at"`
	FinishedAt   *time.Time `json:"finished_at"`
}

func toReplayDTO(j store.ReplayJob) replayJobDTO {
	st := make([]string, len(j.Statuses))
	for i, s := range j.Statuses {
		st[i] = string(s)
	}
	return replayJobDTO{j.ID, j.EndpointID, j.Since, j.Until, st, string(j.State), j.TasksCreated, j.Error, j.CreatedAt, j.StartedAt, j.FinishedAt}
}

func (s *Server) createReplay(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	ep, err := s.loadEndpoint(r, p)
	if err != nil {
		return err
	}
	var in replayInput
	if err := httpx.DecodeJSON(w, r, &in, maxBody); err != nil {
		return err
	}
	statuses, err := parseReplay(in.Since, in.Until, in.Statuses)
	if err != nil {
		return err
	}
	var requestedBy *uuid.UUID
	if p.Kind == tenancy.KindUser {
		requestedBy = &p.UserID
	}
	var job store.ReplayJob
	err = store.InTx(r.Context(), s.Pool, func(q *store.Queries, _ pgx.Tx) error {
		var err error
		job, err = q.CreateReplayJob(r.Context(), store.CreateReplayJobParams{TenantID: p.TenantID, EndpointID: ep.ID,
			RequestedBy: requestedBy, Since: in.Since, Until: in.Until, Statuses: statuses})
		if err != nil {
			return err
		}
		return audit.Record(r.Context(), q, p, audit.Entry{Action: "replay.requested", TargetType: "endpoint", TargetID: ep.ID,
			Metadata: map[string]any{"replay_job_id": job.ID, "since": in.Since, "until": in.Until, "statuses": in.Statuses}})
	})
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusAccepted, toReplayDTO(job))
	return nil
}

func (s *Server) previewReplay(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	ep, err := s.loadEndpoint(r, p)
	if err != nil {
		return err
	}
	since, err := parseTimeParam(r, "since")
	if err != nil {
		return err
	}
	until, err := parseTimeParam(r, "until")
	if err != nil {
		return err
	}
	if since == nil || until == nil {
		return httpx.Validation(map[string]string{"since": "since and until are required"})
	}
	statuses, err := parseReplay(*since, *until, strings.Split(r.URL.Query().Get("statuses"), ","))
	if err != nil {
		return err
	}
	n, err := s.q.CountReplayCandidates(r.Context(), store.CountReplayCandidatesParams{TenantID: p.TenantID, EndpointID: ep.ID,
		Statuses: statuses, Since: *since, Until: *until})
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]int64{"count": n})
	return nil
}

func (s *Server) getReplayJob(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	id, err := pathID(r, "id", "Replay job")
	if err != nil {
		return err
	}
	j, err := s.q.GetReplayJob(r.Context(), store.GetReplayJobParams{TenantID: p.TenantID, ID: id})
	if err != nil {
		if store.IsNotFound(err) {
			return httpx.NotFound("Replay job")
		}
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, toReplayDTO(j))
	return nil
}

// ---- overview & health ------------------------------------------------------------------

type periodDTO struct {
	Messages    int64    `json:"messages"`
	Attempts    int64    `json:"attempts"`
	Successes   int64    `json:"successes"`
	SuccessRate *float64 `json:"success_rate"`
	LagP95Ms    *float64 `json:"lag_p95_ms"`
}

func toPeriod(o store.TenantOverviewRow) periodDTO {
	d := periodDTO{Messages: o.Messages, Attempts: o.Attempts, Successes: o.Successes}
	if o.Attempts > 0 {
		d.SuccessRate = ptr(float64(o.Successes) / float64(o.Attempts))
		d.LagP95Ms = ptr(o.LagP95Ms)
	}
	return d
}

func (s *Server) overview(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	ctx := r.Context()
	now := s.now()
	win := 24 * time.Hour
	cur, err := s.q.TenantOverview(ctx, store.TenantOverviewParams{TenantID: p.TenantID, Since: now.Add(-win), Until: now})
	if err != nil {
		return err
	}
	prev, err := s.q.TenantOverview(ctx, store.TenantOverviewParams{TenantID: p.TenantID, Since: now.Add(-2 * win), Until: now.Add(-win)})
	if err != nil {
		return err
	}
	pending, err := s.q.TenantPendingTasks(ctx, p.TenantID)
	if err != nil {
		return err
	}
	series, err := s.q.OutcomeTimeseries(ctx, store.OutcomeTimeseriesParams{BucketSeconds: 3600, TenantID: p.TenantID, Since: now.Add(-win)})
	if err != nil {
		return err
	}
	attention, err := s.q.NeedsAttention(ctx, p.TenantID)
	if err != nil {
		return err
	}
	openBreakers, breakerKnown := s.countOpenBreakers(ctx, p.TenantID)
	type pt struct {
		Bucket  time.Time `json:"bucket"`
		Outcome string    `json:"outcome"`
		Count   int64     `json:"count"`
	}
	pts := make([]pt, 0, len(series))
	for _, x := range series {
		pts = append(pts, pt{x.Bucket, string(x.Outcome), x.N})
	}
	type att struct {
		EndpointID      uuid.UUID  `json:"endpoint_id"`
		ApplicationID   uuid.UUID  `json:"application_id"`
		ApplicationName string     `json:"application_name"`
		URL             string     `json:"url"`
		Status          string     `json:"status"`
		Reason          *string    `json:"reason"`
		FailingSince    *time.Time `json:"failing_since"`
	}
	atts := make([]att, 0, len(attention))
	for _, a := range attention {
		reason := a.DisabledReason
		if reason == nil && a.FailingSince != nil {
			reason = ptr("Failing: at least half of recent attempts failed")
		}
		if reason == nil && a.Status == store.EndpointStatusPaused {
			reason = ptr("Paused by an operator")
		}
		atts = append(atts, att{a.ID, a.ApplicationID, a.ApplicationName, a.Url, string(a.Status), reason, a.FailingSince})
	}
	var ob *int
	if breakerKnown {
		ob = &openBreakers
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"window": "24h", "current": toPeriod(cur), "previous": toPeriod(prev), "pending_tasks": pending,
		"open_breakers": ob, "outcome_series": pts, "needs_attention": atts, "generated_at": now,
	})
	return nil
}

func (s *Server) countOpenBreakers(ctx context.Context, tenantID uuid.UUID) (int, bool) {
	if s.Breaker == nil {
		return 0, false
	}
	eps, err := s.q.ListTenantEndpointIDs(ctx, tenantID)
	if err != nil {
		return 0, false
	}
	n := 0
	for _, e := range eps {
		st, err := s.Breaker.State(ctx, e.ID.String())
		if err != nil {
			return 0, false
		}
		if st == breaker.Open || st == breaker.HalfOpen {
			n++
		}
	}
	return n, true
}

func (s *Server) healthz(w http.ResponseWriter, _ *http.Request) error {
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	return nil
}

// readyz checks PostgreSQL and (when configured) Redis. Redis being down degrades rate
// limiting and breakers to local state, so it reports "degraded" but stays ready.
func (s *Server) readyz(w http.ResponseWriter, r *http.Request) error {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	checks := map[string]string{"postgres": "ok", "redis": "not_configured"}
	status := http.StatusOK
	if err := s.Pool.Ping(ctx); err != nil {
		checks["postgres"] = "unavailable"
		status = http.StatusServiceUnavailable
		w.Header().Set("Retry-After", "5")
	}
	if s.Redis != nil {
		if err := s.Redis.Ping(ctx).Err(); err != nil {
			checks["redis"] = "degraded"
		} else {
			checks["redis"] = "ok"
		}
	}
	httpx.WriteJSON(w, status, map[string]any{"status": map[bool]string{true: "ready", false: "not_ready"}[status == 200], "checks": checks})
	return nil
}
