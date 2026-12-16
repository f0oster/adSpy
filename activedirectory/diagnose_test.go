package activedirectory

import "testing"

func TestDeletedObjectsDNUsesTheDomain(t *testing.T) {
	ad := &ActiveDirectoryInstance{
		BaseDn:  "OU=Staff,DC=example,DC=com",
		RootDSE: RootDSE{DefaultNamingContext: "DC=example,DC=com"},
	}
	if got, want := ad.deletedObjectsDN(), "<WKGUID=18E2EA80684F11D2B9AA00C04F79F805,DC=example,DC=com>"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestBaseDNIsDomain(t *testing.T) {
	for base, want := range map[string]bool{
		"DC=example,DC=com":          true,
		"dc=Example, dc=com":         true,
		"OU=Staff,DC=example,DC=com": false,
		"DC=com":                     false,
		"not a dn":                   false,
	} {
		ad := &ActiveDirectoryInstance{BaseDn: base, RootDSE: RootDSE{DefaultNamingContext: "DC=example,DC=com"}}
		if got := ad.BaseDNIsDomain(); got != want {
			t.Errorf("%q: got %t, want %t", base, got, want)
		}
	}
}
