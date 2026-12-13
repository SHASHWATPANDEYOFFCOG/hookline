package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/audit"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/breaker"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/httpx"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/ssrf"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/store"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/tenancy"
)

var eventTypeRe = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,100}$`)

// TestEventType is reserved for POST .../test and bypasses the event catalogue.
const TestEventType = "hookline.test"

// ---- event types ------------------------------------------------------------------------

type eventTypeDTO struct {
	ID          uuid.UUID  `json:"id"`
	Name        string     `json:"name"`
	Description *string    `json:"description"`
	ArchivedAt  *time.Time `json:"archived_at"`
	CreatedAt   time.Time  `json:"created_at"`
}

func toEventTypeDTO(e store.EventType) eventTypeDTO {
	return eventTypeDTO{e.ID, e.Name, e.Description, e.ArchivedAt, e.CreatedAt}
}

func (s *Server) listEventTypes(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	rows, err := s.q.ListEventTypes(r.Context(), p.TenantID)
	if err != nil {
		return err
	}
	out := make([]eventTypeDTO, 0, len(rows))
	for _, e := range rows {
		out = append(out, toEventTypeDTO(e))
	}
	httpx.WriteJSON(w, http.StatusOK, Page[eventTypeDTO]{Data: out})
	return nil
}

func (s *Server) createEventType(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	var in struct {
		Name        string  `json:"name"`
		Description *string `json:"description"`
	}
	if err := httpx.DecodeJSON(w, r, &in, maxBody); err != nil {
		return err
	}
	if !eventTypeRe.MatchString(in.Name) || in.Name == TestEventType {
		return httpx.Validation(map[string]string{"name": "1-100 characters of letters, digits, '.', '_' or '-' (hookline.test is reserved)"})
	}
	if in.Description != nil && len(*in.Description) > 500 {
		return httpx.Validation(map[string]string{"description": "must be at most 500 characters"})
	}
	var et store.EventType
	err := store.InTx(r.Context(), s.Pool, func(q *store.Queries, _ pgx.Tx) error {
		var err error
		et, err = q.CreateEventType(r.Context(), store.CreateEventTypeParams{TenantID: p.TenantID, Name: in.Name, Description: in.Description})
		if err != nil {
			if store.IsUniqueViolation(err, "") {
				return httpx.Conflict("event-type-exists", "An event type with this name already exists.")
			}
			return err
		}
		return audit.Record(r.Context(), q, p, audit.Entry{Action: "event_type.created", TargetType: "event_type", TargetID: et.ID,
			Metadata: map[string]any{"name": et.Name}})
	})
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusCreated, toEventTypeDTO(et))
	return nil
}

func (s *Server) updateEventType(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	id, err := pathID(r, "id", "Event type")
	if err != nil {
		return err
	}
	var in struct {
		Archived bool `json:"archived"`
	}
	if err := httpx.DecodeJSON(w, r, &in, maxBody); err != nil {
		return err
	}
	et, err := s.q.SetEventTypeArchived(r.Context(), store.SetEventTypeArchivedParams{Archived: in.Archived, TenantID: p.TenantID, ID: id})
	if err != nil {
		if store.IsNotFound(err) {
			return httpx.NotFound("Event type")
		}
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, toEventTypeDTO(et))
	return nil
}

// ---- applications -----------------------------------------------------------------------

type appDTO struct {
	ID            uuid.UUID  `json:"id"`
	Name          string     `json:"name"`
	ExternalUID   *string    `json:"external_uid"`
	CreatedAt     time.Time  `json:"created_at"`
	EndpointCount *int64     `json:"endpoint_count,omitempty"`
	Attempts24h   *int64     `json:"attempts_24h,omitempty"`
	SuccessRate   *float64   `json:"success_rate_24h"`
	LastMessageAt *time.Time `json:"last_message_at"`
}

func (s *Server) listApps(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	cursor, err := uuidCursor(r.URL.Query().Get("cursor"))
	if err != nil {
		return err
	}
	lim := limitParam(r)
	rows, err := s.q.ListAppsWithStats(r.Context(), store.ListAppsWithStatsParams{TenantID: p.TenantID, Cursor: cursor,
		Search: strOrNil(strings.TrimSpace(r.URL.Query().Get("search"))), Lim: lim + 1})
	if err != nil {
		return err
	}
	page := Page[appDTO]{Data: []appDTO{}}
	for i, a := range rows {
		if int32(i) == lim {
			page.NextCursor = rows[i-1].ID.String()
			break
		}
		d := appDTO{ID: a.ID, Name: a.Name, ExternalUID: a.ExternalUid, CreatedAt: a.CreatedAt,
			EndpointCount: ptr(a.EndpointCount), Attempts24h: ptr(a.Attempts24h)}
		if a.Attempts24h > 0 {
			d.SuccessRate = ptr(float64(a.Successes24h) / float64(a.Attempts24h))
		}
		if a.LastMessageAt.Unix() > 0 { // epoch sentinel = no messages yet
			d.LastMessageAt = ptr(a.LastMessageAt)
		}
		page.Data = append(page.Data, d)
	}
	httpx.WriteJSON(w, http.StatusOK, page)
	return nil
}

type appInput struct {
	Name        *string `json:"name"`
	ExternalUID *string `json:"external_uid"`
}

func (in appInput) validate(create bool) map[string]string {
	errs := map[string]string{}
	if in.Name != nil {
		*in.Name = strings.TrimSpace(*in.Name)
	}
	if (create && in.Name == nil) || (in.Name != nil && (*in.Name == "" || len(*in.Name) > 200)) {
		errs["name"] = "is required (1-200 characters)"
	}
	if in.ExternalUID != nil && (len(*in.ExternalUID) == 0 || len(*in.ExternalUID) > 200) {
		errs["external_uid"] = "must be 1-200 characters"
	}
	return errs
}

func (s *Server) createApp(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	var in appInput
	if err := httpx.DecodeJSON(w, r, &in, maxBody); err != nil {
		return err
	}
	if errs := in.validate(true); len(errs) > 0 {
		return httpx.Validation(errs)
	}
	var app store.Application
	err := store.InTx(r.Context(), s.Pool, func(q *store.Queries, _ pgx.Tx) error {
		var err error
		app, err = q.CreateApp(r.Context(), store.CreateAppParams{TenantID: p.TenantID, Name: *in.Name, ExternalUid: in.ExternalUID})
		if err != nil {
			if store.IsUniqueViolation(err, "") {
				return httpx.Conflict("external-uid-taken", "Another application already uses this external_uid.")
			}
			return err
		}
		return audit.Record(r.Context(), q, p, audit.Entry{Action: "app.created", TargetType: "application", TargetID: app.ID,
			Metadata: map[string]any{"name": app.Name}})
	})
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusCreated, appDTO{ID: app.ID, Name: app.Name, ExternalUID: app.ExternalUid, CreatedAt: app.CreatedAt})
	return nil
}

func (s *Server) loadApp(r *http.Request, p tenancy.Principal) (store.Application, error) {
	id, err := pathID(r, "app_id", "Application")
	if err != nil {
		return store.Application{}, err
	}
	app, err := s.q.GetApp(r.Context(), store.GetAppParams{TenantID: p.TenantID, ID: id})
	if store.IsNotFound(err) {
		return app, httpx.NotFound("Application")
	}
	return app, err
}

func (s *Server) getApp(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	app, err := s.loadApp(r, p)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, appDTO{ID: app.ID, Name: app.Name, ExternalUID: app.ExternalUid, CreatedAt: app.CreatedAt})
	return nil
}

func (s *Server) updateApp(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	app, err := s.loadApp(r, p)
	if err != nil {
		return err
	}
	var in appInput
	if err := httpx.DecodeJSON(w, r, &in, maxBody); err != nil {
		return err
	}
	if errs := in.validate(false); len(errs) > 0 {
		return httpx.Validation(errs)
	}
	updated, err := s.q.UpdateApp(r.Context(), store.UpdateAppParams{Name: in.Name, ExternalUid: in.ExternalUID, TenantID: p.TenantID, ID: app.ID})
	if err != nil {
		if store.IsUniqueViolation(err, "") {
			return httpx.Conflict("external-uid-taken", "Another application already uses this external_uid.")
		}
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, appDTO{ID: updated.ID, Name: updated.Name, ExternalUID: updated.ExternalUid, CreatedAt: updated.CreatedAt})
	return nil
}

func (s *Server) deleteApp(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	app, err := s.loadApp(r, p)
	if err != nil {
		return err
	}
	err = store.InTx(r.Context(), s.Pool, func(q *store.Queries, _ pgx.Tx) error {
		if _, err := q.DeleteApp(r.Context(), store.DeleteAppParams{TenantID: p.TenantID, ID: app.ID}); err != nil {
			return err
		}
		return audit.Record(r.Context(), q, p, audit.Entry{Action: "app.deleted", TargetType: "application", TargetID: app.ID,
			Metadata: map[string]any{"name": app.Name}})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// ---- endpoints --------------------------------------------------------------------------

type endpointDTO struct {
	ID              uuid.UUID  `json:"id"`
	ApplicationID   uuid.UUID  `json:"application_id"`
	URL             string     `json:"url"`
	Description     *string    `json:"description"`
	EventTypeFilter []string   `json:"event_type_filter"`
	RateLimitPerSec int32      `json:"rate_limit_per_sec"`
	Status          string     `json:"status"`
	DisabledReason  *string    `json:"disabled_reason"`
	FailingSince    *time.Time `json:"failing_since"`
	BreakerState    string     `json:"breaker_state"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

