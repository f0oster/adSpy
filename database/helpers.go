package database

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"
)

//go:embed schema.sql
var schemaSQL string

// SchemaSQL returns the statements that create the adSpy schema.
func SchemaSQL() string {
	return schemaSQL
}

// ResetDatabase drops the database named in adSpyDSN, if it exists, and
// creates it again with empty tables. managementDSN must connect to another
// database on the same server.
func ResetDatabase(ctx context.Context, managementDSN, adSpyDSN string) error {
	name, err := resetTarget(managementDSN, adSpyDSN)
	if err != nil {
		return err
	}

	management, err := pgx.Connect(ctx, managementDSN)
	if err != nil {
		return fmt.Errorf("connecting with DB_MANAGEMENT_DSN: %w", err)
	}
	defer management.Close(context.WithoutCancel(ctx))

	slog.Warn("dropping and recreating the database, all recorded history in it is deleted",
		"database", name, "server", management.Config().Host, "port", management.Config().Port)
	quoted := pgx.Identifier{name}.Sanitize()
	if _, err := management.Exec(ctx, "DROP DATABASE IF EXISTS "+quoted); err != nil {
		return fmt.Errorf("dropping database %s: %w", quoted, err)
	}
	if _, err := management.Exec(ctx, "CREATE DATABASE "+quoted); err != nil {
		return fmt.Errorf("creating database %s: %w", quoted, err)
	}

	adSpy, err := pgx.Connect(ctx, adSpyDSN)
	if err != nil {
		return fmt.Errorf("connecting with DB_ADSPY_DSN: %w", err)
	}
	defer adSpy.Close(context.WithoutCancel(ctx))

	if _, err := adSpy.Exec(ctx, schemaSQL); err != nil {
		return fmt.Errorf("creating tables in %s: %w", quoted, err)
	}
	slog.Info("database created", "database", name)
	return nil
}

// resetTarget returns the name of the database to reset. It refuses when
// there is none, or when it is one that should never be dropped.
func resetTarget(managementDSN, adSpyDSN string) (string, error) {
	adSpy, err := pgx.ParseConfig(adSpyDSN)
	if err != nil {
		return "", fmt.Errorf("reading DB_ADSPY_DSN: %w", err)
	}
	management, err := pgx.ParseConfig(managementDSN)
	if err != nil {
		return "", fmt.Errorf("reading DB_MANAGEMENT_DSN: %w", err)
	}

	switch adSpy.Database {
	case "":
		return "", errors.New("DB_ADSPY_DSN does not name a database, not resetting")
	case "postgres", "template0", "template1":
		return "", fmt.Errorf("DB_ADSPY_DSN names the system database %q, not resetting", adSpy.Database)
	case management.Database:
		return "", fmt.Errorf("DB_ADSPY_DSN and DB_MANAGEMENT_DSN both name the database %q, not resetting", adSpy.Database)
	}
	return adSpy.Database, nil
}
