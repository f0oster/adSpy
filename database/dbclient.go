package database

import (
	"context"
	"fmt"
	"time"

	"f0oster/adspy/database/sqlcgen"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type DBClient struct {
	pool    *pgxpool.Pool
	queries *sqlcgen.Queries
}

// Pool returns the underlying connection pool.
func (r *DBClient) Pool() *pgxpool.Pool {
	return r.pool
}

func NewDBClient(pool *pgxpool.Pool) *DBClient {
	return &DBClient{
		pool:    pool,
		queries: sqlcgen.New(pool),
	}
}

// Returns the last processed USN (nil if this is a new object).
func (r *DBClient) UpsertObject(
	ctx context.Context,
	tx pgx.Tx,
	objectID uuid.UUID,
	objectType string,
	dn string,
	domainID uuid.UUID,
) (*int64, error) {
	txQueries := r.queries.WithTx(tx)

	currentUSN, err := txQueries.UpsertObject(ctx, sqlcgen.UpsertObjectParams{
		ObjectID:          uuidToPgtype(objectID),
		ObjectType:        objectType,
		Distinguishedname: dn,
		DomainID:          uuidToPgtype(domainID),
	})
	if err != nil {
		return nil, fmt.Errorf("upsert object query failed: %w", err)
	}

	return pgtypeToInt64(currentUSN), nil
}

func (r *DBClient) GetVersionSnapshot(
	ctx context.Context,
	tx pgx.Tx,
	objectID uuid.UUID,
	usnChanged int64,
) ([]byte, error) {
	txQueries := r.queries.WithTx(tx)

	snapshotJSON, err := txQueries.GetPreviousSnapshot(ctx, sqlcgen.GetPreviousSnapshotParams{
		ObjectID:   uuidToPgtype(objectID),
		UsnChanged: usnChanged,
	})
	if err != nil {
		return nil, fmt.Errorf("get version snapshot query failed: %w", err)
	}
	return snapshotJSON, nil
}

func (r *DBClient) CreateVersion(
	ctx context.Context,
	tx pgx.Tx,
	objectID uuid.UUID,
	usnChanged int64,
	timestamp time.Time,
	attributesJSON []byte,
	modifiedBy string,
) error {
	txQueries := r.queries.WithTx(tx)

	err := txQueries.InsertVersion(ctx, sqlcgen.InsertVersionParams{
		ObjectID:           uuidToPgtype(objectID),
		UsnChanged:         usnChanged,
		Timestamp:          pgtype.Timestamp{Time: timestamp, Valid: true},
		AttributesSnapshot: attributesJSON,
		ModifiedBy:         pgtype.Text{String: modifiedBy, Valid: true},
	})
	if err != nil {
		return fmt.Errorf("create version query failed: %w", err)
	}
	return nil
}

func (r *DBClient) UpdateLastProcessedUSN(
	ctx context.Context,
	tx pgx.Tx,
	usnChanged int64,
	objectID uuid.UUID,
) error {
	txQueries := r.queries.WithTx(tx)

	err := txQueries.UpdateLastProcessedUSN(ctx, sqlcgen.UpdateLastProcessedUSNParams{
		LastProcessedUsn: pgtype.Int8{Int64: usnChanged, Valid: true},
		ObjectID:         uuidToPgtype(objectID),
	})
	if err != nil {
		return fmt.Errorf("update last processed USN query failed: %w", err)
	}
	return nil
}

func (r *DBClient) RecordAttributeChange(
	ctx context.Context,
	tx pgx.Tx,
	objectID uuid.UUID,
	usnChanged int64,
	attributeSchemaID uuid.UUID,
	oldValue []byte,
	newValue []byte,
	timestamp time.Time,
) error {
	txQueries := r.queries.WithTx(tx)

	err := txQueries.InsertAttributeChange(ctx, sqlcgen.InsertAttributeChangeParams{
		ObjectID:          uuidToPgtype(objectID),
		UsnChanged:        usnChanged,
		AttributeSchemaID: uuidToPgtype(attributeSchemaID),
		OldValue:          oldValue,
		NewValue:          newValue,
		Timestamp:         pgtype.Timestamp{Time: timestamp, Valid: true},
	})
	if err != nil {
		return fmt.Errorf("record attribute change query failed: %w", err)
	}
	return nil
}

func (r *DBClient) BeginTx(ctx context.Context) (pgx.Tx, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin transaction failed: %w", err)
	}
	return tx, nil
}

func (r *DBClient) CommitTx(ctx context.Context, tx pgx.Tx) error {
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transaction failed: %w", err)
	}
	return nil
}

func (r *DBClient) RollbackTx(ctx context.Context, tx pgx.Tx) error {
	// Rollback returns an error if transaction is already committed/rolled back
	return tx.Rollback(ctx)
}

// Helper functions for UUID conversion

func uuidToPgtype(id uuid.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: true}
}

func pgtypeToInt64(val pgtype.Int8) *int64 {
	if !val.Valid {
		return nil
	}
	return &val.Int64
}
