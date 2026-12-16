package database_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net/url"
	"os"
	"testing"

	"f0oster/adspy/database"
	"f0oster/adspy/database/dbtest"

	"github.com/jackc/pgx/v5"
)

// These are refused before anything is connected to: the port is not in use.
func TestResetDatabase_RefusesUnsafeTargets(t *testing.T) {
	t.Setenv("PGDATABASE", "")
	const server = "postgres://user:secret@127.0.0.1:1/"
	for name, dsns := range map[string][2]string{
		"no database":             {server + "postgres", server},
		"postgres":                {server + "other", server + "postgres"},
		"template":                {server + "postgres", server + "template1"},
		"the management database": {server + "shared", server + "shared"},
	} {
		t.Run(name, func(t *testing.T) {
			err := database.ResetDatabase(context.Background(), dsns[0], dsns[1])
			if err == nil {
				t.Fatal("expected the reset to be refused")
			}
			if got := err.Error(); len(got) < 13 || got[len(got)-13:] != "not resetting" {
				t.Errorf("error = %q, want a refusal", got)
			}
		})
	}
}

func TestResetDatabase_ResetsOnlyTheNamedDatabase(t *testing.T) {
	// Skips the test when there is no server. It also stands for another
	// database on it, which must be left alone.
	other, _ := dbtest.NewWithDSN(t)
	ctx := context.Background()
	managementDSN := os.Getenv("TEST_DATABASE_DSN")

	// A name that only works when it is quoted.
	name := fmt.Sprintf("adSpy-test_%d", rand.Uint64())
	u, err := url.Parse(managementDSN)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	t.Cleanup(func() {
		conn, err := pgx.Connect(ctx, managementDSN)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close(ctx)
		if _, err := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()); err != nil {
			t.Error(err)
		}
	})

	const insert = "INSERT INTO Domains (domain_id, domain_name, domain_controller) VALUES (gen_random_uuid(), 'a', 'b')"
	if _, err := other.Exec(ctx, insert); err != nil {
		t.Fatal(err)
	}

	// The first reset creates the database, the second one empties it.
	for range 2 {
		if err := database.ResetDatabase(ctx, managementDSN, u.String()); err != nil {
			t.Fatal(err)
		}
		conn, err := pgx.Connect(ctx, u.String())
		if err != nil {
			t.Fatal(err)
		}
		var rows int
		err = conn.QueryRow(ctx, "SELECT count(*) FROM Domains").Scan(&rows)
		if err == nil {
			_, err = conn.Exec(ctx, insert)
		}
		conn.Close(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if rows != 0 {
			t.Errorf("%d rows left after a reset, want 0", rows)
		}
	}

	var rows int
	if err := other.QueryRow(ctx, "SELECT count(*) FROM Domains").Scan(&rows); err != nil || rows != 1 {
		t.Errorf("another database on the server was affected: %d rows, %v", rows, err)
	}
}