func (s *Server) toEndpointDTO(r *http.Request, e store.Endpoint) endpointDTO {
	st := breaker.Unknown
	if s.Breaker != nil {
		if v, err := s.Breaker.State(r.Context(), e.ID.String()); err == nil {
			st = v
		}
	}
	var filter []string
	if e.EventTypeFilter != nil { // keep NULL (= all events) distinct from an empty list
		filter = e.EventTypeFilter
	}
	return endpointDTO{e.ID, e.ApplicationID, e.Url, e.Description, filter, e.RateLimitPerSec, string(e.Status),
		e.DisabledReason, e.FailingSince, string(st), e.CreatedAt, e.UpdatedAt}
}

type endpointInput struct {
	URL             *string   `json:"url"`
	Description     *string   `json:"description"`
	EventTypeFilter *[]string `json:"event_type_filter"` // omitted = unchanged, null/[] handled below
	RateLimitPerSec *int32    `json:"rate_limit_per_sec"`
	filterSet       bool
}

// UnmarshalJSON records whether event_type_filter was present (so null can clear it).
func (e *endpointInput) UnmarshalJSON(b []byte) error {
	type plain endpointInput
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	var p plain
	if err := dec.Decode(&p); err != nil {
		return err
	}
	*e = endpointInput(p)
	_, e.filterSet = raw["event_type_filter"]
	return nil
}

