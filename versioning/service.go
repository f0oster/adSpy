package versioning

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"f0oster/adspy/activedirectory/schema"
	"f0oster/adspy/database"
	"f0oster/adspy/diff"
	"f0oster/adspy/snapshot"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Service handles versioning business logic for Active Directory objects.
// It orchestrates snapshot comparison, version creation, and change tracking.
type Service struct {
	dbClient        *database.DBClient
	snapshotService *snapshot.Service
	domainID        uuid.UUID
	schemaRegistry  *schema.SchemaRegistry
}

func NewService(
	client *database.DBClient,
	snapSvc *snapshot.Service,
	domainID uuid.UUID,
	schemaRegistry *schema.SchemaRegistry,
) *Service {
	return &Service{
		dbClient:        client,
		snapshotService: snapSvc,
		domainID:        domainID,
		schemaRegistry:  schemaRegistry,
	}
}

// Failure describes a snapshot that could not be applied.
type Failure struct {
	Snapshot *snapshot.Snapshot
	Err      error
}

// Apply persists a batch of snapshots inside tx.
//
// Each snapshot is applied under its own savepoint. If one fails, its work is
// rolled back, it is returned as a Failure, and the rest of the batch still
// goes ahead. An error is returned only when the transaction itself can no
// longer be used.
func (s *Service) Apply(ctx context.Context, tx pgx.Tx, snapshots []*snapshot.Snapshot) ([]Failure, error) {
	var failures []Failure

	for _, snap := range snapshots {
		savepoint, err := tx.Begin(ctx)
		if err != nil {
			return failures, fmt.Errorf("failed to create savepoint: %w", err)
		}

		if err := s.processSnapshot(ctx, savepoint, snap); err != nil {
			if rollbackErr := savepoint.Rollback(ctx); rollbackErr != nil {
				return failures, fmt.Errorf("failed to roll back %s: %w", snap.DN, errors.Join(err, rollbackErr))
			}
			if ctx.Err() != nil {
				return failures, ctx.Err()
			}
			failures = append(failures, Failure{Snapshot: snap, Err: err})
			continue
		}

		if err := savepoint.Commit(ctx); err != nil {
			return failures, fmt.Errorf("failed to release savepoint for %s: %w", snap.DN, err)
		}
	}

	return failures, nil
}

// processSnapshot handles a single snapshot within a transaction.
// Business logic: Determines whether this is a new object or an update.
func (s *Service) processSnapshot(ctx context.Context, tx pgx.Tx, snap *snapshot.Snapshot) error {
	// Upsert the object record
	currentUSN, err := s.dbClient.UpsertObject(
		ctx, tx,
		snap.ObjectGUID,
		snap.ObjectType,
		snap.DN,
		s.domainID,
	)
	if err != nil {
		return fmt.Errorf("upsert object failed: %w", err)
	}

	// Business decision: New object (no current USN) or existing object?
	if currentUSN == nil {
		return s.createInitialVersion(ctx, tx, snap)
	}

	// This exact state has been applied before, for example when a sync is
	// repeated after an interruption.
	if *currentUSN == snap.USNChanged {
		return nil
	}

	// Existing object - check for changes
	return s.updateIfChanged(ctx, tx, snap, *currentUSN)
}

// createInitialVersion creates the first version for a new object.
// Business logic: New objects always get an initial version.
func (s *Service) createInitialVersion(ctx context.Context, tx pgx.Tx, snap *snapshot.Snapshot) error {
	snapshotJSON, err := json.Marshal(snap.Attributes)
	if err != nil {
		return fmt.Errorf("failed to marshal attributes: %w", err)
	}

	// Create new version using the object's USN
	if err := s.dbClient.CreateVersion(
		ctx, tx,
		snap.ObjectGUID,
		snap.USNChanged,
		snap.Timestamp,
		snapshotJSON,
		ModifiedBySystem,
	); err != nil {
		return fmt.Errorf("failed to create version: %w", err)
	}

	// Update object to point to this version's USN
	if err := s.dbClient.UpdateLastProcessedUSN(ctx, tx, snap.USNChanged, snap.ObjectGUID); err != nil {
		return fmt.Errorf("failed to update current USN: %w", err)
	}

	slog.Debug("created object", "object", snap.ObjectGUID, "dn", snap.DN, "usn", snap.USNChanged)
	return nil
}

// updateIfChanged checks if the snapshot differs from the previous version.
// Business logic: Only create a new version if attributes actually changed.
func (s *Service) updateIfChanged(ctx context.Context, tx pgx.Tx, snap *snapshot.Snapshot, currentUSN int64) error {
	// Load previous snapshot from database using composite key
	previousJSON, err := s.dbClient.GetVersionSnapshot(ctx, tx, snap.ObjectGUID, currentUSN)
	if err != nil {
		return fmt.Errorf("failed to load previous snapshot: %w", err)
	}

	var previousAttributes map[string][]string
	if err := json.Unmarshal(previousJSON, &previousAttributes); err != nil {
		return fmt.Errorf("failed to unmarshal previous snapshot: %w", err)
	}

	// Business logic: Compare snapshots to detect changes
	changes := s.snapshotService.CompareSnapshots(previousAttributes, snap.Attributes)

	// Business decision: No changes = no new version needed
	if len(changes) == 0 {
		return nil
	}

	snapshotJSON, err := json.Marshal(snap.Attributes)
	if err != nil {
		return fmt.Errorf("failed to marshal attributes: %w", err)
	}

	// Create new version using the snapshot's USN
	if err := s.dbClient.CreateVersion(
		ctx, tx,
		snap.ObjectGUID,
		snap.USNChanged,
		snap.Timestamp,
		snapshotJSON,
		ModifiedBySystem,
	); err != nil {
		return fmt.Errorf("failed to create new version: %w", err)
	}

	// Update current USN pointer
	if err := s.dbClient.UpdateLastProcessedUSN(ctx, tx, snap.USNChanged, snap.ObjectGUID); err != nil {
		return fmt.Errorf("failed to update current USN: %w", err)
	}

	// Record individual attribute changes
	recorded := 0
	for _, change := range changes {
		if err := s.recordChange(ctx, tx, snap, change); err != nil {
			return err
		}
		recorded++
	}

	slog.Debug("updated object", "object", snap.ObjectGUID, "dn", snap.DN, "changes", recorded, "usn", snap.USNChanged)
	return nil
}

func (s *Service) recordChange(ctx context.Context, tx pgx.Tx, snap *snapshot.Snapshot, change diff.AttributeChange) error {
	// Look up attribute schema ID from the schema registry
	attrSchema, ok := s.schemaRegistry.GetAttributeSchema(change.Name)
	if !ok {
		slog.Warn("unknown attribute, skipping change record", "attribute", change.Name, "dn", snap.DN)
		return nil
	}

	oldJSON, err := json.Marshal(change.Old)
	if err != nil {
		return fmt.Errorf("failed to marshal old value for %s: %w", change.Name, err)
	}
	newJSON, err := json.Marshal(change.New)
	if err != nil {
		return fmt.Errorf("failed to marshal new value for %s: %w", change.Name, err)
	}

	if err := s.dbClient.RecordAttributeChange(
		ctx, tx,
		snap.ObjectGUID,
		snap.USNChanged,
		attrSchema.ObjectGUID,
		oldJSON,
		newJSON,
		snap.Timestamp,
	); err != nil {
		return fmt.Errorf("failed to record attribute change for %s: %w", change.Name, err)
	}
	return nil
}
