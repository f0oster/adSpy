// Package poller implements the uSNChanged polling loop.
//
// The loop follows Microsoft's guidance for uSNChanged synchronisation: read
// highestCommittedUSN before searching, search for objects changed since the
// stored cursor, and only then move the cursor to the value read up front.
// The cursor is stored in the same transaction as the last page of data, so
// a failure at any point leaves it where it was and the next cycle repeats
// the search.
package poller

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"f0oster/adspy/snapshot"

	"github.com/google/uuid"
)

// Identity identifies the domain controller a USN cursor belongs to. USNs are
// local to one domain controller, and a domain controller restored from a
// backup gets a new invocation ID.
type Identity struct {
	DCFQDN       string
	InvocationID uuid.UUID
}

// Matches reports whether both identities refer to the same directory
// service instance.
func (i Identity) Matches(other Identity) bool {
	return strings.EqualFold(i.DCFQDN, other.DCFQDN) && i.InvocationID == other.InvocationID
}

// Present is what a listing of one naming context found.
type Present struct {
	// GUIDs of the objects that are there.
	GUIDs []uuid.UUID
	// UnreadableDNs are objects that are there but whose objectGUID could
	// not be read, so they can only be recognised by name.
	UnreadableDNs []string
}

// Failure describes an object that could not be read or stored.
type Failure struct {
	ObjectGUID uuid.UUID // uuid.Nil when it could not be determined
	DN         string
	USN        int64
	Error      string
}

// Page is one page of search results, already converted to snapshots.
type Page struct {
	Snapshots []*snapshot.Snapshot
	Failures  []Failure

	// The poller fills these in before the page is stored.

	// Baseline is set while a naming context is read in full: objects seen
	// for the first time already existed and are recorded as such, not as
	// creations.
	Baseline bool
	// InvocationID identifies the domain controller the USNs came from.
	InvocationID uuid.UUID
}

// SyncState is what the store remembers about a previous run.
type SyncState struct {
	Identity Identity
	Cursor   int64
	// NamingContexts have been read in full and followed up to Cursor.
	NamingContexts []string
}

// Commit is passed with the last page of a cycle. It moves the cursor.
type Commit struct {
	Cursor int64
	// NamingContexts are the ones followed up to Cursor. They replace those
	// stored before: one that is no longer polled misses changes from here
	// on, so it has to be read in full if it is polled again.
	NamingContexts []string
}

// Source is the directory being polled.
type Source interface {
	Identity(ctx context.Context) (Identity, error)
	HighestCommittedUSN(ctx context.Context) (int64, error)
	// PolledContexts lists the naming contexts to poll, in the order to
	// search them.
	PolledContexts() []string
	// Changes passes every object in namingContext whose uSNChanged lies in
	// [fromUSN, toUSN] to handle, one page at a time.
	Changes(ctx context.Context, namingContext string, fromUSN, toUSN int64, handle func(Page) error) error
}

// Store is where snapshots and the cursor are kept.
type Store interface {
	SyncState(ctx context.Context) (SyncState, error)
	// ResetSync records a new domain controller identity and clears the
	// cursor, the naming contexts read so far and every per-object USN.
	ResetSync(ctx context.Context, identity Identity) error
	// Heartbeat records that a cycle started and the highest USN seen.
	Heartbeat(ctx context.Context, highestUSN int64) error
	// ApplyPage stores one page in a single transaction and returns how many
	// objects failed. When commit is set, the cursor moves in that same
	// transaction.
	ApplyPage(ctx context.Context, page Page, commit *Commit) (failed int, err error)
}

// Poller runs polling cycles against a Source and writes to a Store.
type Poller struct {
	Source   Source
	Store    Store
	Interval time.Duration
	// MaxBackoff caps the delay between cycles after repeated failures.
	MaxBackoff time.Duration

	// Sweep, when set, looks for objects that are gone from the directory.
	// It runs after a successful cycle, at most once per SweepInterval. It
	// catches deletions the poll did not see as a tombstone.
	Sweep         func(ctx context.Context) error
	SweepInterval time.Duration
	nextSweep     time.Time

	loaded   bool
	identity Identity
	cursor   int64
	// synced are the naming contexts followed up to cursor.
	synced []string
}

// Run polls until ctx is cancelled. A failed cycle is logged and retried with
// an increasing delay; it never moves the cursor.
func (p *Poller) Run(ctx context.Context) error {
	interval := p.Interval
	if interval <= 0 {
		interval = 5 * time.Second
	}
	maxBackoff := p.MaxBackoff
	if maxBackoff <= 0 {
		maxBackoff = time.Minute
	}

	consecutiveFailures := 0
	for {
		delay := interval
		if err := p.Cycle(ctx); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			consecutiveFailures++
			delay = backoff(interval, maxBackoff, consecutiveFailures)
			slog.Error("poll cycle failed", "error", err, "consecutive_failures", consecutiveFailures, "retry_in", delay)
		} else {
			consecutiveFailures = 0
			p.sweepIfDue(ctx)
		}

		select {
		case <-ctx.Done():
			return nil
		case <-time.After(delay):
		}
	}
}

// sweepRetryDelay is how long to wait after a failed sweep. A sweep lists
// the whole directory, so it is not retried with every cycle.
const sweepRetryDelay = time.Minute

