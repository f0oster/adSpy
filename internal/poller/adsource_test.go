package poller

import (
	"slices"
	"testing"

	"f0oster/adspy/activedirectory"

	"github.com/go-ldap/ldap/v3"
)

func TestCountAttributeDefinitions(t *testing.T) {
	entry := func(cn string, classes ...string) *ldap.Entry {
		return ldap.NewEntry("CN="+cn+",DC=example,DC=com", map[string][]string{"objectClass": classes})
	}
	head := entry("Schema", "top", "dMD")
	class := entry("User", "top", "classSchema")
	attribute := entry("Logon-Count", "top", "attributeSchema")

	if got := countAttributeDefinitions([]*ldap.Entry{head, class}); got != 0 {
		t.Errorf("partition head and a class: got %d, want 0", got)
	}
	if got := countAttributeDefinitions([]*ldap.Entry{head, attribute, class, attribute}); got != 2 {
		t.Errorf("two attributes among others: got %d, want 2", got)
	}
}

func TestSelectNamingContexts(t *testing.T) {
	rootDSE := activedirectory.RootDSE{
		DefaultNamingContext:       "DC=example,DC=com",
		ConfigurationNamingContext: "CN=Configuration,DC=example,DC=com",
		SchemaNamingContext:        "CN=Schema,CN=Configuration,DC=example,DC=com",
		NamingContexts: []string{
			"DC=example,DC=com",
			"CN=Configuration,DC=example,DC=com",
			"CN=Schema,CN=Configuration,DC=example,DC=com",
			"DC=DomainDnsZones,DC=example,DC=com",
			"DC=ForestDnsZones,DC=example,DC=com",
		},
	}

	tests := []struct {
		name                   string
		baseDN                 string
		config, schema, dnsZns bool
		want                   []string
	}{
		{"base only", "DC=example,DC=com", false, false, false,
			[]string{"DC=example,DC=com"}},
		{"defaults", "OU=Staff,DC=example,DC=com", true, true, false,
			[]string{"OU=Staff,DC=example,DC=com", "CN=Configuration,DC=example,DC=com", "CN=Schema,CN=Configuration,DC=example,DC=com"}},
		{"with DNS zones", "DC=example,DC=com", false, false, true,
			[]string{"DC=example,DC=com", "DC=DomainDnsZones,DC=example,DC=com", "DC=ForestDnsZones,DC=example,DC=com"}},
		{"base DN is not repeated", "cn=configuration,dc=example,dc=com", true, false, false,
			[]string{"cn=configuration,dc=example,dc=com"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := SelectNamingContexts(tt.baseDN, rootDSE, tt.config, tt.schema, tt.dnsZns)
			if !slices.Equal(got, tt.want) {
				t.Errorf("got %v\nwant %v", got, tt.want)
			}
		})
	}
}