func (s *Server) validateEndpoint(r *http.Request, p tenancy.Principal, in *endpointInput, create bool) error {
	errs := map[string]string{}
	if create && in.URL == nil {
		errs["url"] = "is required"
	}
	if in.URL != nil {
		*in.URL = strings.TrimSpace(*in.URL)
		u, err := s.SSRF.ValidateURL(r.Context(), *in.URL)
		if err != nil {
			errs["url"] = err.Error()
			if errors.Is(err, ssrf.ErrBlocked) {
				errs["url"] = "points to a private, loopback or link-local address, which is not allowed"
			}
		} else {
			*in.URL = u.String()
		}
	}
	if in.Description != nil && len(*in.Description) > 500 {
		errs["description"] = "must be at most 500 characters"
	}
	if in.RateLimitPerSec != nil && (*in.RateLimitPerSec < 1 || *in.RateLimitPerSec > 1000) {
		errs["rate_limit_per_sec"] = "must be between 1 and 1000"
	}
	if in.EventTypeFilter != nil {
		for _, name := range *in.EventTypeFilter {
			ok, err := s.q.EventTypeExists(r.Context(), store.EventTypeExistsParams{TenantID: p.TenantID, Name: name})
			if err != nil {
				return err
			}
			if !ok {
				errs["event_type_filter"] = "unknown event type " + name
			}
		}
		if len(*in.EventTypeFilter) > 100 {
			errs["event_type_filter"] = "at most 100 event types"
		}
	}
	if len(errs) > 0 {
		return httpx.Validation(errs)
	}
	return nil
}

