package api

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/httpx"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/store"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/tenancy"
)

var analyticsWindows = map[string]struct{ window, bucket time.Duration }{
	"24h": {24 * time.Hour, time.Hour},
	"7d":  {7 * 24 * time.Hour, 6 * time.Hour},
}

type endpointHealthDTO struct {
	EndpointID      uuid.UUID `json:"endpoint_id"`
	ApplicationID   uuid.UUID `json:"application_id"`
	ApplicationName string    `json:"application_name"`
	URL             string    `json:"url"`
	Status          string    `json:"status"`
	Attempts        int64     `json:"attempts"`
	Successes       int64     `json:"successes"`
	SuccessRate     *float64  `json:"success_rate"`
	P95Ms           float64   `json:"p95_ms"`
	Dead            int64     `json:"dead"`
}

// analytics is the tenant-wide view: latency percentiles, outcomes over time and every
// endpoint ranked by failures in the window.
func (s *Server) analytics(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	name := r.URL.Query().Get("window")
	if name == "" {
		name = "24h"
	}
	win, ok := analyticsWindows[name]
	if !ok {
		return httpx.Validation(map[string]string{"window": "must be 24h or 7d"})
	}
	ctx, since := r.Context(), s.now().Add(-win.window)
	lat, err := s.q.TenantLatency(ctx, store.TenantLatencyParams{TenantID: p.TenantID, Since: since})
	if err != nil {
		return err
	}
	series, err := s.q.OutcomeTimeseries(ctx, store.OutcomeTimeseriesParams{BucketSeconds: int32(win.bucket.Seconds()), TenantID: p.TenantID, Since: since})
	if err != nil {
		return err
	}
	eps, err := s.q.EndpointAnalytics(ctx, store.EndpointAnalyticsParams{TenantID: p.TenantID, Since: since})
	if err != nil {
		return err
	}
	type point struct {
		Bucket  time.Time `json:"bucket"`
		Outcome string    `json:"outcome"`
		Count   int64     `json:"count"`
	}
	pts := make([]point, 0, len(series))
	for _, x := range series {
		pts = append(pts, point{x.Bucket, string(x.Outcome), x.N})
	}
	rows := make([]endpointHealthDTO, 0, len(eps))
	for _, e := range eps {
		d := endpointHealthDTO{e.ID, e.ApplicationID, e.ApplicationName, e.Url, string(e.Status), e.Attempts, e.Successes, nil, e.P95Ms, e.Dead}
		if e.Attempts > 0 {
			d.SuccessRate = ptr(float64(e.Successes) / float64(e.Attempts))
		}
		rows = append(rows, d)
	}
	var rate *float64
	if lat.Attempts > 0 {
		rate = ptr(float64(lat.Successes) / float64(lat.Attempts))
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"window": name, "attempts": lat.Attempts, "successes": lat.Successes, "success_rate": rate,
		"latency_ms":     map[string]float64{"p50": lat.P50Ms, "p95": lat.P95Ms, "p99": lat.P99Ms},
		"outcome_series": pts, "endpoints": rows,
	})
	return nil
}

type incidentDTO struct {
	ID            uuid.UUID       `json:"id"`
	Action        string          `json:"action"`
	EndpointID    *uuid.UUID      `json:"endpoint_id"`
	EndpointURL   *string         `json:"endpoint_url"`
	ApplicationID *uuid.UUID      `json:"application_id"`
	Metadata      json.RawMessage `json:"metadata"`
	CreatedAt     time.Time       `json:"created_at"`
}

// incidents lists delivery incidents (breaker changes, failing, auto-disable, 410) for
// every role; the full audit log stays admin-only.
func (s *Server) incidents(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	cursor, err := uuidCursor(r.URL.Query().Get("cursor"))
	if err != nil {
		return err
	}
	lim := limitParam(r)
	rows, err := s.q.ListIncidents(r.Context(), store.ListIncidentsParams{TenantID: p.TenantID, Cursor: cursor, Lim: lim + 1})
	if err != nil {
		return err
	}
	page := Page[incidentDTO]{Data: []incidentDTO{}}
	for i, x := range rows {
		if int32(i) == lim {
			page.NextCursor = rows[i-1].ID.String()
			break
		}
		d := incidentDTO{ID: x.ID, Action: x.Action, EndpointID: x.TargetID, Metadata: x.Metadata, CreatedAt: x.CreatedAt}
		if x.EndpointUrl != "" { // endpoint may have been deleted since
			d.EndpointURL, d.ApplicationID = ptr(x.EndpointUrl), ptr(x.ApplicationID)
		}
		page.Data = append(page.Data, d)
	}
	httpx.WriteJSON(w, http.StatusOK, page)
	return nil
}
