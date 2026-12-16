package poller

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"f0oster/adspy/snapshot"

	"github.com/google/uuid"
)

// fakeSource is an in-memory directory. objects maps an object name to its
// current uSNChanged, like a domain controller: an object changed twice only
// shows its latest USN.
type fakeSource struct {
	identity Identity
	highest  int64
	objects  map[string]int64
	pageSize int

	// contexts are the naming contexts polled. An object is in the one
	// before the slash in its name, or in the first if there is no slash.
	contexts []string

	// beforePage runs before each page is delivered, to change the
	// directory or fail part-way through a search.
	beforePage func(page int) error

	searches [][2]int64
}

func (f *fakeSource) Identity(context.Context) (Identity, error) { return f.identity, nil }

func (f *fakeSource) HighestCommittedUSN(context.Context) (int64, error) { return f.highest, nil }

func (f *fakeSource) set(name string) {
	f.highest++
	f.objects[name] = f.highest
}

func (f *fakeSource) PolledContexts() []string { return f.contexts }

func (f *fakeSource) contextOf(name string) string {
	if nc, _, ok := strings.Cut(name, "/"); ok {
		return nc
	}
	return f.contexts[0]
}

func (f *fakeSource) Changes(_ context.Context, nc string, from, to int64, handle func(Page) error) error {
	f.searches = append(f.searches, [2]int64{from, to})

	var names []string
	for name, usn := range f.objects {
		if f.contextOf(name) == nc && usn >= from && usn <= to {
			names = append(names, name)
		}
	}
	// Deliver in USN order so tests are deterministic.
	for i := range names {
		for j := i + 1; j < len(names); j++ {
			if f.objects[names[j]] < f.objects[names[i]] {
				names[i], names[j] = names[j], names[i]
			}
		}
	}

	size := f.pageSize
	if size == 0 {
		size = 2
	}
	for page := 0; page*size < len(names); page++ {
		if f.beforePage != nil {
			if err := f.beforePage(page); err != nil {
				return err
			}
		}
		var p Page
		for _, name := range names[page*size : min((page+1)*size, len(names))] {
			// Read the USN at delivery time, as a paged search would.
			usn := f.objects[name]
			if usn < from || usn > to {
				continue
			}
			p.Snapshots = append(p.Snapshots, &snapshot.Snapshot{DN: name, USNChanged: usn})
		}
		if err := handle(p); err != nil {
			return err
		}
	}
	return nil
}

// fakeStore records what was applied. Pages only become visible when their
// ApplyPage call succeeds, like a committed transaction.
type fakeStore struct {
	state  SyncState
	resets []Identity
	// applied maps object name to the USN last stored for it.
	applied map[string]int64
	// baseline holds the objects last delivered as part of a full read.
	baseline map[string]bool
	commits  []int64
	pages    int

	failOnPage int // 1-based ApplyPage call to fail, 0 for none
}

func (s *fakeStore) SyncState(context.Context) (SyncState, error) { return s.state, nil }

func (s *fakeStore) ResetSync(_ context.Context, identity Identity) error {
	s.resets = append(s.resets, identity)
	s.state = SyncState{Identity: identity}
	return nil
}

func (s *fakeStore) Heartbeat(context.Context, int64) error { return nil }

func (s *fakeStore) ApplyPage(_ context.Context, page Page, commit *Commit) (int, error) {
	s.pages++
	if s.failOnPage == s.pages {
		return 0, errors.New("database unavailable")
	}
	for _, snap := range page.Snapshots {
		s.applied[snap.DN] = snap.USNChanged
		s.baseline[snap.DN] = page.Baseline
	}
	if commit != nil {
		s.state.Cursor = commit.Cursor
		s.state.NamingContexts = commit.NamingContexts
		s.commits = append(s.commits, commit.Cursor)
	}
	return 0, nil
}

