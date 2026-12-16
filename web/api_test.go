package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"testing"
	"time"

	"f0oster/adspy/activedirectory/schema"
	"f0oster/adspy/database"
	"f0oster/adspy/database/dbtest"
	"f0oster/adspy/internal/poller"
	"f0oster/adspy/snapshot"
	"f0oster/adspy/versioning"
	"f0oster/adspy/web/api"

	"github.com/f0oster/gontsd"
	"github.com/google/uuid"
)

// apiFixture is a web server on a throwaway database, with a store to put
// data in the way the poller does.
type apiFixture struct {
	t      *testing.T
	server *Server
	store  *poller.PGStore
}

func newAPIFixture(t *testing.T) *apiFixture {
	t.Helper()
	pool, dsn := dbtest.NewWithDSN(t)
	ctx := context.Background()

	registry := schema.NewSchemaRegistry()
	for name, single := range map[string]bool{
		"cn": true, "description": true, "userAccountControl": true, "member": false,
	} {
		registry.RegisterAttributeSchema(&schema.AttributeSchema{
			ObjectGUID:              uuid.New(),
			AttributeName:           name,
			AttributeLDAPName:       name,
			AttributeIsSingleValued: single,
		})
	}

	domainID := uuid.New()
	store := &poller.PGStore{
		Pool:       pool,
		Versioning: versioning.NewService(domainID, registry),
		DomainID:   domainID,
		DomainName: "DC=example,DC=com",
	}
	if err := store.EnsureDomain(ctx, poller.Identity{DCFQDN: "dc01.example.com", InvocationID: uuid.New()}); err != nil {
		t.Fatal(err)
	}
	if err := store.PersistSchemas(ctx, registry.GetAllSchemas()); err != nil {
		t.Fatal(err)
	}

	db := database.NewDatabase(dsn, "")
	if err := db.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)

	server := &Server{
		db:         db,
		mux:        http.NewServeMux(),
		resolver:   gontsd.NewResolver(),
		staleAfter: 2 * time.Minute,
	}
	server.registerRoutes()
	return &apiFixture{t: t, server: server, store: store}
}

func (f *apiFixture) apply(baseline bool, snapshots ...*snapshot.Snapshot) {
	f.t.Helper()
	page := poller.Page{Baseline: baseline, Snapshots: snapshots}
	if failed, err := f.store.ApplyPage(context.Background(), page, nil); err != nil || failed != 0 {
		f.t.Fatalf("ApplyPage: failed=%d err=%v", failed, err)
	}
}

// get requests path and decodes the JSON body into out. It returns the status.
func (f *apiFixture) get(path string, out any) int {
	f.t.Helper()
	rec := httptest.NewRecorder()
	f.server.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	if out != nil && rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			f.t.Fatalf("GET %s: decoding %s: %v", path, rec.Body.String(), err)
		}
	}
	return rec.Code
}

func object(id uuid.UUID, dn string, usn int64, attrs map[string][]string) *snapshot.Snapshot {
	return &snapshot.Snapshot{
		ObjectGUID:    id,
		ObjectType:    "CN=Person,CN=Schema,CN=Configuration,DC=example,DC=com",
		DN:            dn,
		NamingContext: "DC=example,DC=com",
		USNChanged:    usn,
		Attributes:    attrs,
		ObservedAt:    time.Now().UTC(),
	}
}

