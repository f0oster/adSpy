package activedirectory

import (
	"errors"
	"fmt"
	"testing"

	"github.com/go-ldap/ldap/v3"
)

func TestParseRangedName(t *testing.T) {
	tests := []struct {
		name     string
		wantBase string
		wantHigh int
		wantLast bool
		wantOK   bool
	}{
		{"member;range=0-1499", "member", 1499, false, true},
		{"member;range=1500-*", "member", 0, true, true},
		{"member;Range=0-4999", "member", 4999, false, true},
		{"member", "", 0, false, false},
		{"userCertificate;binary", "", 0, false, false},
		{"member;range=abc", "", 0, false, false},
		{"member;range=0-x", "", 0, false, false},
	}
	for _, tt := range tests {
		base, high, last, ok := parseRangedName(tt.name)
		if base != tt.wantBase || high != tt.wantHigh || last != tt.wantLast || ok != tt.wantOK {
			t.Errorf("parseRangedName(%q) = (%q, %d, %v, %v), want (%q, %d, %v, %v)",
				tt.name, base, high, last, ok, tt.wantBase, tt.wantHigh, tt.wantLast, tt.wantOK)
		}
	}
}

// rangedDirectory serves the values of one attribute the way a domain
// controller does, at most limit values per request.
func rangedDirectory(values []string, limit int) (first *ldap.EntryAttribute, fetch rangeFetcher, requests *int) {
	requests = new(int)
	slice := func(start int) *ldap.EntryAttribute {
		if start >= len(values) {
			return nil
		}
		end := min(start+limit, len(values))
		name := fmt.Sprintf("member;range=%d-%d", start, end-1)
		if end == len(values) {
			name = fmt.Sprintf("member;range=%d-*", start)
		}
		return ldap.NewEntryAttribute(name, values[start:end])
	}
	fetch = func(dn, attr string, start int) (*ldap.EntryAttribute, error) {
		*requests++
		return slice(start), nil
	}
	return slice(0), fetch, requests
}

func members(n int) []string {
	values := make([]string, n)
	for i := range values {
		values[i] = fmt.Sprintf("CN=user%d,DC=example,DC=com", i)
	}
	return values
}

func TestExpandRangedAttributes(t *testing.T) {
	for _, tt := range []struct {
		total, limit, wantRequests int
	}{
		{total: 5000, limit: 1500, wantRequests: 3},
		{total: 3000, limit: 1500, wantRequests: 1},
		{total: 1501, limit: 1500, wantRequests: 1},
	} {
		t.Run(fmt.Sprintf("%d members", tt.total), func(t *testing.T) {
			values := members(tt.total)
			first, fetch, requests := rangedDirectory(values, tt.limit)

			entry := &ldap.Entry{
				DN: "CN=big,DC=example,DC=com",
				Attributes: []*ldap.EntryAttribute{
					ldap.NewEntryAttribute("cn", []string{"big"}),
					ldap.NewEntryAttribute("member", nil), // placeholder the server sends
					first,
				},
			}
			if err := expandRangedAttributes(entry, fetch); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if len(entry.Attributes) != 2 {
				t.Fatalf("entry has %d attributes, want cn and member", len(entry.Attributes))
			}
			got := entry.GetAttributeValues("member")
			if len(got) != tt.total {
				t.Fatalf("member has %d values, want %d", len(got), tt.total)
			}
			for i := range got {
				if got[i] != values[i] {
					t.Fatalf("value %d = %q, want %q", i, got[i], values[i])
				}
			}
			if len(entry.GetRawAttributeValues("member")) != tt.total {
				t.Errorf("byte values were not merged")
			}
			if *requests != tt.wantRequests {
				t.Errorf("made %d follow-up requests, want %d", *requests, tt.wantRequests)
			}
		})
	}
}

func TestExpandRangedAttributes_NoRangedAttributes(t *testing.T) {
	entry := &ldap.Entry{Attributes: []*ldap.EntryAttribute{
		ldap.NewEntryAttribute("cn", []string{"small"}),
		ldap.NewEntryAttribute("member", []string{"CN=a,DC=example,DC=com"}),
	}}
	fetch := func(string, string, int) (*ldap.EntryAttribute, error) {
		t.Fatal("no follow-up request expected")
		return nil, nil
	}
	if err := expandRangedAttributes(entry, fetch); err != nil {
		t.Fatal(err)
	}
	if len(entry.Attributes) != 2 {
		t.Errorf("attributes were changed")
	}
}

func TestExpandRangedAttributes_FetchError(t *testing.T) {
	first, _, _ := rangedDirectory(members(3000), 1500)
	entry := &ldap.Entry{Attributes: []*ldap.EntryAttribute{first}}
	fetch := func(string, string, int) (*ldap.EntryAttribute, error) {
		return nil, errors.New("connection lost")
	}
	if err := expandRangedAttributes(entry, fetch); err == nil {
		t.Error("expected the fetch error to be returned")
	}
}

func TestExpandRangedAttributes_StopsWhenServerMakesNoProgress(t *testing.T) {
	first := ldap.NewEntryAttribute("member;range=0-1499", members(1500))
	entry := &ldap.Entry{Attributes: []*ldap.EntryAttribute{first}}
	fetch := func(string, string, int) (*ldap.EntryAttribute, error) {
		return ldap.NewEntryAttribute("member;range=0-1499", members(1500)), nil
	}
	if err := expandRangedAttributes(entry, fetch); err == nil {
		t.Error("expected an error instead of looping forever")
	}
}