func newFakes() (*fakeSource, *fakeStore, *Poller) {
	identity := Identity{DCFQDN: "dc01.example.com", InvocationID: uuid.New()}
	source := &fakeSource{identity: identity, objects: map[string]int64{}, contexts: []string{"domain"}}
	store := &fakeStore{state: SyncState{Identity: identity}, applied: map[string]int64{}, baseline: map[string]bool{}}
	return source, store, &Poller{Source: source, Store: store}
}

func mustCycle(t *testing.T, p *Poller) {
	t.Helper()
	if err := p.Cycle(context.Background()); err != nil {
		t.Fatalf("cycle failed: %v", err)
	}
}

func TestCycle_FullSyncThenIncremental(t *testing.T) {
	source, store, p := newFakes()
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		source.set(name)
	}

	mustCycle(t, p)
	if !reflect.DeepEqual(store.applied, source.objects) {
		t.Fatalf("after full sync: stored %v, directory has %v", store.applied, source.objects)
	}
	if !reflect.DeepEqual(store.commits, []int64{5}) {
		t.Fatalf("cursor commits = %v, want [5]", store.commits)
	}

	source.set("b")
	mustCycle(t, p)
	if !reflect.DeepEqual(source.searches, [][2]int64{{1, 5}, {6, 6}}) {
		t.Errorf("searches = %v, want [[1 5] [6 6]]", source.searches)
	}
	if store.applied["b"] != 6 {
		t.Errorf("b stored at USN %d, want 6", store.applied["b"])
	}
}

func TestCycle_IdleDoesNotSearch(t *testing.T) {
	source, store, p := newFakes()
	source.set("a")
	mustCycle(t, p)
	mustCycle(t, p)
	mustCycle(t, p)

	if len(source.searches) != 1 {
		t.Errorf("ran %d searches, want 1", len(source.searches))
	}
	if len(store.commits) != 1 {
		t.Errorf("committed the cursor %d times, want 1", len(store.commits))
	}
}

// A change committed while a search is running must not be skipped. This is
// the race the old loop had: it read highestCommittedUSN after searching.
func TestCycle_ChangeDuringSearchIsPickedUpNextCycle(t *testing.T) {
	source, store, p := newFakes()
	for _, name := range []string{"a", "b", "c", "d"} {
		source.set(name)
	}
	source.beforePage = func(page int) error {
		if page == 1 {
			source.set("late") // new object, committed mid-search
			source.set("a")    // already delivered, changed again
		}
		return nil
	}

	mustCycle(t, p)
	if _, ok := store.applied["late"]; ok {
		t.Fatalf("an object outside the search bounds was stored")
	}
	if store.state.Cursor != 4 {
		t.Fatalf("cursor = %d, want 4 (the value read before the search)", store.state.Cursor)
	}

	source.beforePage = nil
	mustCycle(t, p)
	if !reflect.DeepEqual(store.applied, source.objects) {
		t.Errorf("stored %v, directory has %v", store.applied, source.objects)
	}
}

// An object that changes again before its page is fetched moves out of the
// search bounds. It must still arrive, in the next cycle.
func TestCycle_ObjectChangedBeforeItsPageIsNotLost(t *testing.T) {
	source, store, p := newFakes()
	for _, name := range []string{"a", "b", "c", "d"} {
		source.set(name)
	}
	source.beforePage = func(page int) error {
		if page == 1 {
			source.set("d") // on the page about to be fetched
		}
		return nil
	}

	mustCycle(t, p)
	source.beforePage = nil
	mustCycle(t, p)

	if !reflect.DeepEqual(store.applied, source.objects) {
		t.Errorf("stored %v, directory has %v", store.applied, source.objects)
	}
}

func TestCycle_StoreFailureDoesNotMoveCursor(t *testing.T) {
	source, store, p := newFakes()
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		source.set(name)
	}
	store.failOnPage = 2

	if err := p.Cycle(context.Background()); err == nil {
		t.Fatal("expected the cycle to fail")
	}
	if store.state.Cursor != 0 || len(store.commits) != 0 {
		t.Fatalf("cursor moved to %d after a failed cycle", store.state.Cursor)
	}

	store.failOnPage = 0
	mustCycle(t, p)
	if !reflect.DeepEqual(source.searches, [][2]int64{{1, 5}, {1, 5}}) {
		t.Errorf("searches = %v, want the same range twice", source.searches)
	}
	if !reflect.DeepEqual(store.applied, source.objects) {
		t.Errorf("stored %v, directory has %v", store.applied, source.objects)
	}
}

