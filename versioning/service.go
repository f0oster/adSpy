// Package versioning turns snapshots into versions and change rows.
package versioning

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"f0oster/adspy/activedirectory/schema"
	"f0oster/adspy/database/sqlcgen"
	"f0oster/adspy/diff"
	"f0oster/adspy/snapshot"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ModifiedBySystem is recorded as the author of a version until changes can
// be attributed to the principal that made them.
const ModifiedBySystem = "system"

// Change types recorded on a version.
const (
	// ChangeBaseline is the first sight of an object while its naming
	// context is read in full: it already existed, and this is the state it
	// was found in.
	ChangeBaseline = "baseline"
	// ChangeCreated is the first sight of an object after that.
	ChangeCreated = "created"
	// ChangeModified is a new state of a known object.
	ChangeModified = "modified"
	// ChangeMoved is a new state whose distinguished name differs, which
	// covers both a move and a rename.
	ChangeMoved = "moved"
	// ChangeDeleted is the object being deleted: either its tombstone was
	// seen, or it was found missing from the directory.
	ChangeDeleted = "deleted"
	// ChangeRestored is a deleted object being seen live again.
	ChangeRestored = "restored"
)

// Service handles versioning business logic for Active Directory objects.
type Service struct {
	domainID       uuid.UUID
	schemaRegistry *schema.SchemaRegistry
}

func NewService(domainID uuid.UUID, schemaRegistry *schema.SchemaRegistry) *Service {
	return &Service{domainID: domainID, schemaRegistry: schemaRegistry}
}

