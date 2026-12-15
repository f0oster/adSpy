package poller

import (
	"context"
	"testing"
	"time"

	"f0oster/adspy/activedirectory/schema"
	"f0oster/adspy/database"
	"f0oster/adspy/database/dbtest"
	"f0oster/adspy/snapshot"
	"f0oster/adspy/versioning"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type storeFixture struct {
	pool     *pgxpool.Pool
	store    *PGStore
	identity Identity
}

func newStoreFixture(t *testing.T) *storeFixture {
	t.Helper()
	pool := dbtest.New(t)
	ctx := context.Background()

	registry := schema.NewSchemaRegistry()
	for name, single := range map[string]bool{"cn": true, "description": true, "member": false, "uSNChanged": true} {
		registry.RegisterAttributeSchema(&schema.AttributeSchema{
			ObjectGUID:              uuid.New(),
			AttributeName:           name,
			AttributeLDAPName:       name,
			AttributeIsSingleValued: single,
		})
	}

	domainID := uuid.New()
	snapshots := snapshot.NewService()
	store := &PGStore{
		Pool:       pool,
		Versioning: versioning.NewService(database.NewDBClient(pool), snapshots, domainID, registry),
		DomainID:   domainID,
		DomainName: "DC=example,DC=com",
	}
	identity := Identity{DCFQDN: "dc01.example.com", InvocationID: uuid.New()}
	if err := store.EnsureDomain(ctx, identity); err != nil {
		t.Fatal(err)
	}
	if err := store.PersistSchemas(ctx, registry.GetAllSchemas()); err != nil {
		t.Fatal(err)
	}
	return &storeFixture{pool: pool, store: store, identity: identity}
}

func (f *storeFixture) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := f.pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

func snap(id uuid.UUID, usn int64, attrs map[string][]string) *snapshot.Snapshot {
	return &snapshot.Snapshot{
		ObjectGUID: id,
		ObjectType: "user",
		DN:         "CN=" + attrs["cn"][0] + ",DC=example,DC=com",
		USNChanged: usn,
		Attributes: attrs,
		Timestamp:  time.Now(),
	}
}

func TestPGStore_DuplicateDeliveryIsHarmless(t *testing.T) {
	f := newStoreFixture(t)
	ctx := context.Background()
	id := uuid.New()

	first := snap(id, 10, map[string][]string{"cn": {"alice"}, "description": {"one"}})
	second := snap(id, 11, map[string][]string{"cn": {"alice"}, "description": {"two"}})

	for _, page := range []Page{
		{Snapshots: []*snapshot.Snapshot{first}},
		{Snapshots: []*snapshot.Snapshot{second}},
		// The same pages again, as after an interrupted sync.
		{Snapshots: []*snapshot.Snapshot{second}},
		{Snapshots: []*snapshot.Snapshot{second}},
	} {
		if failed, err := f.store.ApplyPage(ctx, page, nil); err != nil || failed != 0 {
			t.Fatalf("ApplyPage: failed=%d err=%v", failed, err)
		}
	}

	if n := f.count(t, "SELECT count(*) FROM ObjectVersions WHERE object_id = $1", id); n != 2 {
		t.Errorf("object has %d versions, want 2", n)
	}
	if n := f.count(t, "SELECT count(*) FROM AttributeChanges WHERE object_id = $1", id); n != 1 {
		t.Errorf("object has %d change rows, want 1", n)
	}
	if n := f.count(t, "SELECT count(*) FROM PollFailures"); n != 0 {
		t.Errorf("%d poll failures recorded, want 0", n)
	}
}

func TestPGStore_PoisonObjectDoesNotBlockThePage(t *testing.T) {
	f := newStoreFixture(t)
	ctx := context.Background()

	good1 := snap(uuid.New(), 10, map[string][]string{"cn": {"alice"}})
	// PostgreSQL cannot store a NUL character in JSONB, so this object fails.
	poison := snap(uuid.New(), 11, map[string][]string{"cn": {"mallory"}, "description": {"bad\x00value"}})
	good2 := snap(uuid.New(), 12, map[string][]string{"cn": {"bob"}})

	failed, err := f.store.ApplyPage(ctx, Page{Snapshots: []*snapshot.Snapshot{good1, poison, good2}}, &Commit{Cursor: 12})
	if err != nil {
		t.Fatalf("ApplyPage: %v", err)
	}
	if failed != 1 {
		t.Errorf("failed = %d, want 1", failed)
	}

	if n := f.count(t, "SELECT count(*) FROM Objects"); n != 2 {
		t.Errorf("%d objects stored, want the 2 good ones", n)
	}
	if n := f.count(t, "SELECT count(*) FROM PollFailures WHERE object_id = $1 AND usn_changed = 11", poison.ObjectGUID); n != 1 {
		t.Errorf("%d failure rows for the poison object, want 1", n)
	}
	state, err := f.store.SyncState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if state.Cursor != 12 {
		t.Errorf("cursor = %d, want 12: a recorded failure must not hold it back", state.Cursor)
	}
}

func TestPGStore_SourceFailuresAreRecorded(t *testing.T) {
	f := newStoreFixture(t)
	ctx := context.Background()

	page := Page{Failures: []Failure{{DN: "CN=broken,DC=example,DC=com", USN: 7, Error: "entry has no objectGUID"}}}
	if _, err := f.store.ApplyPage(ctx, page, nil); err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, "SELECT count(*) FROM PollFailures WHERE object_id IS NULL AND usn_changed = 7"); n != 1 {
		t.Errorf("%d failure rows, want 1", n)
	}
}

func TestPGStore_CursorOnlyMovesWithCommit(t *testing.T) {
	f := newStoreFixture(t)
	ctx := context.Background()

	if _, err := f.store.ApplyPage(ctx, Page{Snapshots: []*snapshot.Snapshot{snap(uuid.New(), 5, map[string][]string{"cn": {"a"}})}}, nil); err != nil {
		t.Fatal(err)
	}
	state, _ := f.store.SyncState(ctx)
	if state.Cursor != 0 {
		t.Fatalf("cursor = %d after a page without commit, want 0", state.Cursor)
	}

	if _, err := f.store.ApplyPage(ctx, Page{}, &Commit{Cursor: 9}); err != nil {
		t.Fatal(err)
	}
	state, _ = f.store.SyncState(ctx)
	if state.Cursor != 9 {
		t.Errorf("cursor = %d, want 9", state.Cursor)
	}
	if !state.Identity.Matches(f.identity) {
		t.Errorf("identity = %+v, want %+v", state.Identity, f.identity)
	}
}

func TestPGStore_ResetSyncClearsCursorAndObjectUSNs(t *testing.T) {
	f := newStoreFixture(t)
	ctx := context.Background()
	id := uuid.New()

	if _, err := f.store.ApplyPage(ctx, Page{Snapshots: []*snapshot.Snapshot{snap(id, 5, map[string][]string{"cn": {"a"}})}}, &Commit{Cursor: 5}); err != nil {
		t.Fatal(err)
	}

	next := Identity{DCFQDN: "dc02.example.com", InvocationID: uuid.New()}
	if err := f.store.ResetSync(ctx, next); err != nil {
		t.Fatal(err)
	}

	state, _ := f.store.SyncState(ctx)
	if state.Cursor != 0 || !state.Identity.Matches(next) {
		t.Errorf("state = %+v, want cursor 0 and the new identity", state)
	}
	if n := f.count(t, "SELECT count(*) FROM Objects WHERE last_processed_usn IS NOT NULL"); n != 0 {
		t.Errorf("%d objects still carry a USN from the old domain controller", n)
	}
}
