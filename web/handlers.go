package web

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"f0oster/adspy/database/sqlcgen"
	"f0oster/adspy/web/sddiff"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Response types for JSON serialization

type ObjectResponse struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	DN   string `json:"dn"`
	// NamingContext is the directory partition the object lives in.
	NamingContext string  `json:"naming_context"`
	UpdatedAt     string  `json:"updated_at"`
	DeletedAt     *string `json:"deleted_at,omitempty"`
}

type ObjectListResponse struct {
	Objects []ObjectResponse `json:"objects"`
	Total   int64            `json:"total"`
	Limit   int              `json:"limit"`
	Offset  int              `json:"offset"`
}

type TimelineEntry struct {
	VersionID  int64  `json:"version_id"`
	USNChanged int64  `json:"usn_changed"`
	ChangeType string `json:"change_type"`
	// ObservedAt is when the poller saw this state.
	ObservedAt string `json:"observed_at"`
	// WhenChanged is the object's whenChanged attribute at that point.
	WhenChanged string `json:"when_changed,omitempty"`
	ModifiedBy  string `json:"modified_by,omitempty"`
	// Gap is set when this version was recorded while catching up after a
	// period without polling. It may combine several changes.
	Gap *PollGap `json:"gap,omitempty"`
}

// PollGap is a period in which the poller was not keeping up.
type PollGap struct {
	StartedAt string `json:"started_at"`
	EndedAt   string `json:"ended_at"`
}

type TimelineResponse struct {
	Versions []TimelineEntry `json:"versions"`
	Total    int64           `json:"total"`
	Limit    int             `json:"limit"`
	Offset   int             `json:"offset"`
}

// HealthResponse describes how current the recorded data is.
type HealthResponse struct {
	// Status is "ok", "stale" when the poller has not reached the domain
	// controller recently, or "unknown" when nothing has been polled yet.
	Status           string `json:"status"`
	DomainName       string `json:"domain_name,omitempty"`
	DomainController string `json:"domain_controller,omitempty"`
	LastPollAt       string `json:"last_poll_at,omitempty"`
	LastSuccessAt    string `json:"last_success_at,omitempty"`
	// ProcessedUSN is the cursor; HighestUSN is the newest USN the domain
	// controller reported. Lag is the difference between them.
	ProcessedUSN int64 `json:"processed_usn"`
	HighestUSN   int64 `json:"highest_usn"`
	Lag          int64 `json:"lag"`
	// RecentFailures counts objects that failed to process in the last 24 hours.
	RecentFailures    int64 `json:"recent_failures"`
	StaleAfterSeconds int   `json:"stale_after_seconds"`
}

// AttributeChange is one attribute that differs between a version and the
// one before. A single-valued attribute carries old_value and new_value; a
// multi-valued attribute carries the values added and removed.
type AttributeChange struct {
	SchemaID       string          `json:"schema_id"`
	Attribute      string          `json:"attribute"`
	IsSingleValued bool            `json:"is_single_valued"`
	OldValue       json.RawMessage `json:"old_value,omitempty"`
	NewValue       json.RawMessage `json:"new_value,omitempty"`
	Added          json.RawMessage `json:"added,omitempty"`
	Removed        json.RawMessage `json:"removed,omitempty"`
}

type SDDiffRequest struct {
	OldValue string `json:"old_value"`
	NewValue string `json:"new_value"`
}

// Helper functions

func writeJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func parseUUID(s string) (pgtype.UUID, error) {
	id, err := uuid.Parse(s)
	if err != nil {
		return pgtype.UUID{}, err
	}
	return pgtype.UUID{Bytes: id, Valid: true}, nil
}

func formatTimestamp(ts pgtype.Timestamptz) string {
	if !ts.Valid {
		return ""
	}
	return ts.Time.UTC().Format(time.RFC3339)
}

// pageParams reads the limit and offset query parameters.
func pageParams(r *http.Request, defaultLimit, maxLimit int) (limit, offset int) {
	q := r.URL.Query()
	limit = defaultLimit
	if parsed, err := strconv.Atoi(q.Get("limit")); err == nil && parsed > 0 && parsed <= maxLimit {
		limit = parsed
	}
	if parsed, err := strconv.Atoi(q.Get("offset")); err == nil && parsed >= 0 {
		offset = parsed
	}
	return limit, offset
}

func objectResponse(id pgtype.UUID, objectType, dn, namingContext string, updatedAt, deletedAt pgtype.Timestamptz) ObjectResponse {
	obj := ObjectResponse{
		ID:            formatUUID(id),
		Type:          objectType,
		DN:            dn,
		NamingContext: namingContext,
		UpdatedAt:     formatTimestamp(updatedAt),
	}
	if deletedAt.Valid {
		ts := formatTimestamp(deletedAt)
		obj.DeletedAt = &ts
	}
	return obj
}

func formatUUID(id pgtype.UUID) string {
	if !id.Valid {
		return ""
	}
	return uuid.UUID(id.Bytes).String()
}

// Handlers

