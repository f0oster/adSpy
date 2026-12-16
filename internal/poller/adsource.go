package poller

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"

	"f0oster/adspy/activedirectory"
	"f0oster/adspy/activedirectory/transformers"
	"f0oster/adspy/snapshot"

	"github.com/go-ldap/ldap/v3"
	"github.com/google/uuid"
)

// ADSource polls a live domain controller.
type ADSource struct {
	AD        *activedirectory.ActiveDirectoryInstance
	Snapshots *snapshot.Service

	// NamingContexts are the search bases to poll. USNs are counted per
	// domain controller, not per naming context, so one cursor covers all
	// of them. When empty, only the instance's base DN is polled.
	NamingContexts []string
	// SchemaChanged, when set, is called after the attribute schema has been
	// reloaded because objects in the schema naming context changed.
	SchemaChanged func(ctx context.Context) error

	mu                 sync.Mutex
	identity           Identity
	identityGeneration int
}

var _ Source = (*ADSource)(nil)

// Identity returns the domain controller's identity. It is read again
// whenever the LDAP connection has been re-established, because that is when
// the domain controller could have been replaced or restored.
func (s *ADSource) Identity(ctx context.Context) (Identity, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	generation := s.AD.ConnectionGeneration()
	if s.identityGeneration == generation {
		return s.identity, nil
	}

	invocationID, err := s.AD.FetchInvocationID()
	if err != nil {
		return Identity{}, err
	}
	s.identity = Identity{DCFQDN: s.AD.DomainControllerFQDN, InvocationID: invocationID}
	// A reconnect during the fetch means the answer may already be stale;
	// only cache it when the connection is still the one that was asked.
	if s.AD.ConnectionGeneration() == generation {
		s.identityGeneration = generation
	}
	return s.identity, nil
}

func (s *ADSource) HighestCommittedUSN(ctx context.Context) (int64, error) {
	return s.AD.FetchHighestUSN()
}

// SelectNamingContexts returns the search bases to poll: the base DN, then
// the optional partitions that the domain controller actually hosts.
func SelectNamingContexts(baseDN string, rootDSE activedirectory.RootDSE, configuration, schema, dnsZones bool) []string {
	contexts := []string{baseDN}
	add := func(dn string) {
		if dn == "" {
			return
		}
		for _, existing := range contexts {
			if strings.EqualFold(existing, dn) {
				return
			}
		}
		contexts = append(contexts, dn)
	}

	if configuration {
		add(rootDSE.ConfigurationNamingContext)
	}
	if schema {
		add(rootDSE.SchemaNamingContext)
	}
	if dnsZones {
		for _, nc := range rootDSE.NamingContexts {
			lower := strings.ToLower(nc)
			if strings.HasPrefix(lower, "dc=domaindnszones,") || strings.HasPrefix(lower, "dc=forestdnszones,") {
				add(nc)
			}
		}
	}
	return contexts
}

// PolledContexts puts the schema naming context first, so that a new attribute
// is known before the objects that use it are parsed.
func (s *ADSource) PolledContexts() []string {
	contexts := s.NamingContexts
	if len(contexts) == 0 {
		contexts = []string{s.AD.BaseDn}
	}
	ordered := make([]string, 0, len(contexts))
	for _, nc := range contexts {
		if s.isSchemaContext(nc) {
			ordered = append(ordered, nc)
		}
	}
	for _, nc := range contexts {
		if !s.isSchemaContext(nc) {
			ordered = append(ordered, nc)
		}
	}
	return ordered
}

func (s *ADSource) isSchemaContext(nc string) bool {
	return strings.EqualFold(nc, s.AD.RootDSE.SchemaNamingContext)
}

// Changes searches one naming context. After changes to attribute definitions
// it also reloads the attribute schema.
func (s *ADSource) Changes(ctx context.Context, namingContext string, fromUSN, toUSN int64, handle func(Page) error) error {
	definitions := 0
	err := s.AD.SearchChanges(namingContext, fromUSN, toUSN, func(entries []*ldap.Entry) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		definitions += countAttributeDefinitions(entries)
		return handle(s.toPage(namingContext, entries))
	})
	if err != nil {
		return err
	}

	// The schema was loaded at startup, so a full read (fromUSN 1) has
	// nothing newer to pick up.
	if s.isSchemaContext(namingContext) && definitions > 0 && fromUSN > 1 {
		slog.Info("attribute definitions changed, reloading the attribute schema", "definitions", definitions)
		if err := s.AD.ReloadSchema(); err != nil {
			return fmt.Errorf("reloading schema: %w", err)
		}
		if s.SchemaChanged != nil {
			if err := s.SchemaChanged(ctx); err != nil {
				return fmt.Errorf("storing reloaded schema: %w", err)
			}
		}
	}
	return nil
}

// countAttributeDefinitions counts the entries that define an attribute. The
// schema partition holds other objects too, and its head changes in the
// normal course of things, for example with each backup of a domain
// controller. None of those affect how attributes are read.
func countAttributeDefinitions(entries []*ldap.Entry) int {
	count := 0
	for _, entry := range entries {
		for _, class := range entry.GetAttributeValues("objectClass") {
			if strings.EqualFold(class, "attributeSchema") {
				count++
				break
			}
		}
	}
	return count
}

// toPage parses entries and turns them into snapshots. An entry that cannot
// be parsed becomes a Failure and does not stop the others.
func (s *ADSource) toPage(namingContext string, entries []*ldap.Entry) Page {
	var page Page

	results := s.AD.ParseEntries(entries)
	for i, result := range results {
		if result.Error != nil {
			page.Failures = append(page.Failures, entryFailure(entries[i], result.Error))
			continue
		}
		snap, err := s.Snapshots.CreateSnapshot(result.Object)
		if err != nil {
			page.Failures = append(page.Failures, entryFailure(entries[i], err))
			continue
		}
		snap.NamingContext = namingContext
		page.Snapshots = append(page.Snapshots, snap)
	}
	return page
}

// entryFailure builds a Failure from the raw entry, reading the identifying
// attributes directly because parsing is what failed.
func entryFailure(entry *ldap.Entry, err error) Failure {
	failure := Failure{DN: entry.DN, Error: err.Error()}
	if guid, guidErr := transformers.ADGuidToUUID(entry.GetRawAttributeValue("objectGUID")); guidErr == nil {
		failure.ObjectGUID = guid
	} else {
		failure.ObjectGUID = uuid.Nil
	}
	if usn, usnErr := strconv.ParseInt(entry.GetAttributeValue("uSNChanged"), 10, 64); usnErr == nil {
		failure.USN = usn
	}
	return failure
}

// PresentObjects lists the live objects in each polled naming context.
func (s *ADSource) PresentObjects(ctx context.Context) (map[string]Present, error) {
	present := make(map[string]Present)
	for _, nc := range s.PolledContexts() {
		var found Present
		err := s.AD.ListObjectGUIDs(nc, func(guids []uuid.UUID, unreadable []string) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			found.GUIDs = append(found.GUIDs, guids...)
			found.UnreadableDNs = append(found.UnreadableDNs, unreadable...)
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("listing objects in %s: %w", nc, err)
		}
		if len(found.UnreadableDNs) > 0 {
			slog.Debug("objects without a readable objectGUID", "naming_context", nc, "objects", len(found.UnreadableDNs))
		}
		present[nc] = found
	}
	return present, nil
}