func filterValue(in endpointInput) []string {
	if in.EventTypeFilter == nil || len(*in.EventTypeFilter) == 0 {
		return nil // NULL = all event types
	}
	return *in.EventTypeFilter
}

func (s *Server) listEndpoints(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	app, err := s.loadApp(r, p)
	if err != nil {
		return err
	}
	rows, err := s.q.ListEndpoints(r.Context(), store.ListEndpointsParams{TenantID: p.TenantID, ApplicationID: app.ID})
	if err != nil {
		return err
	}
	out := make([]endpointDTO, 0, len(rows))
	for _, e := range rows {
		out = append(out, s.toEndpointDTO(r, e))
	}
	httpx.WriteJSON(w, http.StatusOK, Page[endpointDTO]{Data: out})
	return nil
}

func (s *Server) createEndpoint(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	app, err := s.loadApp(r, p)
	if err != nil {
		return err
	}
	var in endpointInput
	if err := httpx.DecodeJSON(w, r, &in, maxBody); err != nil {
		return err
	}
	if err := s.validateEndpoint(r, p, &in, true); err != nil {
		return err
	}
	rate := int32(20)
	if in.RateLimitPerSec != nil {
		rate = *in.RateLimitPerSec
	}
	var ep store.Endpoint
	err = store.InTx(r.Context(), s.Pool, func(q *store.Queries, _ pgx.Tx) error {
		var err error
		ep, err = q.CreateEndpoint(r.Context(), store.CreateEndpointParams{TenantID: p.TenantID, ApplicationID: app.ID,
			Url: *in.URL, Description: in.Description, EventTypeFilter: filterValue(in), RateLimitPerSec: rate})
		if err != nil {
			return err
		}
		if _, err := s.Secrets.Create(r.Context(), q, ep.ID); err != nil {
			return err
		}
		return audit.Record(r.Context(), q, p, audit.Entry{Action: "endpoint.created", TargetType: "endpoint", TargetID: ep.ID,
			Metadata: map[string]any{"url": ep.Url, "application_id": app.ID}})
	})
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusCreated, s.toEndpointDTO(r, ep))
	return nil
}

func (s *Server) loadEndpoint(r *http.Request, p tenancy.Principal) (store.Endpoint, error) {
	appID, err := pathID(r, "app_id", "Endpoint")
	if err != nil {
		return store.Endpoint{}, err
	}
	epID, err := pathID(r, "ep_id", "Endpoint")
	if err != nil {
		return store.Endpoint{}, err
	}
	ep, err := s.q.GetEndpoint(r.Context(), store.GetEndpointParams{TenantID: p.TenantID, ApplicationID: appID, ID: epID})
	if store.IsNotFound(err) {
		return ep, httpx.NotFound("Endpoint")
	}
	return ep, err
}

func (s *Server) getEndpoint(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	ep, err := s.loadEndpoint(r, p)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, s.toEndpointDTO(r, ep))
	return nil
}

func (s *Server) updateEndpoint(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	ep, err := s.loadEndpoint(r, p)
	if err != nil {
		return err
	}
	var in endpointInput
	if err := httpx.DecodeJSON(w, r, &in, maxBody); err != nil {
		return err
	}
	if err := s.validateEndpoint(r, p, &in, false); err != nil {
		return err
	}
	var updated store.Endpoint
	err = store.InTx(r.Context(), s.Pool, func(q *store.Queries, _ pgx.Tx) error {
		var err error
		updated, err = q.UpdateEndpoint(r.Context(), store.UpdateEndpointParams{Url: in.URL, Description: in.Description,
			SetFilter: in.filterSet, EventTypeFilter: filterValue(in), RateLimitPerSec: in.RateLimitPerSec,
			TenantID: p.TenantID, ApplicationID: ep.ApplicationID, ID: ep.ID})
		if err != nil {
			return err
		}
		return audit.Record(r.Context(), q, p, audit.Entry{Action: "endpoint.updated", TargetType: "endpoint", TargetID: ep.ID})
	})
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, s.toEndpointDTO(r, updated))
	return nil
}

