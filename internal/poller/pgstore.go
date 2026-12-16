package poller

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"f0oster/adspy/activedirectory/schema"
	"f0oster/adspy/database/sqlcgen"
	"f0oster/adspy/versioning"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PGStore keeps snapshots and the cursor in PostgreSQL.
type PGStore struct {
	Pool       *pgxpool.Pool
	Versioning *versioning.Service
	DomainID   uuid.UUID
	DomainName string
	// GapThreshold is how long the poller may go without being caught up
	// before the period is recorded as a gap. Zero disables gap recording.
	GapThreshold time.Duration
}

var _ Store = (*PGStore)(nil)

func pgUUID(id uuid.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: true}
}

// EnsureDomain creates the domain row on first use, attributed to identity.
func (s *PGStore) EnsureDomain(ctx context.Context, identity Identity) error {
	err := sqlcgen.New(s.Pool).InsertDomain(ctx, sqlcgen.InsertDomainParams{
		DomainID:         pgUUID(s.DomainID),
		DomainName:       s.DomainName,
		DomainController: identity.DCFQDN,
		DcInvocationID:   pgUUID(identity.InvocationID),
	})
	if err != nil {
		return fmt.Errorf("insert domain failed: %w", err)
	}
	return nil
}

func (s *PGStore) SyncState(ctx context.Context) (SyncState, error) {
	q := sqlcgen.New(s.Pool)
	row, err := q.GetDomainSyncState(ctx, pgUUID(s.DomainID))
	if errors.Is(err, pgx.ErrNoRows) {
		return SyncState{}, nil
	}
	if err != nil {
		return SyncState{}, fmt.Errorf("get domain sync state failed: %w", err)
	}

	state := SyncState{
		Identity: Identity{DCFQDN: row.DomainController},
		Cursor:   row.LastProcessedUsn,
	}
	if row.DcInvocationID.Valid {
		state.Identity.InvocationID = row.DcInvocationID.Bytes
	}
	if state.NamingContexts, err = q.ListSyncedNamingContexts(ctx, pgUUID(s.DomainID)); err != nil {
		return SyncState{}, fmt.Errorf("list synced naming contexts failed: %w", err)
	}
	return state, nil
}

func (s *PGStore) ResetSync(ctx context.Context, identity Identity) error {
	if err := s.EnsureDomain(ctx, identity); err != nil {
		return err
	}

	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction failed: %w", err)
	}
	defer tx.Rollback(ctx)

	q := sqlcgen.New(tx)
	if err := q.ResetDomainSyncState(ctx, sqlcgen.ResetDomainSyncStateParams{
		DomainID:         pgUUID(s.DomainID),
		DomainController: identity.DCFQDN,
		DcInvocationID:   pgUUID(identity.InvocationID),
	}); err != nil {
		return fmt.Errorf("reset domain sync state failed: %w", err)
	}
	if err := q.ClearSyncedNamingContexts(ctx, pgUUID(s.DomainID)); err != nil {
		return fmt.Errorf("clear synced naming contexts failed: %w", err)
	}
	// Per-object USNs came from the previous domain controller and mean
	// nothing on this one.
	if err := q.ClearObjectUSNs(ctx, pgUUID(s.DomainID)); err != nil {
		return fmt.Errorf("clear object USNs failed: %w", err)
	}
	return tx.Commit(ctx)
}

func (s *PGStore) Heartbeat(ctx context.Context, highestUSN int64) error {
	err := sqlcgen.New(s.Pool).RecordHeartbeat(ctx, sqlcgen.RecordHeartbeatParams{
		DomainID:   pgUUID(s.DomainID),
		HighestUsn: highestUSN,
	})
	if err != nil {
		return fmt.Errorf("record heartbeat failed: %w", err)
	}
	return nil
}