func TestAPI_TimelineChangesAndVersion(t *testing.T) {
	f := newAPIFixture(t)
	alice := uuid.New()
	dn := "CN=alice,DC=example,DC=com"

	f.apply(true, object(alice, dn, 10, map[string][]string{
		"cn": {"alice"}, "userAccountControl": {"512"}, "member": {"a", "b"}}))
	f.apply(false, object(alice, dn, 11, map[string][]string{
		"cn": {"alice"}, "userAccountControl": {"514"}, "member": {"b", "c"}}))

	var timeline api.Timeline
	if code := f.get("/api/objects/"+alice.String()+"/timeline", &timeline); code != http.StatusOK {
		t.Fatalf("timeline: status %d", code)
	}
	if timeline.Total != 2 || len(timeline.Versions) != 2 {
		t.Fatalf("timeline has %d of %d versions, want 2 of 2", len(timeline.Versions), timeline.Total)
	}
	newest, oldest := timeline.Versions[0], timeline.Versions[1]
	if len(newest.Attributes) != 2 || newest.Attributes[0] != "member" || newest.Attributes[1] != "userAccountControl" {
		t.Errorf("newest version names changed attributes %v, want [member userAccountControl]", newest.Attributes)
	}
	if oldest.Attributes == nil || len(oldest.Attributes) != 0 {
		t.Errorf("baseline version names changed attributes %v, want an empty list", oldest.Attributes)
	}
	if newest.ChangeType != "modified" || oldest.ChangeType != "baseline" {
		t.Errorf("change types are %q then %q, want modified then baseline", newest.ChangeType, oldest.ChangeType)
	}

	// Paging.
	var page api.Timeline
	f.get("/api/objects/"+alice.String()+"/timeline?limit=1&offset=1", &page)
	if len(page.Versions) != 1 || page.Versions[0].VersionID != oldest.VersionID || page.Total != 2 {
		t.Errorf("second page of one: %+v", page)
	}

	var changes []api.AttributeChange
	if code := f.get("/api/versions/"+strconv.FormatInt(newest.VersionID, 10)+"/changes", &changes); code != http.StatusOK {
		t.Fatalf("changes: status %d", code)
	}
	byName := map[string]api.AttributeChange{}
	for _, c := range changes {
		byName[c.Attribute] = c
	}
	if len(changes) != 2 {
		t.Fatalf("got %d changes, want member and userAccountControl: %+v", len(changes), changes)
	}
	member := byName["member"]
	if member.IsSingleValued || len(member.Added) != 1 || member.Added[0] != "c" || len(member.Removed) != 1 || member.Removed[0] != "a" {
		t.Errorf("member change: %+v", member)
	}
	uac := byName["userAccountControl"]
	if !uac.IsSingleValued || uac.OldValue[0] != "512" || uac.NewValue[0] != "514" {
		t.Errorf("userAccountControl change: %+v", uac)
	}
	if len(uac.NewDecoded) != 1 || uac.NewDecoded[0] != "ACCOUNTDISABLE | NORMAL_ACCOUNT" {
		t.Errorf("userAccountControl is not decoded: %+v", uac.NewDecoded)
	}

	var detail api.VersionDetail
	if code := f.get("/api/versions/"+strconv.FormatInt(oldest.VersionID, 10), &detail); code != http.StatusOK {
		t.Fatalf("version: status %d", code)
	}
	if detail.Object.DN != dn || detail.Version.ChangeType != "baseline" {
		t.Errorf("version detail: %+v", detail)
	}
	if detail.PreviousVersionID != 0 || detail.NextVersionID != newest.VersionID {
		t.Errorf("neighbours are %d and %d, want none and %d", detail.PreviousVersionID, detail.NextVersionID, newest.VersionID)
	}
	if len(detail.Attributes) != 3 || detail.Attributes[0].Name != "cn" {
		t.Fatalf("snapshot attributes: %+v", detail.Attributes)
	}
	for _, attr := range detail.Attributes {
		switch attr.Name {
		case "member":
			if attr.IsSingleValued || len(attr.Values) != 2 {
				t.Errorf("member in snapshot: %+v", attr)
			}
		case "userAccountControl":
			if len(attr.Decoded) != 1 || attr.Decoded[0] != "NORMAL_ACCOUNT" {
				t.Errorf("userAccountControl in snapshot: %+v", attr)
			}
		}
	}

	if code := f.get("/api/versions/999999", nil); code != http.StatusNotFound {
		t.Errorf("unknown version: status %d, want 404", code)
	}
	if code := f.get("/api/versions/abc", nil); code != http.StatusBadRequest {
		t.Errorf("malformed version ID: status %d, want 400", code)
	}
}

