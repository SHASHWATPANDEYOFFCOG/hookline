package api

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/audit"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/httpx"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/store"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/tenancy"
)

// MaxExportRows caps one export; the response says when it was truncated.
const MaxExportRows = 100_000

// exportMessages streams messages (with payloads) matching the search filters as NDJSON or
// CSV. Rows are read in keyset pages of 1,000, so memory stays flat for large exports. The
// export is audited before the first byte is sent.
func (s *Server) exportMessages(w http.ResponseWriter, r *http.Request, p tenancy.Principal) error {
	qv := r.URL.Query()
	format := qv.Get("format")
	if format == "" {
		format = "ndjson"
	}
	if format != "ndjson" && format != "csv" {
		return httpx.Validation(map[string]string{"format": "must be ndjson or csv"})
	}
	var appID *uuid.UUID
	if v := qv.Get("app_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return httpx.Validation(map[string]string{"app_id": "must be a UUID"})
		}
		appID = &id
	}
	after, err := parseTimeParam(r, "after")
	if err != nil {
		return err
	}
	before, err := parseTimeParam(r, "before")
	if err != nil {
		return err
	}
	params := store.ListMessagesParams{TenantID: p.TenantID, ApplicationID: appID, EventType: strOrNil(qv.Get("event_type")),
		After: after, Before: before, Lim: 1000}
	if err := audit.Record(r.Context(), s.q, p, audit.Entry{Action: "messages.exported", TargetType: "tenant", TargetID: p.TenantID,
		Metadata: map[string]any{"format": format, "app_id": appID, "event_type": qv.Get("event_type"), "after": after, "before": before}}); err != nil {
		return err
	}

	ext, ctype := "ndjson", "application/x-ndjson"
	if format == "csv" {
		ext, ctype = "csv", "text/csv; charset=utf-8"
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="hookline-messages-%s.%s"`, s.now().UTC().Format("20060102T150405Z"), ext))
	w.Header().Set("Trailer", "X-Hookline-Rows, X-Hookline-Truncated")
	w.WriteHeader(http.StatusOK)

	enc := json.NewEncoder(w)
	cw := csv.NewWriter(w)
	if format == "csv" {
		_ = cw.Write([]string{"id", "application_id", "event_type", "created_at", "payload"})
	}
	rows, truncated := 0, false
	flusher, _ := w.(http.Flusher)
	for {
		page, err := s.q.ListMessages(r.Context(), params)
		if err != nil {
			// Headers are already sent; end the stream. The trailer row count lets clients
			// detect an incomplete file.
			s.Logger.ErrorContext(r.Context(), "export aborted", "err", err, "rows", rows)
			break
		}
		for _, m := range page {
			if rows == MaxExportRows {
				truncated = true
				break
			}
			if format == "csv" {
				_ = cw.Write([]string{m.ID.String(), m.ApplicationID.String(), m.EventType, m.CreatedAt.UTC().Format(time.RFC3339Nano), string(m.Payload)})
			} else {
				_ = enc.Encode(messageDTO{m.ID, m.ApplicationID, m.EventType, m.Payload, m.CreatedAt})
			}
			rows++
		}
		cw.Flush()
		if flusher != nil {
			flusher.Flush()
		}
		if truncated || len(page) < int(params.Lim) {
			break
		}
		last := page[len(page)-1]
		params.CursorTs, params.CursorID = &last.CreatedAt, &last.ID
	}
	w.Header().Set("X-Hookline-Rows", fmt.Sprint(rows))
	w.Header().Set("X-Hookline-Truncated", fmt.Sprint(truncated))
	return nil
}