func (s *Server) handleListObjects(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()

	// Parse query parameters
	typeFilter := q.Get("type")
	dnSearch := q.Get("search")
	limit, offset := pageParams(r, 50, 100)

	queries := sqlcgen.New(s.db.Pool())

	// Get objects
	rows, err := queries.ListObjectsForWeb(ctx, sqlcgen.ListObjectsForWebParams{
		ObjectType: typeFilter,
		Search:     dnSearch,
		RowLimit:   int32(limit),
		RowOffset:  int32(offset),
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to list objects")
		return
	}

	// Get total count
	total, err := queries.CountObjectsForWeb(ctx, sqlcgen.CountObjectsForWebParams{
		ObjectType: typeFilter,
		Search:     dnSearch,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to count objects")
		return
	}

	// Convert to response format
	objects := make([]ObjectResponse, 0, len(rows))
	for _, row := range rows {
		objects = append(objects, objectResponse(
			row.ObjectID, row.ObjectType, row.Distinguishedname, row.NamingContext, row.UpdatedAt, row.DeletedAt))
	}

	writeJSON(w, http.StatusOK, ObjectListResponse{
		Objects: objects,
		Total:   total,
		Limit:   limit,
		Offset:  offset,
	})
}

func (s *Server) handleGetObject(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	idStr := r.PathValue("id")

	objectID, err := parseUUID(idStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid object ID")
		return
	}

	queries := sqlcgen.New(s.db.Pool())
	row, err := queries.GetObjectByID(ctx, objectID)
	if err != nil {
		writeError(w, http.StatusNotFound, "Object not found")
		return
	}

	writeJSON(w, http.StatusOK, objectResponse(
		row.ObjectID, row.ObjectType, row.Distinguishedname, row.NamingContext, row.UpdatedAt, row.DeletedAt))
}

func (s *Server) handleGetObjectTimeline(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	idStr := r.PathValue("id")

	objectID, err := parseUUID(idStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid object ID")
		return
	}

	limit, offset := pageParams(r, 50, 200)

	queries := sqlcgen.New(s.db.Pool())
	rows, err := queries.GetObjectTimeline(ctx, sqlcgen.GetObjectTimelineParams{
		ObjectID:  objectID,
		RowLimit:  int32(limit),
		RowOffset: int32(offset),
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to get timeline")
		return
	}
	total, err := queries.CountObjectVersions(ctx, objectID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to count versions")
		return
	}

	timeline := make([]TimelineEntry, 0, len(rows))
	for _, row := range rows {
		entry := TimelineEntry{
			VersionID:   row.VersionID,
			USNChanged:  row.UsnChanged,
			ChangeType:  row.ChangeType,
			ObservedAt:  formatTimestamp(row.ObservedAt),
			WhenChanged: formatTimestamp(row.WhenChanged),
		}
		if row.ModifiedBy.Valid {
			entry.ModifiedBy = row.ModifiedBy.String
		}
		if row.GapStartedAt.Valid {
			entry.Gap = &PollGap{
				StartedAt: formatTimestamp(row.GapStartedAt),
				EndedAt:   formatTimestamp(row.GapEndedAt),
			}
		}
		timeline = append(timeline, entry)
	}

	writeJSON(w, http.StatusOK, TimelineResponse{Versions: timeline, Total: total, Limit: limit, Offset: offset})
}

// handleHealthz reports whether the web server can reach its database.
func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	if err := s.db.Pool().Ping(ctx); err != nil {
		writeError(w, http.StatusServiceUnavailable, "database unreachable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleHealth reports how current the recorded data is.
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	health := HealthResponse{Status: "unknown", StaleAfterSeconds: int(s.staleAfter.Seconds())}

	row, err := sqlcgen.New(s.db.Pool()).GetPollerHealth(r.Context())
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSON(w, http.StatusOK, health)
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to read poller health")
		return
	}

	health.DomainName = row.DomainName
	health.DomainController = row.DomainController
	health.LastPollAt = formatTimestamp(row.LastPollAt)
	health.LastSuccessAt = formatTimestamp(row.LastSuccessAt)
	health.ProcessedUSN = row.LastProcessedUsn
	health.HighestUSN = row.HighestUsn
	health.Lag = max(0, row.HighestUsn-row.LastProcessedUsn)
	health.RecentFailures = row.RecentFailures
	if row.LastPollAt.Valid {
		health.Status = "ok"
		if time.Since(row.LastPollAt.Time) > s.staleAfter {
			health.Status = "stale"
		}
	}
	writeJSON(w, http.StatusOK, health)
}

func (s *Server) handleGetVersionChanges(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	versionID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid version ID")
		return
	}

	queries := sqlcgen.New(s.db.Pool())
	rows, err := queries.GetVersionChanges(ctx, versionID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to get changes")
		return
	}

	changes := make([]AttributeChange, 0, len(rows))
	for _, row := range rows {
		change := AttributeChange{
			SchemaID:       formatUUID(row.AttributeSchemaID),
			Attribute:      row.LdapDisplayName,
			IsSingleValued: row.IsSingleValued,
			OldValue:       row.OldValue,
			NewValue:       row.NewValue,
			Added:          row.AddedValues,
			Removed:        row.RemovedValues,
		}
		changes = append(changes, change)
	}

	writeJSON(w, http.StatusOK, changes)
}

func (s *Server) handleSDDiff(w http.ResponseWriter, r *http.Request) {
	var req SDDiffRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid request body: "+err.Error())
		return
	}

	// Decode base64 values
	oldBytes, err := base64.StdEncoding.DecodeString(req.OldValue)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid base64 for old_value: "+err.Error())
		return
	}

	newBytes, err := base64.StdEncoding.DecodeString(req.NewValue)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid base64 for new_value: "+err.Error())
		return
	}

	diff, err := sddiff.DiffSecurityDescriptors(oldBytes, newBytes, s.resolver)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Failed to diff: "+err.Error())
		return
	}

	writeJSON(w, http.StatusOK, diff)
}

func (s *Server) handleGetObjectTypes(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	queries := sqlcgen.New(s.db.Pool())
	types, err := queries.GetObjectTypes(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to get object types")
		return
	}

	writeJSON(w, http.StatusOK, types)
}
