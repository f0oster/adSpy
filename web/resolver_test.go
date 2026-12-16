package web

import (
	"testing"

	"github.com/f0oster/gontsd"
	"github.com/go-ldap/ldap/v3"
)

// fakeDirectory answers every search with the same entries and records the
// requests.
type fakeDirectory struct {
	entries  []*ldap.Entry
	requests []*ldap.SearchRequest
}

func (f *fakeDirectory) Search(req *ldap.SearchRequest) (*ldap.SearchResult, error) {
	f.requests = append(f.requests, req)
	return &ldap.SearchResult{Entries: f.entries}, nil
}

func TestFindDirectoryRootsInChildDomain(t *testing.T) {
	dir := &fakeDirectory{entries: []*ldap.Entry{ldap.NewEntry("", map[string][]string{
		"defaultNamingContext":    {"DC=child,DC=example,DC=com"},
		"rootDomainNamingContext": {"DC=example,DC=com"},
	})}}
	roots, err := findDirectoryRoots(dir)
	if err != nil {
		t.Fatal(err)
	}
	if roots.domain != "DC=child,DC=example,DC=com" || roots.forest != "DC=example,DC=com" {
		t.Errorf("got %+v", roots)
	}
	if req := dir.requests[0]; req.BaseDN != "" || req.Scope != ldap.ScopeBaseObject {
		t.Errorf("searched %q with scope %d, want the rootDSE", req.BaseDN, req.Scope)
	}
}

func TestFindDirectoryRootsIncomplete(t *testing.T) {
	for name, entries := range map[string][]*ldap.Entry{
		"no entry": nil,
		"no forest root": {ldap.NewEntry("", map[string][]string{
			"defaultNamingContext": {"DC=example,DC=com"},
		})},
	} {
		if roots, err := findDirectoryRoots(&fakeDirectory{entries: entries}); err == nil {
			t.Errorf("%s: got %+v, want an error", name, roots)
		}
	}
}

func TestSIDResolver(t *testing.T) {
	const base = "DC=child,DC=example,DC=com"
	sid := &gontsd.SID{Value: "S-1-5-21-1-2-3-1104"}

	dir := &fakeDirectory{entries: []*ldap.Entry{ldap.NewEntry("CN=Alice,"+base, map[string][]string{
		"sAMAccountName": {"alice"}, "name": {"Alice Example"},
	})}}
	r := newSIDResolver(dir, base)
	for range 2 {
		if name, err := r.Resolve(sid); err != nil || name != "alice" {
			t.Fatalf("got %q, %v", name, err)
		}
	}
	if len(dir.requests) != 1 {
		t.Errorf("%d searches for one SID, want 1", len(dir.requests))
	}
	if got := dir.requests[0]; got.BaseDN != base || got.Filter != "(objectSid=S-1-5-21-1-2-3-1104)" {
		t.Errorf("searched %q for %s", got.BaseDN, got.Filter)
	}

	if name, err := newSIDResolver(&fakeDirectory{}, base).Resolve(sid); err == nil {
		t.Errorf("unknown SID resolved to %q", name)
	}
}
