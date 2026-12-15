package poller

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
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
	row, err := sqlcgen.New(s.Pool).GetDomainSyncState(ctx, pgUUID(s.DomainID))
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