func TestCycle_SourceFailureDoesNotMoveCursor(t *testing.T) {
	source, store, p := newFakes()
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		source.set(name)
	}
	source.beforePage = func(page int) error {
		if page == 2 {
			return errors.New("connection lost")
		}
		return nil
	}

	if err := p.Cycle(context.Background()); err == nil {
		t.Fatal("expected the cycle to fail")
	}
	if len(store.commits) != 0 {
		t.Fatalf("cursor was committed after a failed search")
	}

	source.beforePage = nil
	mustCycle(t, p)
	if !reflect.DeepEqual(store.applied, source.objects) {
		t.Errorf("stored %v, directory has %v", store.applied, source.objects)
	}
}

func TestCycle_CursorIsCommittedWithLastPageOnly(t *testing.T) {
	source, store, p := newFakes()
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		source.set(name)
	}

	mustCycle(t, p)
	if store.pages != 3 {
		t.Errorf("applied %d pages, want 3", store.pages)
	}
	if !reflect.DeepEqual(store.commits, []int64{5}) {
		t.Errorf("cursor commits = %v, want exactly one, with the last page", store.commits)
	}
}

func TestCycle_ResumesFromStoredCursor(t *testing.T) {
	source, store, p := newFakes()
	for _, name := range []string{"a", "b", "c"} {
		source.set(name)
	}
	store.state.Cursor = 2
	store.state.NamingContexts = []string{"domain"}

	mustCycle(t, p)
	if !reflect.DeepEqual(source.searches, [][2]int64{{3, 3}}) {
		t.Errorf("searches = %v, want [[3 3]]", source.searches)
	}
}

func TestCycle_IdentityChangeForcesFullSync(t *testing.T) {
	for name, change := range map[string]func(*Identity){
		"different domain controller": func(i *Identity) { i.DCFQDN = "dc02.example.com" },
		"restored from backup":        func(i *Identity) { i.InvocationID = uuid.New() },
	} {
		t.Run(name, func(t *testing.T) {
			source, store, p := newFakes()
			for _, name := range []string{"a", "b", "c"} {
				source.set(name)
			}
			mustCycle(t, p)

			change(&source.identity)
			mustCycle(t, p)

			if len(store.resets) != 1 || !store.resets[0].Matches(source.identity) {
				t.Fatalf("resets = %v, want one reset to the new identity", store.resets)
			}
			if got := source.searches[len(source.searches)-1]; got != [2]int64{1, 3} {
				t.Errorf("search after identity change = %v, want a full sync [1 3]", got)
			}
		})
	}
}

// restart returns a new Poller on the same store, as after a change to the
// configuration.
func restart(source *fakeSource, store *fakeStore, contexts ...string) *Poller {
	source.contexts = contexts
	source.searches = nil
	return &Poller{Source: source, Store: store}
}

func TestCycle_AddedNamingContextIsReadInFull(t *testing.T) {
	source, store, p := newFakes()
	source.set("a")
	source.set("dns/old")
	mustCycle(t, p)
	if _, ok := store.applied["dns/old"]; ok {
		t.Fatal("an object outside the polled naming contexts was stored")
	}

	// Nothing has changed in the directory, but there is a partition to read.
	p = restart(source, store, "domain", "dns")
	mustCycle(t, p)
	if !reflect.DeepEqual(source.searches, [][2]int64{{1, 2}}) {
		t.Errorf("searches = %v, want only the added partition, from the start", source.searches)
	}
	if !store.baseline["dns/old"] {
		t.Error("an object that already existed in the added partition was not recorded as such")
	}

	source.set("dns/new")
	mustCycle(t, p)
	if store.applied["dns/new"] != 3 || store.baseline["dns/new"] {
		t.Error("an object created after the full read was not recorded as a creation")
	}
}