func (s *Server) deleteEndpoint(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	ep, err := s.loadEndpoint(r, p)
	if err != nil {
		return err
	}
	err = store.InTx(r.Context(), s.Pool, func(q *store.Queries, _ pgx.Tx) error {
		if _, err := q.DeleteEndpoint(r.Context(), store.DeleteEndpointParams{TenantID: p.TenantID, ApplicationID: ep.ApplicationID, ID: ep.ID}); err != nil {
			return err
		}
		return audit.Record(r.Context(), q, p, audit.Entry{Action: "endpoint.deleted", TargetType: "endpoint", TargetID: ep.ID,
			Metadata: map[string]any{"url": ep.Url}})
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) rotateSecret(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	ep, err := s.loadEndpoint(r, p)
	if err != nil {
		return err
	}
	var secret string
	var oldExpires time.Time
	err = store.InTx(r.Context(), s.Pool, func(q *store.Queries, tx pgx.Tx) error {
		// Lock the endpoint row so concurrent rotations serialise.
		if _, err := tx.Exec(r.Context(), "SELECT 1 FROM endpoints WHERE id = $1 FOR UPDATE", ep.ID); err != nil {
			return err
		}
		var err error
		secret, oldExpires, err = s.Secrets.Rotate(r.Context(), q, ep.ID, s.now())
		if err != nil {
			return err
		}
		return audit.Record(r.Context(), q, p, audit.Entry{Action: "endpoint.secret_rotated", TargetType: "endpoint", TargetID: ep.ID,
			Metadata: map[string]any{"previous_secret_expires_at": oldExpires}})
	})
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"secret": secret, "previous_secret_expires_at": oldExpires})
	return nil
}

func (s *Server) revealSecret(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	ep, err := s.loadEndpoint(r, p)
	if err != nil {
		return err
	}
	var resp map[string]any
	err = store.InTx(r.Context(), s.Pool, func(q *store.Queries, _ pgx.Tx) error {
		act, err := s.Secrets.Active(r.Context(), q, ep.ID)
		if err != nil {
			return err
		}
		if len(act) == 0 {
			return httpx.NotFound("Secret")
		}
		var previous []map[string]any
		for _, a := range act[1:] {
			previous = append(previous, map[string]any{"created_at": a.CreatedAt, "expires_at": a.ExpiresAt})
		}
		resp = map[string]any{"secret": act[0].Secret, "created_at": act[0].CreatedAt, "previous": previous}
		return audit.Record(r.Context(), q, p, audit.Entry{Action: "endpoint.secret_revealed", TargetType: "endpoint", TargetID: ep.ID})
	})
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
	return nil
}

func (s *Server) setStatus(w http.ResponseWriter, r *http.Request, p tenancy.Principal, status store.EndpointStatus, action string) error {
	ep, err := s.loadEndpoint(r, p)
	if err != nil {
		return err
	}
	var updated store.Endpoint
	err = store.InTx(r.Context(), s.Pool, func(q *store.Queries, _ pgx.Tx) error {
		var err error
		updated, err = q.SetEndpointStatus(r.Context(), store.SetEndpointStatusParams{Status: status, TenantID: p.TenantID, ID: ep.ID})
		if err != nil {
			return err
		}
		if status == store.EndpointStatusActive {
			if err := q.NotifyDeliveryReady(r.Context()); err != nil { // wake workers for deferred tasks
				return err
			}
		}
		return audit.Record(r.Context(), q, p, audit.Entry{Action: action, TargetType: "endpoint", TargetID: ep.ID,
			Metadata: map[string]any{"previous_status": ep.Status}})
	})
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, s.toEndpointDTO(r, updated))
	return nil
}

func (s *Server) pauseEndpoint(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	return s.setStatus(w, r, p, store.EndpointStatusPaused, "endpoint.paused")
}

func (s *Server) resumeEndpoint(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	return s.setStatus(w, r, p, store.EndpointStatusActive, "endpoint.resumed")
}

