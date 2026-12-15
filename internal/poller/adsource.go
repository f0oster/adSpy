package poller

import (
	"context"
	"strconv"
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

func (s *ADSource) Changes(ctx context.Context, fromUSN, toUSN int64, handle func(Page) error) error {
	return s.AD.SearchChanges(s.AD.BaseDn, fromUSN, toUSN, func(entries []*ldap.Entry) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return handle(s.toPage(entries))
	})
}

// toPage parses entries and turns them into snapshots. An entry that cannot
// be parsed becomes a Failure and does not stop the others.
func (s *ADSource) toPage(entries []*ldap.Entry) Page {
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