func (s *PGStore) ApplyPage(ctx context.Context, page Page, commit *Commit) (int, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin transaction failed: %w", err)
	}
	defer tx.Rollback(ctx)

	applyFailures, err := s.Versioning.Apply(ctx, tx, page.Snapshots, versioning.Options{
		Baseline:     page.Baseline,
		InvocationID: page.InvocationID,
	})
	if err != nil {
		return 0, err
	}

	q := sqlcgen.New(tx)

	failures := append([]Failure(nil), page.Failures...)
	for _, f := range applyFailures {
		failures = append(failures, Failure{
			ObjectGUID: f.Snapshot.ObjectGUID,
			DN:         f.Snapshot.DN,
			USN:        f.Snapshot.USNChanged,
			Error:      f.Err.Error(),
		})
	}
	for _, f := range failures {
		if err := q.InsertPollFailure(ctx, sqlcgen.InsertPollFailureParams{
			DomainID:          pgUUID(s.DomainID),
			ObjectID:          pgtype.UUID{Bytes: f.ObjectGUID, Valid: f.ObjectGUID != uuid.Nil},
			DistinguishedName: f.DN,
			UsnChanged:        pgtype.Int8{Int64: f.USN, Valid: f.USN != 0},
			Error:             f.Error,
		}); err != nil {
			return 0, fmt.Errorf("record poll failure failed: %w", err)
		}
	}

	if commit != nil {
		if s.GapThreshold > 0 {
			gaps, err := q.InsertPollGap(ctx, sqlcgen.InsertPollGapParams{
				DomainID:         pgUUID(s.DomainID),
				NewCursor:        commit.Cursor,
				ThresholdSeconds: s.GapThreshold.Seconds(),
			})
			if err != nil {
				return 0, fmt.Errorf("record poll gap failed: %w", err)
			}
			if gaps > 0 {
				slog.Warn("caught up after a gap in polling; changes made to one object during the gap are recorded as a single version",
					"to_usn", commit.Cursor)
			}
		}
		if err := q.UpdateDomainLastProcessedUSN(ctx, sqlcgen.UpdateDomainLastProcessedUSNParams{
			DomainID:         pgUUID(s.DomainID),
			LastProcessedUsn: commit.Cursor,
		}); err != nil {
			return 0, fmt.Errorf("update domain cursor failed: %w", err)
		}
		if err := q.ClearSyncedNamingContexts(ctx, pgUUID(s.DomainID)); err != nil {
			return 0, fmt.Errorf("clear synced naming contexts failed: %w", err)
		}
		if err := q.InsertSyncedNamingContexts(ctx, sqlcgen.InsertSyncedNamingContextsParams{
			DomainID:       pgUUID(s.DomainID),
			NamingContexts: commit.NamingContexts,
		}); err != nil {
			return 0, fmt.Errorf("record synced naming contexts failed: %w", err)
		}
	}
	if err := q.RecordProgress(ctx, pgUUID(s.DomainID)); err != nil {
		return 0, fmt.Errorf("record progress failed: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit transaction failed: %w", err)
	}
	return len(applyFailures), nil
}

// PersistSchemas stores the attribute schema so that change rows can refer
// to attributes by ID.
func (s *PGStore) PersistSchemas(ctx context.Context, schemas []*schema.AttributeSchema) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction failed: %w", err)
	}
	defer tx.Rollback(ctx)

	params := make([]sqlcgen.UpsertAttributeSchemaParams, 0, len(schemas))
	for _, attr := range schemas {
		syntaxName := attr.AttributeFieldType.SyntaxName
		params = append(params, sqlcgen.UpsertAttributeSchemaParams{
			ObjectGuid:      pgUUID(attr.ObjectGUID),
			DomainID:        pgUUID(s.DomainID),
			LdapDisplayName: attr.AttributeLDAPName,
			AttributeName:   attr.AttributeName,
			AttributeID:     attr.AttributeID,
			AttributeSyntax: attr.AttributeSyntax,
			OmSyntax:        attr.AttributeOMSyntax,
			SyntaxName:      pgtype.Text{String: syntaxName, Valid: syntaxName != ""},
			IsSingleValued:  attr.AttributeIsSingleValued,
		})
	}

	// One round trip for the whole schema instead of one per attribute.
	var batchErr error
	results := sqlcgen.New(tx).UpsertAttributeSchema(ctx, params)
	results.Exec(func(i int, err error) {
		if err != nil && batchErr == nil {
			batchErr = fmt.Errorf("upsert attribute schema %s failed: %w", params[i].LdapDisplayName, err)
		}
	})
	if err := results.Close(); err != nil && batchErr == nil {
		batchErr = fmt.Errorf("upsert attribute schemas failed: %w", err)
	}
	if batchErr != nil {
		return batchErr
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transaction failed: %w", err)
	}
	slog.Info("persisted attribute schemas", "count", len(schemas))
	return nil
}