func TestCycle_AddedNamingContextDoesNotAffectTheOthers(t *testing.T) {
	source, store, p := newFakes()
	source.set("a")
	source.set("dns/old")
	mustCycle(t, p)

	source.set("created while stopped")
	p = restart(source, store, "domain", "dns")
	mustCycle(t, p)
	if !reflect.DeepEqual(source.searches, [][2]int64{{3, 3}, {1, 3}}) {
		t.Errorf("searches = %v, want [[3 3] [1 3]]", source.searches)
	}
	if store.baseline["created while stopped"] {
		t.Error("a creation in a partition already followed was recorded as existing state")
	}
}

func TestCycle_InterruptedReadOfAddedNamingContextIsRepeated(t *testing.T) {
	source, store, p := newFakes()
	source.set("a")
	for _, name := range []string{"dns/a", "dns/b", "dns/c"} {
		source.set(name)
	}
	mustCycle(t, p)

	p = restart(source, store, "domain", "dns")
	store.failOnPage = store.pages + 2
	if err := p.Cycle(context.Background()); err == nil {
		t.Fatal("expected the cycle to fail")
	}

	// Also when the poller is restarted in between.
	p = restart(source, store, "domain", "dns")
	mustCycle(t, p)
	if !reflect.DeepEqual(source.searches, [][2]int64{{1, 4}}) {
		t.Errorf("searches = %v, want the full read again", source.searches)
	}
	if !reflect.DeepEqual(store.applied, source.objects) {
		t.Errorf("stored %v, directory has %v", store.applied, source.objects)
	}
}

func TestCycle_NamingContextAddedBackIsReadInFull(t *testing.T) {
	source, store, p := newFakes()
	source.contexts = []string{"domain", "dns"}
	source.set("a")
	source.set("dns/a")
	mustCycle(t, p)

	p = restart(source, store, "domain")
	source.set("dns/missed")
	mustCycle(t, p)

	p = restart(source, store, "domain", "dns")
	mustCycle(t, p)
	if !store.baseline["dns/missed"] {
		t.Error("an object created while its partition was not polled was missed or recorded as a creation")
	}
}

func TestIdentity_MatchesIgnoresHostnameCase(t *testing.T) {
	id := uuid.New()
	a := Identity{DCFQDN: "DC01.Example.com", InvocationID: id}
	b := Identity{DCFQDN: "dc01.example.com", InvocationID: id}
	if !a.Matches(b) {
		t.Error("identities differing only in hostname case should match")
	}
}

func TestSweepIfDue(t *testing.T) {
	runs := 0
	var fail error
	p := &Poller{
		SweepInterval: time.Hour,
		Sweep: func(context.Context) error {
			runs++
			return fail
		},
	}
	ctx := context.Background()

	p.sweepIfDue(ctx)
	p.sweepIfDue(ctx)
	if runs != 1 {
		t.Fatalf("sweep ran %d times, want once per interval", runs)
	}

	// A failed sweep is not retried with the very next cycle, but well
	// before a whole interval has passed.
	p.nextSweep = time.Time{}
	fail = errors.New("connection lost")
	p.sweepIfDue(ctx)
	p.sweepIfDue(ctx)
	if runs != 2 {
		t.Fatalf("sweep ran %d times, want 2: a failure must not be retried at once", runs)
	}
	if wait := time.Until(p.nextSweep); wait <= 0 || wait > sweepRetryDelay {
		t.Errorf("retry is due in %s, want within %s", wait, sweepRetryDelay)
	}

	fail = nil
	p.nextSweep = time.Now().Add(-time.Second)
	p.sweepIfDue(ctx)
	if runs != 3 {
		t.Fatalf("sweep ran %d times, want 3: it runs again once the retry is due", runs)
	}

	// Turned off.
	p.SweepInterval = 0
	p.nextSweep = time.Time{}
	p.sweepIfDue(ctx)
	if runs != 3 {
		t.Error("sweep ran although the interval is zero")
	}
}