// Options describe the sync a batch of snapshots belongs to.
type Options struct {
	// Baseline is set while a naming context is read in full. Objects seen
	// for the first time are then recorded as existing state, not as
	// creations.
	Baseline bool
	// InvocationID identifies the domain controller the USNs came from.
	InvocationID uuid.UUID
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
func (s *Service) Apply(ctx context.Context, tx pgx.Tx, snapshots []*snapshot.Snapshot, opts Options) ([]Failure, error) {
	var failures []Failure

	for _, snap := range snapshots {
		savepoint, err := tx.Begin(ctx)
		if err != nil {
			return failures, fmt.Errorf("failed to create savepoint: %w", err)
		}

		if err := s.processSnapshot(ctx, sqlcgen.New(savepoint), snap, opts); err != nil {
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

func pgUUID(id uuid.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: true}
}

// processSnapshot decides what a snapshot means for the stored object: a
// first version, a new version, or nothing.
func (s *Service) processSnapshot(ctx context.Context, q *sqlcgen.Queries, snap *snapshot.Snapshot, opts Options) error {
	state, err := q.GetObjectState(ctx, pgUUID(snap.ObjectGUID))
	if errors.Is(err, pgx.ErrNoRows) {
		return s.createObject(ctx, q, snap, opts)
	}
	if err != nil {
		return fmt.Errorf("failed to load object: %w", err)
	}

	// The same object is found under another search base after the base DN is
	// changed. The check for missing objects goes by the one recorded here.
	if snap.NamingContext != "" && snap.NamingContext != state.NamingContext {
		if err := q.UpdateObjectNamingContext(ctx, sqlcgen.UpdateObjectNamingContextParams{
			ObjectID:      pgUUID(snap.ObjectGUID),
			NamingContext: snap.NamingContext,
		}); err != nil {
			return fmt.Errorf("failed to update naming context: %w", err)
		}
	}

	// This exact state has been applied before, for example when a sync is
	// repeated after an interruption.
	if state.LastProcessedUsn.Valid && state.LastProcessedUsn.Int64 == snap.USNChanged {
		return nil
	}
	if !state.CurrentVersionID.Valid {
		return fmt.Errorf("object %s has no current version", snap.ObjectGUID)
	}

	previousJSON, err := q.GetVersionSnapshot(ctx, state.CurrentVersionID.Int64)
	if err != nil {
		return fmt.Errorf("failed to load previous snapshot: %w", err)
	}
	var previous map[string][]string
	if err := json.Unmarshal(previousJSON, &previous); err != nil {
		return fmt.Errorf("failed to unmarshal previous snapshot: %w", err)
	}

	changes := diff.FindChanges(previous, snap.Attributes, s.isSingleValued)
	// A deleted object that is seen live again is recorded as restored even
	// if none of its attributes differ.
	reappeared := state.DeletedAt.Valid && !snap.IsDeleted
	if len(changes) == 0 && !reappeared {
		// Nothing that is tracked differs. Remember the USN so the object is
		// skipped if this page is delivered again.
		return q.UpdateObjectUSN(ctx, sqlcgen.UpdateObjectUSNParams{
			ObjectID:         pgUUID(snap.ObjectGUID),
			LastProcessedUsn: pgtype.Int8{Int64: snap.USNChanged, Valid: true},
		})
	}

	wasDeleted := state.DeletedAt.Valid
	identity := objectIdentity{Type: snap.ObjectType, DN: snap.DN}

	changeType := ChangeModified
	switch {
	case snap.IsDeleted:
		// A tombstone is renamed and moved to Deleted Objects, and loses
		// most of its attributes. Keep what the object was called while it
		// existed, so it can still be recognised.
		identity = objectIdentity{Type: state.ObjectType, DN: state.Distinguishedname, DeletedAt: state.DeletedAt}
		if !wasDeleted {
			changeType = ChangeDeleted
			identity.DeletedAt = deletionTime(snap)
		}
	case wasDeleted:
		changeType = ChangeRestored
	case !strings.EqualFold(state.Distinguishedname, snap.DN):
		changeType = ChangeMoved
	}

	versionID, err := s.insertVersion(ctx, q, snap, changeType, identity, opts)
	if err != nil {
		return err
	}
	for _, change := range changes {
		if err := s.recordChange(ctx, q, versionID, snap, change); err != nil {
			return err
		}
	}

	slog.Debug("updated object", "object", snap.ObjectGUID, "dn", snap.DN, "changes", len(changes), "usn", snap.USNChanged)
	return nil
}

func (s *Service) createObject(ctx context.Context, q *sqlcgen.Queries, snap *snapshot.Snapshot, opts Options) error {
	// An object first seen as a tombstone was deleted before adSpy knew it.
	identity := objectIdentity{Type: snap.ObjectType, DN: snap.DN}
	if snap.IsDeleted {
		identity.DeletedAt = deletionTime(snap)
	}

	if err := q.InsertObject(ctx, sqlcgen.InsertObjectParams{
		ObjectID:          pgUUID(snap.ObjectGUID),
		ObjectType:        snap.ObjectType,
		DistinguishedName: snap.DN,
		NamingContext:     snap.NamingContext,
		DomainID:          pgUUID(s.domainID),
		DeletedAt:         identity.DeletedAt,
	}); err != nil {
		return fmt.Errorf("failed to insert object: %w", err)
	}

	changeType := ChangeCreated
	if opts.Baseline {
		changeType = ChangeBaseline
	}
	if _, err := s.insertVersion(ctx, q, snap, changeType, identity, opts); err != nil {
		return err
	}

	slog.Debug("created object", "object", snap.ObjectGUID, "dn", snap.DN, "usn", snap.USNChanged, "change_type", changeType)
	return nil
}

// objectIdentity is what the Objects row says about an object: what it is,
// what it is called, and whether it is deleted.
type objectIdentity struct {
	Type      string
	DN        string
	DeletedAt pgtype.Timestamptz
}

// deletionTime is when a tombstone says the object was deleted: the last
// change to it, or failing that, when the poller saw it.
func deletionTime(snap *snapshot.Snapshot) pgtype.Timestamptz {
	if snap.WhenChanged != nil {
		return pgtype.Timestamptz{Time: *snap.WhenChanged, Valid: true}
	}
	return pgtype.Timestamptz{Time: snap.ObservedAt, Valid: true}
}

// insertVersion stores a version and makes it the object's current one.
func (s *Service) insertVersion(
	ctx context.Context, q *sqlcgen.Queries, snap *snapshot.Snapshot, changeType string,
	identity objectIdentity, opts Options,
) (int64, error) {
	snapshotJSON, err := json.Marshal(snap.Attributes)
	if err != nil {
		return 0, fmt.Errorf("failed to marshal attributes: %w", err)
	}

	whenChanged := pgtype.Timestamptz{}
	if snap.WhenChanged != nil {
		whenChanged = pgtype.Timestamptz{Time: *snap.WhenChanged, Valid: true}
	}

	versionID, err := q.InsertVersion(ctx, sqlcgen.InsertVersionParams{
		ObjectID:           pgUUID(snap.ObjectGUID),
		UsnChanged:         snap.USNChanged,
		DcInvocationID:     pgtype.UUID{Bytes: opts.InvocationID, Valid: opts.InvocationID != uuid.Nil},
		ChangeType:         changeType,
		ObservedAt:         pgtype.Timestamptz{Time: snap.ObservedAt, Valid: true},
		WhenChanged:        whenChanged,
		AttributesSnapshot: snapshotJSON,
		ModifiedBy:         pgtype.Text{String: ModifiedBySystem, Valid: true},
	})
	if err != nil {
		return 0, fmt.Errorf("failed to create version: %w", err)
	}

	if err := q.UpdateObjectVersion(ctx, sqlcgen.UpdateObjectVersionParams{
		ObjectID:          pgUUID(snap.ObjectGUID),
		ObjectType:        identity.Type,
		DistinguishedName: identity.DN,
		LastProcessedUsn:  pgtype.Int8{Int64: snap.USNChanged, Valid: true},
		CurrentVersionID:  pgtype.Int8{Int64: versionID, Valid: true},
		DeletedAt:         identity.DeletedAt,
	}); err != nil {
		return 0, fmt.Errorf("failed to update object: %w", err)
	}
	return versionID, nil
}

func (s *Service) isSingleValued(name string) bool {
	attrSchema, ok := s.schemaRegistry.GetAttributeSchema(name)
	return ok && attrSchema.AttributeIsSingleValued
}

func (s *Service) recordChange(
	ctx context.Context, q *sqlcgen.Queries, versionID int64, snap *snapshot.Snapshot, change diff.AttributeChange,
) error {
	attrSchema, ok := s.schemaRegistry.GetAttributeSchema(change.Name)
	if !ok {
		slog.Warn("unknown attribute, skipping change record", "attribute", change.Name, "dn", snap.DN)
		return nil
	}

	params := sqlcgen.InsertAttributeChangeParams{
		VersionID:         versionID,
		AttributeSchemaID: pgUUID(attrSchema.ObjectGUID),
	}

	var err error
	if change.MultiValued {
		if params.AddedValues, err = marshalValues(change.Added, true); err != nil {
			return fmt.Errorf("failed to marshal added values for %s: %w", change.Name, err)
		}
		if params.RemovedValues, err = marshalValues(change.Removed, true); err != nil {
			return fmt.Errorf("failed to marshal removed values for %s: %w", change.Name, err)
		}
	} else {
		if params.OldValue, err = marshalValues(change.Old, false); err != nil {
			return fmt.Errorf("failed to marshal old value for %s: %w", change.Name, err)
		}
		if params.NewValue, err = marshalValues(change.New, false); err != nil {
			return fmt.Errorf("failed to marshal new value for %s: %w", change.Name, err)
		}
	}

	if err := q.InsertAttributeChange(ctx, params); err != nil {
		return fmt.Errorf("failed to record attribute change for %s: %w", change.Name, err)
	}
	return nil
}

// marshalValues encodes values as a JSON array. A nil slice becomes SQL NULL,
// meaning the attribute was absent, unless emptyAsArray asks for an empty
// array instead.
func marshalValues(values []string, emptyAsArray bool) ([]byte, error) {
	if values == nil {
		if emptyAsArray {
			return []byte("[]"), nil
		}
		return nil, nil
	}
	return json.Marshal(values)
}