// Pruned reports how many rows a retention run removed.
type Pruned struct {
	Versions, Failures, Gaps int64
}

// Prune deletes history recorded before cutoff. The current version of every
// object is kept, so an object that has not changed for longer than the
// retention period still has its latest state.
func (s *PGStore) Prune(ctx context.Context, cutoff time.Time) (Pruned, error) {
	q := sqlcgen.New(s.Pool)
	domainID := pgUUID(s.DomainID)
	before := pgtype.Timestamptz{Time: cutoff, Valid: true}

	var pruned Pruned
	var err error
	if pruned.Versions, err = q.PruneVersions(ctx, sqlcgen.PruneVersionsParams{DomainID: domainID, Cutoff: before}); err != nil {
		return pruned, fmt.Errorf("prune versions failed: %w", err)
	}
	if pruned.Failures, err = q.PrunePollFailures(ctx, sqlcgen.PrunePollFailuresParams{DomainID: domainID, Cutoff: before}); err != nil {
		return pruned, fmt.Errorf("prune poll failures failed: %w", err)
	}
	if pruned.Gaps, err = q.PrunePollGaps(ctx, sqlcgen.PrunePollGapsParams{DomainID: domainID, Cutoff: before}); err != nil {
		return pruned, fmt.Errorf("prune poll gaps failed: %w", err)
	}
	return pruned, nil
}

