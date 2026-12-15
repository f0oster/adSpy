package web

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"f0oster/adspy/database/sqlcgen"
	"f0oster/adspy/web/api"
	"f0oster/adspy/web/decode"
	"f0oster/adspy/web/sddiff"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Helper functions

func writeJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, api.Error{Error: message})
}

func parseUUID(s string) (pgtype.UUID, error) {
	parsed, err := uuid.Parse(s)
	if err != nil {
		return pgtype.UUID{}, err
	}
	return pgtype.UUID{Bytes: parsed, Valid: true}, nil
}

func formatTimestamp(ts pgtype.Timestamptz) string {
	if !ts.Valid {
		return ""
	}
	return ts.Time.UTC().Format(time.RFC3339)
}

func formatUUID(id pgtype.UUID) string {
	if !id.Valid {
		return ""
	}
	return uuid.UUID(id.Bytes).String()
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

// timeParam reads an optional RFC 3339 time from the query string.
func timeParam(r *http.Request, name string) (pgtype.Timestamptz, error) {
	value := r.URL.Query().Get(name)
	if value == "" {
		return pgtype.Timestamptz{}, nil
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return pgtype.Timestamptz{}, err
	}
	return pgtype.Timestamptz{Time: parsed, Valid: true}, nil
}

func objectResponse(id pgtype.UUID, objectType, dn, namingContext string, updatedAt, deletedAt pgtype.Timestamptz) api.ADObject {
	return api.ADObject{
		ID:            formatUUID(id),
		Type:          objectType,
		DN:            dn,
		NamingContext: namingContext,
		UpdatedAt:     formatTimestamp(updatedAt),
		DeletedAt:     formatTimestamp(deletedAt),
	}
}

// stringValues decodes a JSONB array of strings. SQL NULL gives nil.
func stringValues(raw []byte) ([]string, error) {
	if raw == nil {
		return nil, nil
	}
	var values []string
	if err := json.Unmarshal(raw, &values); err != nil {
		return nil, err
	}
	return values, nil
}

// Handlers

func (s *Server) handleListObjects(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()

	typeFilter := q.Get("type")
	dnSearch := q.Get("search")
	limit, offset := pageParams(r, 50, 100)

	queries := sqlcgen.New(s.db.Pool())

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

	total, err := queries.CountObjectsForWeb(ctx, sqlcgen.CountObjectsForWebParams{
		ObjectType: typeFilter,
		Search:     dnSearch,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to count objects")
		return
	}

	objects := make([]api.ADObject, 0, len(rows))
	for _, row := range rows {
		objects = append(objects, objectResponse(
			row.ObjectID, row.ObjectType, row.Distinguishedname, row.NamingContext, row.UpdatedAt, row.DeletedAt))
	}

	writeJSON(w, http.StatusOK, api.ObjectList{Objects: objects, Total: total, Limit: limit, Offset: offset})
}

func (s *Server) handleGetObject(w http.ResponseWriter, r *http.Request) {
	objectID, err := parseUUID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid object ID")
		return
	}

	row, err := sqlcgen.New(s.db.Pool()).GetObjectByID(r.Context(), objectID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "Object not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to get object")
		return
	}

	writeJSON(w, http.StatusOK, objectResponse(
		row.ObjectID, row.ObjectType, row.Distinguishedname, row.NamingContext, row.UpdatedAt, row.DeletedAt))
}

// handleGetObjectByDN finds an object by its distinguished name, so that a
// DN that appears as an attribute value can link to the object it names.
func (s *Server) handleGetObjectByDN(w http.ResponseWriter, r *http.Request) {
	dn := r.URL.Query().Get("dn")
	if dn == "" {
		writeError(w, http.StatusBadRequest, "The dn parameter is required")
		return
	}

	row, err := sqlcgen.New(s.db.Pool()).GetObjectByDN(r.Context(), dn)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "No object with that distinguished name has been recorded")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to look up object")
		return
	}

	writeJSON(w, http.StatusOK, objectResponse(
		row.ObjectID, row.ObjectType, row.Distinguishedname, row.NamingContext, row.UpdatedAt, row.DeletedAt))
}

func (s *Server) handleGetObjectTimeline(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	objectID, err := parseUUID(r.PathValue("id"))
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

	versions := make([]api.Version, 0, len(rows))
	for _, row := range rows {
		version := api.Version{
			VersionID:   row.VersionID,
			USNChanged:  row.UsnChanged,
			ChangeType:  row.ChangeType,
			ObservedAt:  formatTimestamp(row.ObservedAt),
			WhenChanged: formatTimestamp(row.WhenChanged),
			ModifiedBy:  row.ModifiedBy.String,
		}
		if row.GapStartedAt.Valid {
			version.Gap = &api.PollGap{
				StartedAt: formatTimestamp(row.GapStartedAt),
				EndedAt:   formatTimestamp(row.GapEndedAt),
			}
		}
		versions = append(versions, version)
	}

	writeJSON(w, http.StatusOK, api.Timeline{Versions: versions, Total: total, Limit: limit, Offset: offset})
}