func TestAPI_ChangeFeed(t *testing.T) {
	f := newAPIFixture(t)
	alice, staff := uuid.New(), uuid.New()

	f.apply(true, object(alice, "CN=alice,DC=example,DC=com", 10, map[string][]string{"cn": {"alice"}, "description": {"one"}}))
	group := object(staff, "CN=staff,DC=example,DC=com", 20, map[string][]string{"cn": {"staff"}, "member": {"a"}})
	group.ObjectType = "CN=Group,CN=Schema,CN=Configuration,DC=example,DC=com"
	f.apply(false, group)
	f.apply(false, object(alice, "CN=alice,DC=example,DC=com", 30, map[string][]string{"cn": {"alice"}, "description": {"two"}}))
	moved := object(alice, "CN=alice,OU=Staff,DC=example,DC=com", 40, map[string][]string{"cn": {"alice"}, "description": {"three"}})
	f.apply(false, moved)

	types := func(feed api.Feed) []string {
		var got []string
		for _, item := range feed.Items {
			got = append(got, item.ChangeType)
		}
		return got
	}
	check := func(query string, want ...string) api.Feed {
		t.Helper()
		var feed api.Feed
		if code := f.get("/api/changes"+query, &feed); code != http.StatusOK {
			t.Fatalf("GET /api/changes%s: status %d", query, code)
		}
		got := types(feed)
		if len(got) != len(want) {
			t.Fatalf("/api/changes%s: change types %v, want %v", query, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("/api/changes%s: change types %v, want %v", query, got, want)
			}
		}
		return feed
	}

	// Newest first, and the baseline is left out unless asked for.
	feed := check("", "moved", "modified", "created")
	if feed.Items[0].DN != moved.DN || len(feed.Items[0].Attributes) != 1 || feed.Items[0].Attributes[0] != "description" {
		t.Errorf("newest item: %+v", feed.Items[0])
	}
	if feed.HasMore {
		t.Error("has_more should be false when everything fits")
	}
	check("?change_type=baseline", "baseline")
	check("?change_type=moved", "moved")
	check("?attribute=DESCRIPTION", "moved", "modified")
	check("?attribute=member")
	// Matches the object's current DN: alice, now in OU=Staff, and the staff group.
	check("?search=STAFF", "moved", "modified", "created")
	check("?search=cn%3Dstaff", "created")
	check("?search=nobody")
	check("?type="+url.QueryEscape(group.ObjectType), "created")
	check("?since=" + url.QueryEscape(time.Now().Add(time.Hour).Format(time.RFC3339)))
	check("?until="+url.QueryEscape(time.Now().Add(time.Hour).Format(time.RFC3339)), "moved", "modified", "created")

	paged := check("?limit=2", "moved", "modified")
	if !paged.HasMore {
		t.Error("has_more should be true when there is another page")
	}
	check("?limit=2&offset=2", "created")

	// Continuing from a change is not affected by what was recorded after it.
	newest, middle := feed.Items[0].VersionID, feed.Items[1].VersionID
	check(fmt.Sprintf("?before=%d", newest), "modified", "created")
	check(fmt.Sprintf("?before=%d", middle), "created")
	if page := check(fmt.Sprintf("?limit=1&before=%d", newest), "modified"); !page.HasMore {
		t.Error("has_more should be true when an older change was left out")
	}
	if code := f.get("/api/changes?before=first", nil); code != http.StatusBadRequest {
		t.Errorf("malformed version ID: status %d, want 400", code)
	}

	if code := f.get("/api/changes?change_type=exploded", nil); code != http.StatusBadRequest {
		t.Errorf("unknown change type: status %d, want 400", code)
	}
	if code := f.get("/api/changes?since=yesterday", nil); code != http.StatusBadRequest {
		t.Errorf("malformed time: status %d, want 400", code)
	}

	var attributes []string
	f.get("/api/changed-attributes", &attributes)
	if len(attributes) != 1 || attributes[0] != "description" {
		t.Errorf("changed attributes = %v, want [description]", attributes)
	}
}