// RunRetention prunes history older than retention, now and then once an
// hour, until ctx is cancelled.
func (s *PGStore) RunRetention(ctx context.Context, retention time.Duration) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		pruned, err := s.Prune(ctx, time.Now().Add(-retention))
		switch {
		case ctx.Err() != nil:
			return
		case err != nil:
			slog.Error("retention run failed", "error", err)
		case pruned != (Pruned{}):
			slog.Info("pruned old history", "versions", pruned.Versions, "failures", pruned.Failures, "gaps", pruned.Gaps)
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// SweepResult reports what a check for missing objects found.
type SweepResult struct {
	// Deleted objects were recorded as live but are gone.
	Deleted int64
	// Restored objects were recorded as deleted but are there.
	Restored int64
}

// MarkMissingDeleted marks as deleted every object that is recorded as live
// but is not in present, which maps each naming context to the objects
// found in it. An object recorded as deleted that is in present is marked
// live again.
//
// An object that was found but whose GUID could not be read is matched by
// its distinguished name instead, and is never marked deleted.
//
// Only objects last updated before startedAt are considered: an object
// created while the directory was being listed is not in the list either.
// A naming context whose list is empty is skipped, so that a search that
// returned nothing cannot mark a whole partition as deleted.
//
// Each object marked gets a "deleted" version that repeats its last known
// state. An object that has left the monitored part of the directory looks
// the same from here and is marked too.
func (s *PGStore) MarkMissingDeleted(ctx context.Context, present map[string]Present, startedAt time.Time) (SweepResult, error) {
	var result SweepResult
	err := s.markMissingDeleted(ctx, present, startedAt, &result)
	return result, err
}

func (s *PGStore) markMissingDeleted(ctx context.Context, present map[string]Present, startedAt time.Time, result *SweepResult) error {
	var contexts []string
	var rows [][]any
	unreadable := []string{}
	for nc, found := range present {
		if len(found.GUIDs) == 0 {
			slog.Warn("no objects found in naming context, not checking it for deletions", "naming_context", nc)
			continue
		}
		contexts = append(contexts, nc)
		for _, guid := range found.GUIDs {
			rows = append(rows, []any{pgUUID(guid)})
		}
		for _, dn := range found.UnreadableDNs {
			unreadable = append(unreadable, strings.ToLower(dn))
		}
	}
	if len(contexts) == 0 {
		return nil
	}

	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction failed: %w", err)
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, "CREATE TEMP TABLE present_objects (object_id UUID) ON COMMIT DROP"); err != nil {
		return fmt.Errorf("create temp table failed: %w", err)
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"present_objects"}, []string{"object_id"}, pgx.CopyFromRows(rows)); err != nil {
		return fmt.Errorf("load present objects failed: %w", err)
	}
	if _, err := tx.Exec(ctx, "CREATE INDEX ON present_objects (object_id)"); err != nil {
		return fmt.Errorf("index present objects failed: %w", err)
	}

	tag, err := tx.Exec(ctx, `
		WITH gone AS (
			SELECT o.object_id, o.current_version_id
			FROM Objects o
			WHERE o.domain_id = $1
			  AND o.deleted_at IS NULL
			  AND o.naming_context = ANY($2)
			  AND o.updated_at < $3
			  AND o.current_version_id IS NOT NULL
			  AND NOT EXISTS (SELECT 1 FROM present_objects p WHERE p.object_id = o.object_id)
			  AND lower(o.distinguishedName) <> ALL($5::text[])
		), recorded AS (
			INSERT INTO ObjectVersions (
				object_id, usn_changed, dc_invocation_id, change_type, observed_at, attributes_snapshot, modified_by
			)
			SELECT g.object_id, v.usn_changed, v.dc_invocation_id, 'deleted', now(), v.attributes_snapshot, $4
			FROM gone g
			JOIN ObjectVersions v ON v.version_id = g.current_version_id
			RETURNING object_id, version_id
		)
		UPDATE Objects o
		SET deleted_at = now(), current_version_id = r.version_id, updated_at = now()
		FROM recorded r
		WHERE o.object_id = r.object_id`,
		pgUUID(s.DomainID), contexts, startedAt, versioning.ModifiedBySystem, unreadable)
	if err != nil {
		return fmt.Errorf("mark missing objects failed: %w", err)
	}
	result.Deleted = tag.RowsAffected()

	// The reverse: an object recorded as deleted that is in the directory.
	tag, err = tx.Exec(ctx, `
		WITH back AS (
			SELECT o.object_id, o.current_version_id
			FROM Objects o
			WHERE o.domain_id = $1
			  AND o.deleted_at IS NOT NULL
			  AND o.updated_at < $2
			  AND o.current_version_id IS NOT NULL
			  AND EXISTS (SELECT 1 FROM present_objects p WHERE p.object_id = o.object_id)
		), recorded AS (
			INSERT INTO ObjectVersions (
				object_id, usn_changed, dc_invocation_id, change_type, observed_at, attributes_snapshot, modified_by
			)
			SELECT b.object_id, v.usn_changed, v.dc_invocation_id, 'restored', now(), v.attributes_snapshot, $3
			FROM back b
			JOIN ObjectVersions v ON v.version_id = b.current_version_id
			RETURNING object_id, version_id
		)
		UPDATE Objects o
		SET deleted_at = NULL, current_version_id = r.version_id, updated_at = now()
		FROM recorded r
		WHERE o.object_id = r.object_id`,
		pgUUID(s.DomainID), startedAt, versioning.ModifiedBySystem)
	if err != nil {
		return fmt.Errorf("mark reappeared objects failed: %w", err)
	}
	result.Restored = tag.RowsAffected()

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transaction failed: %w", err)
	}
	return nil
}