// handleGetVersion returns the complete state of an object at one version.
func (s *Server) handleGetVersion(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	versionID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid version ID")
		return
	}

	queries := sqlcgen.New(s.db.Pool())
	row, err := queries.GetVersion(ctx, versionID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "Version not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to get version")
		return
	}

	var snapshot map[string][]string
	if err := json.Unmarshal(row.AttributesSnapshot, &snapshot); err != nil {
		writeError(w, http.StatusInternalServerError, "Stored snapshot is not readable")
		return
	}
	singleValuedNames, err := queries.ListSingleValuedAttributes(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to read attribute schema")
		return
	}
	singleValued := make(map[string]bool, len(singleValuedNames))
	for _, name := range singleValuedNames {
		singleValued[name] = true
	}

	attributes := make([]api.SnapshotAttribute, 0, len(snapshot))
	for name, values := range snapshot {
		if values == nil {
			values = []string{}
		}
		attributes = append(attributes, api.SnapshotAttribute{
			Name:           name,
			IsSingleValued: singleValued[name],
			Values:         values,
			Decoded:        decode.Values(name, values),
		})
	}
	sort.Slice(attributes, func(i, j int) bool {
		return strings.ToLower(attributes[i].Name) < strings.ToLower(attributes[j].Name)
	})

	writeJSON(w, http.StatusOK, api.VersionDetail{
		Version: api.Version{
			VersionID:   row.VersionID,
			USNChanged:  row.UsnChanged,
			ChangeType:  row.ChangeType,
			ObservedAt:  formatTimestamp(row.ObservedAt),
			WhenChanged: formatTimestamp(row.WhenChanged),
			ModifiedBy:  row.ModifiedBy.String,
		},
		Object: objectResponse(
			row.ObjectID, row.ObjectType, row.Distinguishedname, row.NamingContext, row.UpdatedAt, row.DeletedAt),
		Attributes:        attributes,
		PreviousVersionID: row.PreviousVersionID,
		NextVersionID:     row.NextVersionID,
	})
}

func (s *Server) handleGetVersionChanges(w http.ResponseWriter, r *http.Request) {
	versionID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Invalid version ID")
		return
	}

	rows, err := sqlcgen.New(s.db.Pool()).GetVersionChanges(r.Context(), versionID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to get changes")
		return
	}

	changes := make([]api.AttributeChange, 0, len(rows))
	for _, row := range rows {
		change := api.AttributeChange{Attribute: row.LdapDisplayName, IsSingleValued: row.IsSingleValued}

		var decodeErr error
		for _, field := range []struct {
			raw []byte
			dst *[]string
		}{
			{row.OldValue, &change.OldValue},
			{row.NewValue, &change.NewValue},
			{row.AddedValues, &change.Added},
			{row.RemovedValues, &change.Removed},
		} {
			if *field.dst, decodeErr = stringValues(field.raw); decodeErr != nil {
				writeError(w, http.StatusInternalServerError, "Stored change for "+row.LdapDisplayName+" is not readable")
				return
			}
		}

		change.OldDecoded = decode.Values(row.LdapDisplayName, change.OldValue)
		change.NewDecoded = decode.Values(row.LdapDisplayName, change.NewValue)
		changes = append(changes, change)
	}

	writeJSON(w, http.StatusOK, changes)
}

// handleListChanges serves the change feed: recent versions across all
// objects, optionally filtered by attribute, object type, change type and
// time.
func (s *Server) handleListChanges(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, offset := pageParams(r, 50, 200)

	changeType := q.Get("change_type")
	switch changeType {
	case "", "baseline", "created", "modified", "moved":
	default:
		writeError(w, http.StatusBadRequest, "change_type must be baseline, created, modified or moved")
		return
	}
	since, err := timeParam(r, "since")
	if err != nil {
		writeError(w, http.StatusBadRequest, "since must be an RFC 3339 time, such as 2024-01-15T09:30:00Z")
		return
	}
	until, err := timeParam(r, "until")
	if err != nil {
		writeError(w, http.StatusBadRequest, "until must be an RFC 3339 time, such as 2024-01-15T09:30:00Z")
		return
	}

	// One row more than asked for shows whether there is another page.
	rows, err := sqlcgen.New(s.db.Pool()).ListRecentChanges(r.Context(), sqlcgen.ListRecentChangesParams{
		ObjectType: q.Get("type"),
		ChangeType: changeType,
		Attribute:  q.Get("attribute"),
		Since:      since,
		Until:      until,
		RowLimit:   int32(limit + 1),
		RowOffset:  int32(offset),
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to list changes")
		return
	}

	feed := api.Feed{Items: make([]api.FeedItem, 0, len(rows)), Limit: limit, Offset: offset}
	if len(rows) > limit {
		feed.HasMore = true
		rows = rows[:limit]
	}
	for _, row := range rows {
		attributes := row.Attributes
		if attributes == nil {
			attributes = []string{}
		}
		feed.Items = append(feed.Items, api.FeedItem{
			VersionID:   row.VersionID,
			ObjectID:    formatUUID(row.ObjectID),
			DN:          row.Distinguishedname,
			ObjectType:  row.ObjectType,
			ChangeType:  row.ChangeType,
			USNChanged:  row.UsnChanged,
			ObservedAt:  formatTimestamp(row.ObservedAt),
			WhenChanged: formatTimestamp(row.WhenChanged),
			Attributes:  attributes,
		})
	}

	writeJSON(w, http.StatusOK, feed)
}

// handleListChangedAttributes names the attributes that have recorded
// changes, for the feed's attribute filter.
func (s *Server) handleListChangedAttributes(w http.ResponseWriter, r *http.Request) {
	names, err := sqlcgen.New(s.db.Pool()).ListChangedAttributes(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to list attributes")
		return
	}
	if names == nil {
		names = []string{}
	}
	writeJSON(w, http.StatusOK, names)
}

func (s *Server) handleSDDiff(w http.ResponseWriter, r *http.Request) {
	var req api.SDDiffRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid request body: "+err.Error())
		return
	}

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
	types, err := sqlcgen.New(s.db.Pool()).GetObjectTypes(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Failed to get object types")
		return
	}
	if types == nil {
		types = []string{}
	}
	writeJSON(w, http.StatusOK, types)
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
	health := api.Health{Status: "unknown", StaleAfterSeconds: int(s.staleAfter.Seconds())}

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