func TestAPI_ObjectLookup(t *testing.T) {
	f := newAPIFixture(t)
	alice := uuid.New()
	f.apply(true, object(alice, "CN=alice,OU=Staff,DC=example,DC=com", 10, map[string][]string{"cn": {"alice"}}))

	var byDN api.ADObject
	if code := f.get("/api/objects/by-dn?dn="+url.QueryEscape("cn=ALICE,ou=staff,dc=example,dc=com"), &byDN); code != http.StatusOK {
		t.Fatalf("by-dn: status %d", code)
	}
	if byDN.ID != alice.String() || byDN.NamingContext != "DC=example,DC=com" {
		t.Errorf("by-dn returned %+v", byDN)
	}
	if code := f.get("/api/objects/by-dn?dn="+url.QueryEscape("CN=nobody,DC=example,DC=com"), nil); code != http.StatusNotFound {
		t.Errorf("unknown DN: status %d, want 404", code)
	}
	if code := f.get("/api/objects/by-dn", nil); code != http.StatusBadRequest {
		t.Errorf("missing dn: status %d, want 400", code)
	}

	var list api.ObjectList
	f.get("/api/objects?search=staff", &list)
	if list.Total != 1 || len(list.Objects) != 1 || list.Objects[0].ID != alice.String() {
		t.Errorf("substring search: %+v", list)
	}

	config := object(uuid.New(), "CN=Sites,CN=Configuration,DC=example,DC=com", 20, map[string][]string{"cn": {"Sites"}})
	config.NamingContext = "CN=Configuration,DC=example,DC=com"
	f.apply(true, config)

	var contexts []api.NamingContext
	f.get("/api/naming-contexts", &contexts)
	if len(contexts) != 2 || contexts[0].Objects != 1 || contexts[1].Objects != 1 {
		t.Errorf("naming contexts: %+v", contexts)
	}
	f.get("/api/objects?naming_context="+url.QueryEscape(config.NamingContext), &list)
	if list.Total != 1 || list.Objects[0].DN != config.DN {
		t.Errorf("filter by naming context: %+v", list)
	}
	f.get("/api/objects", &list)
	if list.Total != 2 {
		t.Errorf("without a filter: %d objects, want 2", list.Total)
	}

	if code := f.get("/api/objects/"+uuid.New().String(), nil); code != http.StatusNotFound {
		t.Errorf("unknown object: status %d, want 404", code)
	}
}

func TestAPI_Health(t *testing.T) {
	f := newAPIFixture(t)
	ctx := context.Background()

	if code := f.get("/healthz", nil); code != http.StatusOK {
		t.Errorf("/healthz: status %d", code)
	}

	var health api.Health
	f.get("/api/health", &health)
	if health.Status != "unknown" {
		t.Errorf("before the first poll: status %q, want unknown", health.Status)
	}

	if err := f.store.Heartbeat(ctx, 150); err != nil {
		t.Fatal(err)
	}
	f.get("/api/health", &health)
	if health.Status != "syncing" || !health.FirstSync || health.SyncedObjects != 0 ||
		health.Lag != 150 || health.DomainController != "dc01.example.com" {
		t.Errorf("after the first poll started: %+v", health)
	}

	// The first page of the sync is stored, then the last one.
	page := poller.Page{Baseline: true, Snapshots: []*snapshot.Snapshot{
		object(uuid.New(), "CN=alice,DC=example,DC=com", 10, map[string][]string{"cn": {"alice"}}),
	}}
	if _, err := f.store.ApplyPage(ctx, page, nil); err != nil {
		t.Fatal(err)
	}
	f.get("/api/health", &health)
	if health.Status != "syncing" || health.SyncedObjects != 1 {
		t.Errorf("during the first sync: %+v", health)
	}
	if _, err := f.store.ApplyPage(ctx, poller.Page{Baseline: true}, &poller.Commit{Cursor: 150}); err != nil {
		t.Fatal(err)
	}
	health = api.Health{}
	f.get("/api/health", &health)
	if health.Status != "ok" || health.Lag != 0 || health.FirstSync || health.SyncedObjects != 0 {
		t.Errorf("after the first sync: %+v", health)
	}

	// The same objects are gone through again on another domain controller.
	if err := f.store.ResetSync(ctx, poller.Identity{DCFQDN: "dc02.example.com", InvocationID: uuid.New()}); err != nil {
		t.Fatal(err)
	}
	if err := f.store.Heartbeat(ctx, 90); err != nil {
		t.Fatal(err)
	}
	f.get("/api/health", &health)
	if health.Status != "syncing" || health.FirstSync || health.SyncedObjects != 0 {
		t.Errorf("during a resync: %+v", health)
	}

	if _, err := f.store.Pool.Exec(ctx,
		"UPDATE Domains SET last_poll_at = now() - interval '10 minutes', progress_at = now() - interval '10 minutes'"); err != nil {
		t.Fatal(err)
	}
	f.get("/api/health", &health)
	if health.Status != "stale" {
		t.Errorf("after ten silent minutes: status %q, want stale", health.Status)
	}
}

