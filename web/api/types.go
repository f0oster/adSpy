// Package api defines the JSON bodies of the web API.
//
// The TypeScript types the frontend uses are generated from these structs:
//
//	go run ./cmd/gen-types
//
// Handlers must send an empty array, not null, for a slice field that is not
// marked omitempty, because the generated type says it is always an array.
//
// A `ts` struct tag replaces the generated TypeScript type of a field.
package api

// ADObject is a directory object adSpy has seen.
type ADObject struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	DN   string `json:"dn"`
	// NamingContext is the directory partition the object lives in.
	NamingContext string `json:"naming_context"`
	UpdatedAt     string `json:"updated_at"`
	DeletedAt     string `json:"deleted_at,omitempty"`
	// Summary is set when a single object is asked for.
	Summary *ObjectSummary `json:"summary,omitempty"`
}

// ObjectSummary says how much history adSpy holds for an object.
type ObjectSummary struct {
	Versions      int64  `json:"versions"`
	FirstSeenAt   string `json:"first_seen_at"`
	LastChangedAt string `json:"last_changed_at"`
	// ChangedAttributes are the attributes that have ever changed on it.
	ChangedAttributes []string `json:"changed_attributes"`
}

// PollFailure is an object the poller could not record.
type PollFailure struct {
	ID         int64  `json:"id"`
	ObjectID   string `json:"object_id,omitempty"`
	DN         string `json:"dn"`
	USNChanged int64  `json:"usn_changed,omitempty"`
	Error      string `json:"error"`
	OccurredAt string `json:"occurred_at"`
}

type ObjectList struct {
	Objects []ADObject `json:"objects"`
	Total   int64      `json:"total"`
	Limit   int        `json:"limit"`
	Offset  int        `json:"offset"`
}

// Version is one recorded state of an object.
type Version struct {
	VersionID int64 `json:"version_id"`
	// Number is the version's place in the object's history, from 1.
	Number     int64  `json:"number"`
	USNChanged int64  `json:"usn_changed"`
	ChangeType string `json:"change_type" ts:"ChangeType"`
	// ObservedAt is when the poller saw this state.
	ObservedAt string `json:"observed_at"`
	// WhenChanged is the object's whenChanged attribute at that point.
	WhenChanged string `json:"when_changed,omitempty"`
	ModifiedBy  string `json:"modified_by,omitempty"`
	// Attributes names the attributes that changed in this version.
	Attributes []string `json:"attributes"`
	// Gap is set when this version was recorded while catching up after a
	// period without polling. It may combine several changes.
	Gap *PollGap `json:"gap,omitempty"`
}

// PollGap is a period in which the poller was not keeping up.
type PollGap struct {
	StartedAt string `json:"started_at"`
	EndedAt   string `json:"ended_at"`
}

// Timeline is one page of an object's versions, newest first.
type Timeline struct {
	Versions []Version `json:"versions"`
	Total    int64     `json:"total"`
	Limit    int       `json:"limit"`
	Offset   int       `json:"offset"`
}

// AttributeChange is one attribute that differs between a version and the
// one before. A single-valued attribute carries old_value and new_value; a
// multi-valued attribute carries the values added and removed.
type AttributeChange struct {
	Attribute      string   `json:"attribute"`
	IsSingleValued bool     `json:"is_single_valued"`
	OldValue       []string `json:"old_value,omitempty"`
	NewValue       []string `json:"new_value,omitempty"`
	Added          []string `json:"added,omitempty"`
	Removed        []string `json:"removed,omitempty"`
	// OldDecoded and NewDecoded explain values that are bit flags or
	// enumerations, such as userAccountControl.
	OldDecoded []string `json:"old_decoded,omitempty"`
	NewDecoded []string `json:"new_decoded,omitempty"`
}

// SnapshotAttribute is one attribute of an object at a version.
type SnapshotAttribute struct {
	Name           string   `json:"name"`
	IsSingleValued bool     `json:"is_single_valued"`
	Values         []string `json:"values"`
	// Decoded explains each value, for attributes that are bit flags or
	// enumerations.
	Decoded []string `json:"decoded,omitempty"`
}

// VersionDetail is the complete state of an object at one version.
type VersionDetail struct {
	Version    Version             `json:"version"`
	Object     ADObject            `json:"object"`
	Attributes []SnapshotAttribute `json:"attributes"`
	// The versions of the same object just before and after this one.
	PreviousVersionID int64 `json:"previous_version_id,omitempty"`
	NextVersionID     int64 `json:"next_version_id,omitempty"`
}

// FeedItem is one entry of the change feed.
type FeedItem struct {
	VersionID  int64  `json:"version_id"`
	ObjectID   string `json:"object_id"`
	DN         string `json:"dn"`
	ObjectType string `json:"object_type"`
	// ObjectDeleted is set when the object is deleted now.
	ObjectDeleted bool   `json:"object_deleted"`
	ChangeType    string `json:"change_type" ts:"ChangeType"`
	USNChanged    int64  `json:"usn_changed"`
	ObservedAt    string `json:"observed_at"`
	WhenChanged   string `json:"when_changed,omitempty"`
	// Attributes names the attributes that changed in this version.
	Attributes []string `json:"attributes"`
}

// Feed is one page of the change feed, newest first.
type Feed struct {
	Items   []FeedItem `json:"items"`
	Limit   int        `json:"limit"`
	Offset  int        `json:"offset"`
	HasMore bool       `json:"has_more"`
}

// NamingContext is a directory partition with recorded objects.
type NamingContext struct {
	DN      string `json:"dn"`
	Objects int64  `json:"objects"`
}

// Health describes how current the recorded data is.
type Health struct {
	// Status is one of:
	//   "unknown"  nothing has been polled yet
	//   "syncing"  a full sync is running
	//   "ok"       the poller is working; Lag says whether it is caught up
	//   "stalled"  the poller runs but records nothing; see StalledReason
	//   "stale"    nothing has been heard from the poller recently
	Status string `json:"status" ts:"'unknown' | 'syncing' | 'ok' | 'stalled' | 'stale'"`
	// StalledReason is "no_progress" when there are changes to record but
	// none have been stored for a while, or "usn_behind" when the domain
	// controller's newest USN is lower than one already processed.
	StalledReason string `json:"stalled_reason,omitempty" ts:"'no_progress' | 'usn_behind'"`
	// FirstSync says whether a full sync is the first one, as opposed to one
	// that follows a change or restore of the domain controller.
	FirstSync bool `json:"first_sync"`
	// SyncedObjects counts the objects a running full sync has stored.
	SyncedObjects    int64  `json:"synced_objects"`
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

// SDDiffRequest asks for a comparison of two security descriptors, each
// base64-encoded.
type SDDiffRequest struct {
	OldValue string `json:"old_value"`
	NewValue string `json:"new_value"`
}

// SDViewRequest asks for a description of one security descriptor,
// base64-encoded.
type SDViewRequest struct {
	Value string `json:"value"`
}

// Error is the body of every failed request.
type Error struct {
	Error string `json:"error"`
}
