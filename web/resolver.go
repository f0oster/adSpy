package web

import (
	"errors"
	"fmt"
	"log"
	"sync"

	"f0oster/adspy/config"
	"f0oster/adspy/internal/ldapconn"

	"github.com/f0oster/gontsd"
	"github.com/go-ldap/ldap/v3"
)

// maxCachedSIDs bounds the memory used for account names.
const maxCachedSIDs = 10000

// searcher is the part of an LDAP client that the lookups need.
type searcher interface {
	Search(req *ldap.SearchRequest) (*ldap.SearchResult, error)
}

// directoryRoots are the two places names are looked up. Neither can be
// derived from LDAP_BASEDN, which may be an OU, and they differ from each
// other in a child domain.
type directoryRoots struct {
	// domain holds the accounts of the domain controller's own domain.
	domain string
	// forest is the forest root domain. The schema and the extended rights
	// are below it, in the Configuration partition.
	forest string
}

// newDirectoryResolver returns a resolver that looks up account, attribute
// and extended right names in the directory.
func newDirectoryResolver(cfg config.ADSpyConfiguration) (*gontsd.Resolver, error) {
	// Like the poller, this uses LDAPS (or StartTLS on port 389) with a
	// channel-bound Kerberos bind; the keytab is used when one is configured
	// and the password otherwise.
	ldapConfig := gontsd.LDAPConfig{
		Server:             ldapconn.URL(cfg.DcFQDN, cfg.StartTLS),
		Username:           cfg.Username,
		Realm:              cfg.Realm,
		Password:           cfg.Password,
		KeytabFile:         cfg.KeytabFile,
		CAFile:             cfg.TLSCAFile,
		InsecureSkipVerify: cfg.TLSSkipVerify,
		UseTLS:             cfg.StartTLS,
	}

	roots, err := readDirectoryRoots(ldapConfig)
	if err != nil {
		return nil, err
	}
	log.Printf("Resolving names: domain=%s, forest root=%s", roots.domain, roots.forest)

	// gontsd finds the schema and the extended rights below BaseDN.
	ldapConfig.BaseDN = roots.forest
	client, err := gontsd.NewLDAPClient(ldapConfig)
	if err != nil {
		return nil, fmt.Errorf("could not create LDAP client: %w", err)
	}
	forestResolver, err := gontsd.NewLDAPResolver(client)
	if err != nil {
		client.Close()
		return nil, fmt.Errorf("could not create LDAP resolver: %w", err)
	}
	return gontsd.NewResolverWith(newSIDResolver(client, roots.domain), forestResolver.GUIDs), nil
}

// readDirectoryRoots asks the domain controller for its roots over a
// connection of its own, because a gontsd client's base DN is fixed when it
// is created.
func readDirectoryRoots(ldapConfig gontsd.LDAPConfig) (directoryRoots, error) {
	client, err := gontsd.NewLDAPClient(ldapConfig)
	if err != nil {
		return directoryRoots{}, fmt.Errorf("could not create LDAP client: %w", err)
	}
	defer client.Close()
	return findDirectoryRoots(client)
}

func findDirectoryRoots(client searcher) (directoryRoots, error) {
	res, err := client.Search(ldap.NewSearchRequest(
		"", // Root DSE
		ldap.ScopeBaseObject, ldap.NeverDerefAliases, 0, 0, false,
		"(objectClass=*)",
		[]string{"defaultNamingContext", "rootDomainNamingContext"},
		nil,
	))
	if err != nil {
		return directoryRoots{}, fmt.Errorf("could not read rootDSE: %w", err)
	}
	if len(res.Entries) == 0 {
		return directoryRoots{}, errors.New("rootDSE search returned no entry")
	}
	roots := directoryRoots{
		domain: res.Entries[0].GetAttributeValue("defaultNamingContext"),
		forest: res.Entries[0].GetAttributeValue("rootDomainNamingContext"),
	}
	if roots.domain == "" || roots.forest == "" {
		return directoryRoots{}, errors.New("rootDSE did not return defaultNamingContext and rootDomainNamingContext")
	}
	return roots, nil
}

// sidResolver finds the name of the account a SID belongs to.
type sidResolver struct {
	client searcher
	base   string

	mu    sync.Mutex
	names map[string]string
}

func newSIDResolver(client searcher, base string) *sidResolver {
	return &sidResolver{client: client, base: base, names: make(map[string]string)}
}

// Resolve implements gontsd.SIDResolver.
func (r *sidResolver) Resolve(sid *gontsd.SID) (string, error) {
	if sid == nil {
		return "", errors.New("nil SID")
	}
	r.mu.Lock()
	name, ok := r.names[sid.Value]
	r.mu.Unlock()
	if ok {
		return name, nil
	}

	res, err := r.client.Search(ldap.NewSearchRequest(
		r.base, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 0, 0, false,
		// AD accepts the string form of a SID in a filter.
		fmt.Sprintf("(objectSid=%s)", ldap.EscapeFilter(sid.Value)),
		[]string{"sAMAccountName", "name"},
		nil,
	))
	if err != nil {
		return "", fmt.Errorf("looking up SID %s: %w", sid.Value, err)
	}
	if len(res.Entries) == 0 {
		return "", fmt.Errorf("SID not found: %s", sid.Value)
	}
	name = res.Entries[0].GetAttributeValue("sAMAccountName")
	if name == "" {
		name = res.Entries[0].GetAttributeValue("name")
	}
	if name == "" {
		return "", fmt.Errorf("no name found for SID %s", sid.Value)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.names) >= maxCachedSIDs {
		clear(r.names)
	}
	r.names[sid.Value] = name
	return name, nil
}
