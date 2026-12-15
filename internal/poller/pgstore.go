package poller

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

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
	err := sqlcgen.New(s.Pool).UpdateDomainHighestUSN(ctx, sqlcgen.UpdateDomainHighestUSNParams{
		DomainID:   pgUUID(s.DomainID),
		HighestUsn: highestUSN,
	})
	if err != nil {
		return fmt.Errorf("update domain highest USN failed: %w", err)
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

	q := sqlcgen.New(tx)
	for _, attr := range schemas {
		if err := q.UpsertAttributeSchema(ctx, sqlcgen.UpsertAttributeSchemaParams{
			ObjectGuid:      pgUUID(attr.ObjectGUID),
			DomainID:        pgUUID(s.DomainID),
			LdapDisplayName: attr.AttributeLDAPName,
			AttributeName:   attr.AttributeName,
			AttributeID:     attr.AttributeID,
			AttributeSyntax: attr.AttributeSyntax,
			OmSyntax:        attr.AttributeOMSyntax,
			SyntaxName:      pgtype.Text{String: attr.AttributeFieldType.SyntaxName, Valid: attr.AttributeFieldType.SyntaxName != ""},
			IsSingleValued:  attr.AttributeIsSingleValued,
		}); err != nil {
			return fmt.Errorf("upsert attribute schema %s failed: %w", attr.AttributeLDAPName, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transaction failed: %w", err)
	}
	slog.Info("persisted attribute schemas", "count", len(schemas))
	return nil
}
