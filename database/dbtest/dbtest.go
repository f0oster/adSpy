// Package dbtest provides a throwaway PostgreSQL database for tests.
//
// Tests that need a database call New. It skips the test unless
// TEST_DATABASE_DSN points at a PostgreSQL server the tests may create
// databases on, for example:
//
//	TEST_DATABASE_DSN=postgres://postgres:example@localhost:5432/postgres
package dbtest

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net/url"
	"os"
	"testing"

	"f0oster/adspy/database"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// New creates an empty database with the adSpy schema applied and returns a
// pool connected to it. The database is dropped when the test ends.
func New(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, _ := NewWithDSN(t)
	return pool
}

// NewWithDSN is New, and also returns the DSN of the database it created.
func NewWithDSN(t *testing.T) (*pgxpool.Pool, string) {
	t.Helper()

	adminDSN := os.Getenv("TEST_DATABASE_DSN")
	if adminDSN == "" {
		t.Skip("TEST_DATABASE_DSN is not set")
	}
	ctx := context.Background()

	admin, err := pgx.Connect(ctx, adminDSN)
	if err != nil {
		t.Fatalf("connecting to TEST_DATABASE_DSN: %v", err)
	}
	name := fmt.Sprintf("adspy_test_%d", rand.Uint64())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name+" ENCODING 'UTF8' TEMPLATE template0"); err != nil {
		admin.Close(ctx)
		t.Fatalf("creating test database: %v", err)
	}

	u, err := url.Parse(adminDSN)
	if err != nil {
		t.Fatalf("TEST_DATABASE_DSN must be a URL: %v", err)
	}
	u.Path = "/" + name

	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatalf("connecting to test database: %v", err)
	}
	t.Cleanup(func() {
		pool.Close()
		admin.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
		admin.Close(ctx)
	})

	if _, err := pool.Exec(ctx, database.SchemaSQL()); err != nil {
		t.Fatalf("applying schema: %v", err)
	}
	return pool, u.String()
}