func TestAPI_DeletedObjects(t *testing.T) {
	f := newAPIFixture(t)
	alice, bob := uuid.New(), uuid.New()
	aliceDN := "CN=alice,DC=example,DC=com"
	f.apply(true, object(alice, aliceDN, 10, map[string][]string{"cn": {"alice"}}))
	f.apply(true, object(bob, "CN=bob,DC=example,DC=com", 11, map[string][]string{"cn": {"bob"}}))

	// alice's tombstone is seen by the poll; bob is found missing.
	tombstone := object(alice, `CN=alice\0ADEL:x,CN=Deleted Objects,DC=example,DC=com`, 12,
		map[string][]string{"cn": {"alice"}, "isDeleted": {"TRUE"}})
	tombstone.IsDeleted = true
	tombstone.ObjectType = "deletedObject"
	f.apply(false, tombstone)
	if _, err := f.store.MarkMissingDeleted(context.Background(),
		map[string]poller.Present{"DC=example,DC=com": {GUIDs: []uuid.UUID{uuid.New()}}}, time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	// Deleted objects stay in the list, under the name they had.
	var list api.ObjectList
	f.get("/api/objects", &list)
	if list.Total != 2 {
		t.Fatalf("list has %d objects, want both deleted objects", list.Total)
	}
	for _, obj := range list.Objects {
		if obj.DeletedAt == "" {
			t.Errorf("%s is not shown as deleted", obj.DN)
		}
		if obj.ID == alice.String() && (obj.DN != aliceDN || obj.Type == "deletedObject") {
			t.Errorf("alice lost her name or type: %+v", obj)
		}
	}
	f.get("/api/objects?deleted=exclude", &list)
	if list.Total != 0 {
		t.Errorf("deleted=exclude lists %d objects, want none", list.Total)
	}

	var feed api.Feed
	f.get("/api/changes?change_type=deleted", &feed)
	if len(feed.Items) != 2 {
		t.Fatalf("feed has %d deletions, want 2", len(feed.Items))
	}
	for _, item := range feed.Items {
		if !item.ObjectDeleted {
			t.Errorf("%s: object_deleted is false", item.DN)
		}
	}
	// Deletions are part of the default feed.
	f.get("/api/changes", &feed)
	if len(feed.Items) != 2 {
		t.Errorf("default feed has %d items, want the 2 deletions", len(feed.Items))
	}
}

func TestAPI_TimelineFilterSummaryAndNumbers(t *testing.T) {
	f := newAPIFixture(t)
	id := uuid.New()
	dn := "CN=alice,DC=example,DC=com"
	f.apply(false, object(id, dn, 10, map[string][]string{"cn": {"alice"}}))
	f.apply(false, object(id, dn, 11, map[string][]string{"cn": {"alice"}, "description": {"one"}}))
	f.apply(false, object(id, dn, 12, map[string][]string{"cn": {"alice"}, "description": {"one"}, "member": {"CN=x,DC=example,DC=com"}}))
	f.apply(false, object(id, dn, 13, map[string][]string{"cn": {"alice"}, "description": {"two"}, "member": {"CN=x,DC=example,DC=com"}}))

	var timeline api.Timeline
	f.get("/api/objects/"+id.String()+"/timeline", &timeline)
	if timeline.Total != 4 || timeline.Versions[0].Number != 4 || timeline.Versions[3].Number != 1 {
		t.Fatalf("unfiltered: total %d, numbers %d..%d, want 4 and 4..1",
			timeline.Total, timeline.Versions[0].Number, timeline.Versions[3].Number)
	}

	// Only the versions that changed description, keeping their real numbers.
	f.get("/api/objects/"+id.String()+"/timeline?attribute=DESCRIPTION", &timeline)
	if timeline.Total != 2 || len(timeline.Versions) != 2 {
		t.Fatalf("filtered: total %d with %d versions, want 2", timeline.Total, len(timeline.Versions))
	}
	if timeline.Versions[0].Number != 4 || timeline.Versions[1].Number != 2 {
		t.Errorf("filtered numbers %d, %d, want 4, 2", timeline.Versions[0].Number, timeline.Versions[1].Number)
	}

	var obj api.ADObject
	f.get("/api/objects/"+id.String(), &obj)
	if obj.Summary == nil {
		t.Fatal("a single object should come with a summary")
	}
	if obj.Summary.Versions != 4 || obj.Summary.FirstSeenAt == "" || obj.Summary.LastChangedAt == "" {
		t.Errorf("summary = %+v", obj.Summary)
	}
	if !slices.Equal(obj.Summary.ChangedAttributes, []string{"description", "member"}) {
		t.Errorf("changed attributes %v, want [description member]", obj.Summary.ChangedAttributes)
	}
}

// What is typed into a search box is looked for as written.
func TestAPI_SearchIsLiteral(t *testing.T) {
	f := newAPIFixture(t)
	f.apply(true, object(uuid.New(), "CN=alice,DC=example,DC=com", 10, map[string][]string{"cn": {"alice"}}))
	f.apply(true, object(uuid.New(), "CN=50%_off,DC=example,DC=com", 11, map[string][]string{"cn": {"50%_off"}}))

	var list api.ObjectList
	for search, want := range map[string]int64{"%": 1, "_": 1, "%25_": 1, "a_ice": 0, "ALICE": 1} {
		if search == "%" {
			search = "%25"
		}
		f.get("/api/objects?search="+search, &list)
		if list.Total != want {
			t.Errorf("search %q found %d objects, want %d", search, list.Total, want)
		}
	}
	var feed api.Feed
	f.get("/api/changes?change_type=baseline&search=%25", &feed)
	if len(feed.Items) != 1 {
		t.Errorf("feed search for %% found %d items, want 1", len(feed.Items))
	}
}

func TestAPI_Failures(t *testing.T) {
	f := newAPIFixture(t)
	var failures []api.PollFailure
	if code := f.get("/api/failures", &failures); code != http.StatusOK || len(failures) != 0 {
		t.Fatalf("no failures yet: status %d, %d listed", code, len(failures))
	}
	if _, err := f.store.Pool.Exec(context.Background(),
		`INSERT INTO PollFailures (domain_id, distinguishedName, usn_changed, error)
		 VALUES ($1, 'CN=broken,DC=example,DC=com', 7, 'could not parse')`, f.store.DomainID); err != nil {
		t.Fatal(err)
	}
	f.get("/api/failures", &failures)
	if len(failures) != 1 || failures[0].DN != "CN=broken,DC=example,DC=com" || failures[0].Error != "could not parse" || failures[0].OccurredAt == "" {
		t.Errorf("failures = %+v", failures)
	}
}