// sweepIfDue runs the sweep when one is configured and due. A failed sweep
// is logged and tried again a little later; it never stops polling.
func (p *Poller) sweepIfDue(ctx context.Context) {
	if p.Sweep == nil || p.SweepInterval <= 0 {
		return
	}
	if time.Now().Before(p.nextSweep) {
		return
	}
	if err := p.Sweep(ctx); err != nil {
		if ctx.Err() == nil {
			retryIn := min(sweepRetryDelay, p.SweepInterval)
			slog.Error("sweep for deleted objects failed", "error", err, "retry_in", retryIn)
			p.nextSweep = time.Now().Add(retryIn)
		}
		return
	}
	p.nextSweep = time.Now().Add(p.SweepInterval)
}

func backoff(interval, maxBackoff time.Duration, failures int) time.Duration {
	delay := interval
	for i := 0; i < failures && delay < maxBackoff; i++ {
		delay *= 2
	}
	if delay > maxBackoff {
		delay = maxBackoff
	}
	return delay
}

// Cycle runs one polling cycle.
func (p *Poller) Cycle(ctx context.Context) error {
	if err := p.checkIdentity(ctx); err != nil {
		return err
	}

	// Read the upper bound before searching. Anything committed after this
	// point has a higher USN and is picked up by the next cycle.
	highest, err := p.Source.HighestCommittedUSN(ctx)
	if err != nil {
		return fmt.Errorf("reading highest committed USN: %w", err)
	}
	if err := p.Store.Heartbeat(ctx, highest); err != nil {
		return fmt.Errorf("recording heartbeat: %w", err)
	}

	// The domain controller lost changes without getting a new invocation ID,
	// as an unsupported restore does. The web UI reports this as stalled.
	if highest < p.cursor {
		slog.Warn("highest committed USN is behind the cursor", "highest", highest, "cursor", p.cursor)
		return nil
	}

	contexts := p.Source.PolledContexts()
	var added []string
	for _, nc := range contexts {
		if p.needsFullRead(nc) {
			added = append(added, nc)
		}
	}
	if highest == p.cursor && len(added) == 0 {
		return nil
	}
	if p.cursor > 0 && len(added) > 0 {
		slog.Info("reading newly monitored naming contexts in full", "naming_contexts", added)
	}

	from := p.cursor + 1
	objects, failed := 0, 0

	apply := func(page Page, commit *Commit) error {
		page.InvocationID = p.identity.InvocationID
		n, err := p.Store.ApplyPage(ctx, page, commit)
		if err != nil {
			return fmt.Errorf("storing page: %w", err)
		}
		objects += len(page.Snapshots)
		failed += n + len(page.Failures)
		return nil
	}

	// Each page is held back until the next one arrives, so that the last
	// page can be stored together with the new cursor.
	var pending *Page
	for _, nc := range contexts {
		ncFrom, baseline := from, false
		if p.needsFullRead(nc) {
			ncFrom, baseline = 1, true
		}
		if ncFrom > highest {
			continue
		}
		err := p.Source.Changes(ctx, nc, ncFrom, highest, func(page Page) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			page.Baseline = baseline
			if pending != nil {
				if err := apply(*pending, nil); err != nil {
					return err
				}
			}
			pending = &page
			return nil
		})
		if err != nil {
			return fmt.Errorf("fetching changes in %s for USN %d-%d: %w", nc, ncFrom, highest, err)
		}
	}

	last := Page{}
	if pending != nil {
		last = *pending
	}
	if err := apply(last, &Commit{Cursor: highest, NamingContexts: contexts}); err != nil {
		return err
	}
	p.cursor = highest
	p.synced = contexts

	if objects > 0 || failed > 0 {
		slog.Info("processed changes", "from_usn", from, "to_usn", highest, "objects", objects, "failed", failed)
	}
	return nil
}

// needsFullRead reports whether nc has to be read from the start: nothing
// has been synced from this domain controller yet, or nc was not polled up
// to the cursor.
func (p *Poller) needsFullRead(nc string) bool {
	return p.cursor == 0 || !slices.Contains(p.synced, nc)
}

// checkIdentity makes sure the cursor belongs to the domain controller being
// polled. If the domain controller is a different one, or was restored from
// a backup, the cursor is reset and the next search is a full sync.
func (p *Poller) checkIdentity(ctx context.Context) error {
	identity, err := p.Source.Identity(ctx)
	if err != nil {
		return fmt.Errorf("reading domain controller identity: %w", err)
	}
	if p.loaded && identity.Matches(p.identity) {
		return nil
	}

	state, err := p.Store.SyncState(ctx)
	if err != nil {
		return fmt.Errorf("reading sync state: %w", err)
	}

	if state.Identity.Matches(identity) {
		p.cursor = state.Cursor
		p.synced = state.NamingContexts
		slog.Info("resuming", "domain_controller", identity.DCFQDN, "cursor", p.cursor)
	} else {
		slog.Warn("domain controller identity changed, starting a full sync",
			"stored_dc", state.Identity.DCFQDN, "stored_invocation_id", state.Identity.InvocationID,
			"dc", identity.DCFQDN, "invocation_id", identity.InvocationID)
		if err := p.Store.ResetSync(ctx, identity); err != nil {
			return fmt.Errorf("resetting sync state: %w", err)
		}
		p.cursor = 0
		p.synced = nil
	}

	p.identity = identity
	p.loaded = true
	return nil
}
