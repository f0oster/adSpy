package poller

import (
	"context"
	"slices"
	"testing"
	"time"

	"f0oster/adspy/activedirectory/schema"
	"f0oster/adspy/database/dbtest"
	"f0oster/adspy/database/sqlcgen"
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
	store := &PGStore{
		Pool:       pool,
		Versioning: versioning.NewService(domainID, registry),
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
		ObservedAt: time.Now(),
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
	if n := f.count(t, "SELECT count(*) FROM AttributeChanges c JOIN ObjectVersions v USING (version_id) WHERE v.object_id = $1", id); n != 1 {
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

func TestPGStore_RemembersNamingContexts(t *testing.T) {
	f := newStoreFixture(t)
	ctx := context.Background()

	check := func(want ...string) {
		t.Helper()
		state, err := f.store.SyncState(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(state.NamingContexts, want) {
			t.Errorf("naming contexts = %v, want %v", state.NamingContexts, want)
		}
	}

	check()
	for _, contexts := range [][]string{{"DC=a", "DC=b"}, {"DC=b"}} {
		if _, err := f.store.ApplyPage(ctx, Page{}, &Commit{Cursor: 5, NamingContexts: contexts}); err != nil {
			t.Fatal(err)
		}
		check(contexts...)
	}
	// Only the commit at the end of a cycle changes them.
	f.apply(t, Page{})
	check("DC=b")

	if err := f.store.ResetSync(ctx, Identity{DCFQDN: "dc02.example.com", InvocationID: uuid.New()}); err != nil {
		t.Fatal(err)
	}
	check()
}

// After the base DN is widened, the same objects are found under another
// search base. They must still be checked for deletion.
func TestPGStore_WidenedBaseDNKeepsObjectsInTheSweep(t *testing.T) {
	f := newStoreFixture(t)
	ctx := context.Background()
	gone, other := uuid.New(), uuid.New()

	narrow := snap(gone, 10, map[string][]string{"cn": {"alice"}})
	narrow.NamingContext = "OU=Staff,DC=example,DC=com"
	f.apply(t, Page{Baseline: true, Snapshots: []*snapshot.Snapshot{narrow}})

	// Unchanged, so only the search base differs.
	wide := snap(gone, 10, map[string][]string{"cn": {"alice"}})
	wide.NamingContext = "DC=example,DC=com"
	kept := snap(other, 11, map[string][]string{"cn": {"bob"}})
	kept.NamingContext = "DC=example,DC=com"
	f.apply(t, Page{Baseline: true, Snapshots: []*snapshot.Snapshot{wide, kept}})

	if got := f.changeTypes(t, gone); !slices.Equal(got, []string{"baseline"}) {
		t.Errorf("change types after widening = %v, want [baseline]", got)
	}
	result, err := f.store.MarkMissingDeleted(ctx,
		map[string]Present{"DC=example,DC=com": {GUIDs: []uuid.UUID{other}}}, time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if result.Deleted != 1 {
		t.Errorf("marked %d objects deleted, want 1", result.Deleted)
	}
}

func (f *storeFixture) apply(t *testing.T, page Page) {
	t.Helper()
	if failed, err := f.store.ApplyPage(context.Background(), page, nil); err != nil || failed != 0 {
		t.Fatalf("ApplyPage: failed=%d err=%v", failed, err)
	}
}

// changeTypes returns the change types of an object's versions, oldest first.
func (f *storeFixture) changeTypes(t *testing.T, id uuid.UUID) []string {
	t.Helper()
	rows, err := f.pool.Query(context.Background(),
		"SELECT change_type FROM ObjectVersions WHERE object_id = $1 ORDER BY version_id", id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var types []string
	for rows.Next() {
		var changeType string
		if err := rows.Scan(&changeType); err != nil {
			t.Fatal(err)
		}
		types = append(types, changeType)
	}
	return types
}

func TestPGStore_BaselineVersusCreated(t *testing.T) {
	f := newStoreFixture(t)
	existing, added := uuid.New(), uuid.New()

	// Found during the full sync: it already existed.
	f.apply(t, Page{Baseline: true, InvocationID: f.identity.InvocationID,
		Snapshots: []*snapshot.Snapshot{snap(existing, 10, map[string][]string{"cn": {"alice"}})}})
	// First seen afterwards: it was created.
	f.apply(t, Page{InvocationID: f.identity.InvocationID,
		Snapshots: []*snapshot.Snapshot{snap(added, 20, map[string][]string{"cn": {"bob"}})}})

	if got := f.changeTypes(t, existing); !slices.Equal(got, []string{"baseline"}) {
		t.Errorf("existing object: change types %v, want [baseline]", got)
	}
	if got := f.changeTypes(t, added); !slices.Equal(got, []string{"created"}) {
		t.Errorf("new object: change types %v, want [created]", got)
	}

	var invocation uuid.UUID
	if err := f.pool.QueryRow(context.Background(),
		"SELECT dc_invocation_id FROM ObjectVersions WHERE object_id = $1", added).Scan(&invocation); err != nil {
		t.Fatal(err)
	}
	if invocation != f.identity.InvocationID {
		t.Errorf("version records invocation ID %s, want %s", invocation, f.identity.InvocationID)
	}
}

func TestPGStore_MoveIsRecordedAsMoved(t *testing.T) {
	f := newStoreFixture(t)
	id := uuid.New()

	before := snap(id, 10, map[string][]string{"cn": {"alice"}, "description": {"one"}})
	edited := snap(id, 11, map[string][]string{"cn": {"alice"}, "description": {"two"}})
	moved := snap(id, 12, map[string][]string{"cn": {"alice"}, "description": {"three"}})
	moved.DN = "CN=alice,OU=Staff,DC=example,DC=com"

	for _, s := range []*snapshot.Snapshot{before, edited, moved} {
		f.apply(t, Page{Snapshots: []*snapshot.Snapshot{s}})
	}

	if got := f.changeTypes(t, id); !slices.Equal(got, []string{"created", "modified", "moved"}) {
		t.Errorf("change types %v, want [created modified moved]", got)
	}
	var dn string
	if err := f.pool.QueryRow(context.Background(),
		"SELECT distinguishedName FROM Objects WHERE object_id = $1", id).Scan(&dn); err != nil {
		t.Fatal(err)
	}
	if dn != moved.DN {
		t.Errorf("object DN is %q, want %q", dn, moved.DN)
	}
}

func TestPGStore_MultiValuedChangesStoreAddedAndRemoved(t *testing.T) {
	f := newStoreFixture(t)
	ctx := context.Background()
	id := uuid.New()

	f.apply(t, Page{Snapshots: []*snapshot.Snapshot{
		snap(id, 10, map[string][]string{"cn": {"staff"}, "member": {"a", "b", "c"}})}})
	// The same members in a different order are not a change.
	f.apply(t, Page{Snapshots: []*snapshot.Snapshot{
		snap(id, 11, map[string][]string{"cn": {"staff"}, "member": {"c", "a", "b"}})}})

	if n := f.count(t, "SELECT count(*) FROM ObjectVersions WHERE object_id = $1", id); n != 1 {
		t.Fatalf("reordering created a version: object has %d, want 1", n)
	}

	f.apply(t, Page{Snapshots: []*snapshot.Snapshot{
		snap(id, 12, map[string][]string{"cn": {"staff"}, "member": {"a", "c", "d"}})}})

	var added, removed string
	var oldValue, newValue *string
	if err := f.pool.QueryRow(ctx, `
		SELECT c.added_values::text, c.removed_values::text, c.old_value::text, c.new_value::text
		FROM AttributeChanges c
		JOIN ObjectVersions v USING (version_id)
		JOIN AttributeSchemas s ON s.object_guid = c.attribute_schema_id
		WHERE v.object_id = $1 AND s.ldap_display_name = 'member'`, id,
	).Scan(&added, &removed, &oldValue, &newValue); err != nil {
		t.Fatal(err)
	}
	if added != `["d"]` || removed != `["b"]` {
		t.Errorf("added=%s removed=%s, want [\"d\"] and [\"b\"]", added, removed)
	}
	if oldValue != nil || newValue != nil {
		t.Errorf("a multi-valued change should not store whole old and new values")
	}
}

func TestPGStore_RepeatAfterNoTrackedChangeIsSkipped(t *testing.T) {
	f := newStoreFixture(t)
	id := uuid.New()
	attrs := map[string][]string{"cn": {"alice"}}

	f.apply(t, Page{Snapshots: []*snapshot.Snapshot{snap(id, 10, attrs)}})
	// A newer USN with nothing tracked changed: no version, but the USN is remembered.
	f.apply(t, Page{Snapshots: []*snapshot.Snapshot{snap(id, 11, attrs)}})

	if n := f.count(t, "SELECT count(*) FROM ObjectVersions WHERE object_id = $1", id); n != 1 {
		t.Errorf("object has %d versions, want 1", n)
	}
	if n := f.count(t, "SELECT last_processed_usn FROM Objects WHERE object_id = $1", id); n != 11 {
		t.Errorf("last processed USN is %d, want 11", n)
	}
}

func TestPGStore_GapIsRecordedWhenCatchingUpAfterSilence(t *testing.T) {
	f := newStoreFixture(t)
	ctx := context.Background()
	f.store.GapThreshold = time.Minute
	id := uuid.New()

	commit := func(usn int64, s *snapshot.Snapshot) {
		t.Helper()
		page := Page{InvocationID: f.identity.InvocationID, Snapshots: []*snapshot.Snapshot{s}}
		if _, err := f.store.ApplyPage(ctx, page, &Commit{Cursor: usn}); err != nil {
			t.Fatal(err)
		}
	}

	commit(100, snap(id, 100, map[string][]string{"cn": {"alice"}, "description": {"one"}}))
	commit(110, snap(id, 110, map[string][]string{"cn": {"alice"}, "description": {"two"}}))
	if n := f.count(t, "SELECT count(*) FROM PollGaps"); n != 0 {
		t.Fatalf("%d gaps recorded while polling normally, want 0", n)
	}

	// The poller was down for an hour.
	if _, err := f.pool.Exec(ctx, "UPDATE Domains SET last_success_at = now() - interval '1 hour'"); err != nil {
		t.Fatal(err)
	}
	commit(200, snap(id, 150, map[string][]string{"cn": {"alice"}, "description": {"three"}}))

	var from, to int64
	if err := f.pool.QueryRow(ctx, "SELECT usn_from, usn_to FROM PollGaps").Scan(&from, &to); err != nil {
		t.Fatalf("expected exactly one gap: %v", err)
	}
	if from != 111 || to != 200 {
		t.Errorf("gap covers USN %d-%d, want 111-200", from, to)
	}

	// Only the version recorded while catching up is marked.
	rows, err := sqlcgen.New(f.pool).GetObjectTimeline(ctx, sqlcgen.GetObjectTimelineParams{
		ObjectID: pgUUID(id), RowLimit: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("timeline has %d versions, want 3", len(rows))
	}
	for _, row := range rows {
		if want := row.UsnChanged == 150; row.GapStartedAt.Valid != want {
			t.Errorf("version at USN %d: marked as following a gap = %v, want %v", row.UsnChanged, row.GapStartedAt.Valid, want)
		}
	}
}

func TestPGStore_HeartbeatMarksSuccessOnlyWhenCaughtUp(t *testing.T) {
	f := newStoreFixture(t)
	ctx := context.Background()
	if _, err := f.store.ApplyPage(ctx, Page{}, &Commit{Cursor: 100}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, "UPDATE Domains SET last_success_at = NULL, last_poll_at = NULL"); err != nil {
		t.Fatal(err)
	}

	state := func() (polled, succeeded bool) {
		t.Helper()
		if err := f.pool.QueryRow(ctx,
			"SELECT last_poll_at IS NOT NULL, last_success_at IS NOT NULL FROM Domains").Scan(&polled, &succeeded); err != nil {
			t.Fatal(err)
		}
		return
	}

	// There is work to do: the domain controller was reached, nothing more.
	if err := f.store.Heartbeat(ctx, 150); err != nil {
		t.Fatal(err)
	}
	if polled, succeeded := state(); !polled || succeeded {
		t.Errorf("behind: polled=%v succeeded=%v, want true and false", polled, succeeded)
	}

	// Nothing new: the poller is caught up.
	if err := f.store.Heartbeat(ctx, 100); err != nil {
		t.Fatal(err)
	}
	if _, succeeded := state(); !succeeded {
		t.Error("an idle cycle should count as caught up")
	}

	// A lower USN than was already processed is not.
	if _, err := f.pool.Exec(ctx, "UPDATE Domains SET last_success_at = NULL"); err != nil {
		t.Fatal(err)
	}
	if err := f.store.Heartbeat(ctx, 90); err != nil {
		t.Fatal(err)
	}
	if _, succeeded := state(); succeeded {
		t.Error("a USN that went backwards should not count as caught up")
	}
}

func TestPGStore_Progress(t *testing.T) {
	f := newStoreFixture(t)
	ctx := context.Background()
	heartbeat := func(highest int64) {
		t.Helper()
		if err := f.store.Heartbeat(ctx, highest); err != nil {
			t.Fatal(err)
		}
	}
	set := func(polled, progress string) {
		t.Helper()
		if _, err := f.pool.Exec(ctx, "UPDATE Domains SET last_poll_at = now() - $1::interval, progress_at = now() - $2::interval",
			polled, progress); err != nil {
			t.Fatal(err)
		}
	}
	check := func(when string, want bool) {
		t.Helper()
		var recent bool
		if err := f.pool.QueryRow(ctx, "SELECT progress_at > now() - interval '1 minute' FROM Domains").Scan(&recent); err != nil {
			t.Fatal(err)
		}
		if recent != want {
			t.Errorf("%s: progress is recent = %v, want %v", when, recent, want)
		}
	}

	heartbeat(150)
	check("first contact", true)

	set("5 seconds", "10 minutes")
	heartbeat(150)
	check("reached again with nothing stored", false)

	if _, err := f.store.ApplyPage(ctx, Page{}, nil); err != nil {
		t.Fatal(err)
	}
	check("page stored", true)

	set("10 minutes", "10 minutes")
	heartbeat(150)
	check("first contact after a silence", true)

	if _, err := f.store.ApplyPage(ctx, Page{}, &Commit{Cursor: 150}); err != nil {
		t.Fatal(err)
	}
	set("5 seconds", "10 minutes")
	heartbeat(150)
	check("caught up", true)
}

func TestPGStore_PruneKeepsTheCurrentVersion(t *testing.T) {
	f := newStoreFixture(t)
	ctx := context.Background()
	changed, untouched := uuid.New(), uuid.New()

	old := time.Now().Add(-100 * 24 * time.Hour)
	aged := func(s *snapshot.Snapshot) *snapshot.Snapshot { s.ObservedAt = old; return s }

	f.apply(t, Page{Snapshots: []*snapshot.Snapshot{
		aged(snap(changed, 10, map[string][]string{"cn": {"alice"}, "description": {"one"}})),
		aged(snap(untouched, 11, map[string][]string{"cn": {"bob"}})),
	}})
	f.apply(t, Page{Snapshots: []*snapshot.Snapshot{
		aged(snap(changed, 12, map[string][]string{"cn": {"alice"}, "description": {"two"}})),
	}})
	f.apply(t, Page{Snapshots: []*snapshot.Snapshot{
		snap(changed, 13, map[string][]string{"cn": {"alice"}, "description": {"three"}}),
	}})

	pruned, err := f.store.Prune(ctx, time.Now().Add(-30*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if pruned.Versions != 2 {
		t.Errorf("pruned %d versions, want 2", pruned.Versions)
	}
	if n := f.count(t, "SELECT count(*) FROM ObjectVersions WHERE object_id = $1", changed); n != 1 {
		t.Errorf("changed object has %d versions left, want 1", n)
	}
	// Its only version is older than the cutoff but is its current state.
	if n := f.count(t, "SELECT count(*) FROM ObjectVersions WHERE object_id = $1", untouched); n != 1 {
		t.Errorf("untouched object has %d versions left, want 1", n)
	}
	if n := f.count(t, "SELECT count(*) FROM AttributeChanges"); n != 1 {
		t.Errorf("%d change rows left, want 1 (those of pruned versions go with them)", n)
	}
}

func TestPGStore_StoresNamingContext(t *testing.T) {
	f := newStoreFixture(t)
	id := uuid.New()
	s := snap(id, 10, map[string][]string{"cn": {"alice"}})
	s.NamingContext = "CN=Configuration,DC=example,DC=com"
	f.apply(t, Page{Snapshots: []*snapshot.Snapshot{s}})

	var nc string
	if err := f.pool.QueryRow(context.Background(),
		"SELECT naming_context FROM Objects WHERE object_id = $1", id).Scan(&nc); err != nil {
		t.Fatal(err)
	}
	if nc != s.NamingContext {
		t.Errorf("naming context = %q, want %q", nc, s.NamingContext)
	}
}

// objectRow reads what the Objects table says about an object.
func (f *storeFixture) objectRow(t *testing.T, id uuid.UUID) (dn, objectType string, deleted bool) {
	t.Helper()
	if err := f.pool.QueryRow(context.Background(),
		"SELECT distinguishedName, object_type, deleted_at IS NOT NULL FROM Objects WHERE object_id = $1", id,
	).Scan(&dn, &objectType, &deleted); err != nil {
		t.Fatal(err)
	}
	return
}

func TestPGStore_TombstoneIsRecordedAsDeletedThenRestored(t *testing.T) {
	f := newStoreFixture(t)
	id := uuid.New()
	live := snap(id, 10, map[string][]string{"cn": {"alice"}, "description": {"one"}})
	f.apply(t, Page{Snapshots: []*snapshot.Snapshot{live}})

	// The tombstone: renamed, moved to Deleted Objects, attributes stripped.
	tombstone := snap(id, 11, map[string][]string{"cn": {"alice\nDEL:" + id.String()}, "isDeleted": {"TRUE"}})
	tombstone.DN = `CN=alice\0ADEL:` + id.String() + ",CN=Deleted Objects,DC=example,DC=com"
	tombstone.ObjectType = "deletedObject"
	tombstone.IsDeleted = true
	f.apply(t, Page{Snapshots: []*snapshot.Snapshot{tombstone}})

	dn, objectType, deleted := f.objectRow(t, id)
	if !deleted {
		t.Error("object is not marked deleted")
	}
	if dn != live.DN || objectType != "user" {
		t.Errorf("a deleted object should keep its name and type, got %q (%s)", dn, objectType)
	}

	// A later change to the tombstone is not a second deletion.
	tombstone2 := snap(id, 12, map[string][]string{"cn": {"alice\nDEL:" + id.String()}, "isDeleted": {"TRUE"}, "description": {"x"}})
	tombstone2.DN, tombstone2.ObjectType, tombstone2.IsDeleted = tombstone.DN, "deletedObject", true
	f.apply(t, Page{Snapshots: []*snapshot.Snapshot{tombstone2}})
	if _, _, deleted := f.objectRow(t, id); !deleted {
		t.Error("object should still be deleted")
	}

	restored := snap(id, 13, map[string][]string{"cn": {"alice"}, "description": {"one"}})
	restored.DN = "CN=alice,OU=Restored,DC=example,DC=com"
	f.apply(t, Page{Snapshots: []*snapshot.Snapshot{restored}})

	if got := f.changeTypes(t, id); !slices.Equal(got, []string{"created", "deleted", "modified", "restored"}) {
		t.Errorf("change types %v, want [created deleted modified restored]", got)
	}
	dn, objectType, deleted = f.objectRow(t, id)
	if deleted || dn != restored.DN || objectType != "user" {
		t.Errorf("after restore: dn=%q type=%s deleted=%v", dn, objectType, deleted)
	}
}

func TestPGStore_ObjectFirstSeenAsTombstoneIsDeleted(t *testing.T) {
	f := newStoreFixture(t)
	id := uuid.New()
	tombstone := snap(id, 10, map[string][]string{"cn": {"old"}, "isDeleted": {"TRUE"}})
	tombstone.IsDeleted = true
	f.apply(t, Page{Baseline: true, Snapshots: []*snapshot.Snapshot{tombstone}})

	if _, _, deleted := f.objectRow(t, id); !deleted {
		t.Error("an object first seen as a tombstone should be marked deleted")
	}
	if got := f.changeTypes(t, id); !slices.Equal(got, []string{"baseline"}) {
		t.Errorf("change types %v, want [baseline]", got)
	}
}

func TestPGStore_MarkMissingDeleted(t *testing.T) {
	f := newStoreFixture(t)
	ctx := context.Background()
	const domainNC, configNC = "DC=example,DC=com", "CN=Configuration,DC=example,DC=com"

	add := func(name, nc string, usn int64) uuid.UUID {
		id := uuid.New()
		s := snap(id, usn, map[string][]string{"cn": {name}})
		s.NamingContext = nc
		f.apply(t, Page{Snapshots: []*snapshot.Snapshot{s}})
		return id
	}
	kept := add("kept", domainNC, 10)
	gone := add("gone", domainNC, 11)
	config := add("site", configNC, 12)
	startedAt := time.Now().Add(time.Second)

	// A partition that lists nothing is not trusted: nothing in it is marked.
	result, err := f.store.MarkMissingDeleted(ctx, map[string]Present{domainNC: {GUIDs: []uuid.UUID{kept}}, configNC: {}}, startedAt)
	if err != nil {
		t.Fatal(err)
	}
	if result.Deleted != 1 || result.Restored != 0 {
		t.Fatalf("result = %+v, want one object deleted", result)
	}
	if _, _, deleted := f.objectRow(t, gone); !deleted {
		t.Error("the missing object is not marked deleted")
	}
	if _, _, deleted := f.objectRow(t, kept); deleted {
		t.Error("an object that is present was marked deleted")
	}
	if _, _, deleted := f.objectRow(t, config); deleted {
		t.Error("an object in a partition that listed nothing was marked deleted")
	}
	if got := f.changeTypes(t, gone); !slices.Equal(got, []string{"created", "deleted"}) {
		t.Errorf("change types %v, want [created deleted]", got)
	}
	// The deleted version repeats the last known state.
	if n := f.count(t, `SELECT count(DISTINCT attributes_snapshot::text) FROM ObjectVersions WHERE object_id = $1`, gone); n != 1 {
		t.Errorf("the deleted version should repeat the last snapshot")
	}

	// Running it again changes nothing.
	result, err = f.store.MarkMissingDeleted(ctx, map[string]Present{domainNC: {GUIDs: []uuid.UUID{kept}}}, time.Now().Add(time.Second))
	if err != nil || result != (SweepResult{}) {
		t.Errorf("second run: result=%+v err=%v, want nothing", result, err)
	}

	// The object turns up again.
	result, err = f.store.MarkMissingDeleted(ctx, map[string]Present{domainNC: {GUIDs: []uuid.UUID{kept, gone}}}, time.Now().Add(time.Second))
	if err != nil || result.Restored != 1 || result.Deleted != 0 {
		t.Errorf("reappearance: result=%+v err=%v, want one restored", result, err)
	}
	if got := f.changeTypes(t, gone); !slices.Equal(got, []string{"created", "deleted", "restored"}) {
		t.Errorf("change types %v, want [created deleted restored]", got)
	}
}

func TestPGStore_MarkMissingDeletedIgnoresObjectsAddedDuringTheListing(t *testing.T) {
	f := newStoreFixture(t)
	startedAt := time.Now().Add(-time.Minute) // the listing began a minute ago

	// Created after the listing began, so it is not in the list.
	id := uuid.New()
	f.apply(t, Page{Snapshots: []*snapshot.Snapshot{snap(id, 10, map[string][]string{"cn": {"new"}})}})

	result, err := f.store.MarkMissingDeleted(context.Background(),
		map[string]Present{"": {GUIDs: []uuid.UUID{uuid.New()}}}, startedAt)
	if err != nil {
		t.Fatal(err)
	}
	if result.Deleted != 0 {
		t.Error("an object created during the listing was marked deleted")
	}
}

func TestPGStore_SweptObjectSeenLiveAgainIsRestored(t *testing.T) {
	f := newStoreFixture(t)
	id := uuid.New()
	attrs := map[string][]string{"cn": {"alice"}}
	f.apply(t, Page{Snapshots: []*snapshot.Snapshot{snap(id, 10, attrs)}})

	if _, err := f.store.MarkMissingDeleted(context.Background(),
		map[string]Present{"": {GUIDs: []uuid.UUID{uuid.New()}}}, time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	// The poll sees it again, with a new USN but no attribute differences.
	f.apply(t, Page{Snapshots: []*snapshot.Snapshot{snap(id, 20, attrs)}})

	if got := f.changeTypes(t, id); !slices.Equal(got, []string{"created", "deleted", "restored"}) {
		t.Errorf("change types %v, want [created deleted restored]", got)
	}
	if _, _, deleted := f.objectRow(t, id); deleted {
		t.Error("object should be live again")
	}
}

// Some objects, such as CN=NTDS Quotas, can be listed but not read: they are
// there, but their GUID is not known.
func TestPGStore_MarkMissingDeletedKeepsObjectsFoundOnlyByName(t *testing.T) {
	f := newStoreFixture(t)
	id := uuid.New()
	s := snap(id, 10, map[string][]string{"cn": {"NTDS Quotas"}})
	f.apply(t, Page{Snapshots: []*snapshot.Snapshot{s}})

	result, err := f.store.MarkMissingDeleted(context.Background(), map[string]Present{
		"": {GUIDs: []uuid.UUID{uuid.New()}, UnreadableDNs: []string{"cn=ntds quotas,dc=example,dc=com"}},
	}, time.Now().Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if result.Deleted != 0 {
		t.Error("an object that was listed, though without a GUID, was marked deleted")
	}
}