// testEndpoint publishes a hookline.test message to this one endpoint.
func (s *Server) testEndpoint(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	ep, err := s.loadEndpoint(r, p)
	if err != nil {
		return err
	}
	if ep.Status == store.EndpointStatusDisabled {
		return httpx.Conflict("endpoint-disabled", "Resume the endpoint before sending a test event.")
	}
	msgID, err := uuid.NewV7()
	if err != nil {
		return err
	}
	payload, _ := json.Marshal(map[string]any{"type": TestEventType, "endpoint_id": ep.ID, "sent_at": s.now().UTC()})
	var res map[string]any
	err = store.InTx(r.Context(), s.Pool, func(q *store.Queries, _ pgx.Tx) error {
		m, err := q.InsertMessage(r.Context(), store.InsertMessageParams{ID: msgID, TenantID: p.TenantID,
			ApplicationID: ep.ApplicationID, EventType: TestEventType, Payload: payload})
		if err != nil {
			return err
		}
		t, err := q.InsertSingleTask(r.Context(), store.InsertSingleTaskParams{TenantID: p.TenantID, MessageID: m.ID,
			MessageCreatedAt: m.CreatedAt, EndpointID: ep.ID, Traceparent: strOrNil(traceparent(r))})
		if err != nil {
			return err
		}
		res = map[string]any{"message_id": m.ID, "task_id": t.ID, "created_at": m.CreatedAt}
		return q.NotifyDeliveryReady(r.Context())
	})
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusAccepted, res)
	return nil
}

var statWindows = map[string]struct {
	window, bucket time.Duration
}{
	"1h":  {time.Hour, time.Minute},
	"24h": {24 * time.Hour, 30 * time.Minute},
	"7d":  {7 * 24 * time.Hour, 6 * time.Hour},
}

func (s *Server) endpointStats(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	ep, err := s.loadEndpoint(r, p)
	if err != nil {
		return err
	}
	wname := r.URL.Query().Get("window")
	if wname == "" {
		wname = "24h"
	}
	win, ok := statWindows[wname]
	if !ok {
		return httpx.Validation(map[string]string{"window": "must be 1h, 24h or 7d"})
	}
	since := s.now().Add(-win.window)
	ctx := r.Context()
	st, err := s.q.EndpointStats(ctx, store.EndpointStatsParams{TenantID: p.TenantID, EndpointID: ep.ID, Since: since})
	if err != nil {
		return err
	}
	series, err := s.q.EndpointTimeseries(ctx, store.EndpointTimeseriesParams{BucketSeconds: int32(win.bucket.Seconds()),
		TenantID: p.TenantID, EndpointID: ep.ID, Since: since})
	if err != nil {
		return err
	}
	counts, err := s.q.EndpointTaskCounts(ctx, store.EndpointTaskCountsParams{EndpointID: ep.ID, TenantID: p.TenantID})
	if err != nil {
		return err
	}
	events, err := s.q.ListAudit(ctx, store.ListAuditParams{TenantID: p.TenantID, TargetID: &ep.ID, Lim: 200})
	if err != nil {
		return err
	}
	type point struct {
		Bucket    time.Time `json:"bucket"`
		Attempts  int64     `json:"attempts"`
		Successes int64     `json:"successes"`
		P95Ms     float64   `json:"p95_ms"`
	}
	pts := make([]point, 0, len(series))
	for _, x := range series {
		pts = append(pts, point{x.Bucket, x.Attempts, x.Successes, x.P95Ms})
	}
	type event struct {
		Action    string    `json:"action"`
		CreatedAt time.Time `json:"created_at"`
	}
	var timeline []event
	for _, e := range events {
		if strings.HasPrefix(e.Action, "breaker.") || e.Action == "endpoint.auto_disabled" || e.Action == "endpoint.paused" ||
			e.Action == "endpoint.resumed" || e.Action == "endpoint.disabled_gone" {
			if e.CreatedAt.After(since) {
				timeline = append(timeline, event{e.Action, e.CreatedAt})
			}
		}
	}
	var rate *float64
	if st.Attempts > 0 {
		rate = ptr(float64(st.Successes) / float64(st.Attempts))
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"window": wname, "attempts": st.Attempts, "successes": st.Successes, "success_rate": rate,
		"latency_ms":    map[string]float64{"p50": st.P50Ms, "p95": st.P95Ms, "p99": st.P99Ms},
		"breaker_state": s.toEndpointDTO(r, ep).BreakerState,
		"tasks":         map[string]int64{"pending": counts.Pending, "in_flight": counts.InFlight, "dead": counts.Dead},
		"series":        pts, "events": timeline,
	})
	return nil
}
