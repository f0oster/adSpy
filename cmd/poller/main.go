package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"strings"
	"time"

	"f0oster/adspy/activedirectory"
	"f0oster/adspy/activedirectory/ldaphelpers"
	"f0oster/adspy/config"
	"f0oster/adspy/database"
	"f0oster/adspy/snapshot"
	"f0oster/adspy/versioning"

	"github.com/go-ldap/ldap/v3"
)

func main() {
	resetDB := flag.Bool("reset-db", false, "Reset database on startup (drops and recreates)")
	flag.Parse()

	adSpyConfig := config.LoadEnvConfig(".env")

	ctx := context.Background()
	if *resetDB {
		database.ResetDatabase(ctx, adSpyConfig.ManagementDsn, adSpyConfig.AdSpyDsn)
	}
	db := database.NewDatabase(adSpyConfig.AdSpyDsn, adSpyConfig.ManagementDsn)
	if err := db.Connect(ctx); err != nil {
		log.Fatalf("failed to connect to database: %v", err)
	}
	defer db.Close()

	adInstance, err := activedirectory.NewActiveDirectoryInstance(adSpyConfig)
	if err != nil {
		log.Fatalf("failed to initialize Active Directory instance: %v", err)
	}

	err = db.Client().InsertDomain(
		ctx,
		adInstance.DomainId,
		adInstance.BaseDn,
		adInstance.DomainControllerFQDN,
		adInstance.HighestCommittedUSN,
	)
	if err != nil {
		log.Fatalf("failed to insert domain entry to database: %v", err)
	}

	// Resume from the last USN processed on a previous run. USNs are local to
	// each domain controller, so a stored USN is only valid for the domain
	// controller it came from.
	storedDC, lastProcessedUSN, err := db.Client().GetDomainSyncState(ctx, adInstance.DomainId)
	if err != nil {
		log.Fatalf("failed to read domain sync state: %v", err)
	}
	if strings.EqualFold(storedDC, adInstance.DomainControllerFQDN) {
		adInstance.HighestCommittedUSN = lastProcessedUSN
		log.Printf("Resuming from USN %d", lastProcessedUSN)
	} else {
		log.Printf("Domain controller changed from %s to %s - starting from USN 0", storedDC, adInstance.DomainControllerFQDN)
		if err := db.Client().ResetDomainSyncState(ctx, adInstance.DomainId, adInstance.DomainControllerFQDN); err != nil {
			log.Fatalf("failed to reset domain sync state: %v", err)
		}
	}

	// Persist AD schema to database
	schemas := adInstance.SchemaRegistry.GetAllSchemas()
	for _, s := range schemas {
		if err := db.Client().UpsertAttributeSchema(
			ctx,
			s.ObjectGUID,
			adInstance.DomainId,
			s.AttributeLDAPName,
			s.AttributeName,
			s.AttributeID,
			s.AttributeSyntax,
			s.AttributeOMSyntax,
			s.AttributeFieldType.SyntaxName,
			s.AttributeIsSingleValued,
		); err != nil {
			log.Fatalf("failed to persist attribute schema: %v", err)
		}
	}
	log.Printf("Persisted %d attribute schemas", len(schemas))

	snapshotService := snapshot.NewService()
	versioningService := versioning.NewService(db.Client(), snapshotService, adInstance.DomainId, adInstance.SchemaRegistry)

	log.Println("adSpy poller initialized - monitoring AD for changes")

	for {
		if err := processChanges(ctx, adInstance, snapshotService, versioningService, db.Client()); err != nil {
			log.Printf("Error processing changes: %v", err)
		}

		if err := adInstance.FetchHighestUSN(); err != nil {
			log.Printf("Error fetching highest USN: %v", err)
		} else {
			if err := db.Client().UpdateDomainHighestUSN(ctx, adInstance.DomainId, adInstance.HighestCommittedUSN); err != nil {
				log.Printf("Error updating domain highest USN: %v", err)
			}
		}

		time.Sleep(1 * time.Second)
	}
}

// processChanges fetches LDAP entries, parses them, creates snapshots, and persists to database.
func processChanges(
	ctx context.Context,
	adInstance *activedirectory.ActiveDirectoryInstance,
	snapshotService *snapshot.Service,
	versioningService *versioning.Service,
	dbClient *database.DBClient,
) error {
	// Note: LDAP doesn't support > operator, so we use >= with (USN + 1)
	ldapFilter := ldaphelpers.And(
		ldaphelpers.Or(
			ldaphelpers.Eq("objectCategory", "*"), // Live objects
			ldaphelpers.Eq("isDeleted", "TRUE"),   // Deleted objects
		),
		ldaphelpers.Ge("uSNChanged", adInstance.HighestCommittedUSN+1),
	).String()

	var allEntries []*ldap.Entry
	err := adInstance.ForEachLDAPPage(ldapFilter, 1000,
		func(ad *activedirectory.ActiveDirectoryInstance, entries []*ldap.Entry) error {
			allEntries = append(allEntries, entries...)
			return nil
		})
	if err != nil {
		return fmt.Errorf("LDAP query failed: %w", err)
	}

	if len(allEntries) == 0 {
		// No changes - this is normal
		return nil
	}

	log.Printf("Fetched %d entries from LDAP", len(allEntries))

	parser := activedirectory.NewParser(adInstance.SchemaRegistry)
	results := parser.ParseEntries(allEntries)

	var objects []*activedirectory.ActiveDirectoryObject
	var parseErrors int
	for _, result := range results {
		if result.Error != nil {
			log.Printf("Failed to parse entry %s: %v", result.DN, result.Error)
			parseErrors++
		} else {
			objects = append(objects, result.Object)
		}
	}

	if parseErrors > 0 {
		log.Printf("Warning: %d entries failed to parse", parseErrors)
	}

	if len(objects) == 0 {
		log.Println("No objects to process after parsing")
		return nil
	}

	log.Printf("Successfully parsed %d objects", len(objects))

	snapshots := make([]*snapshot.Snapshot, 0, len(objects))
	var snapshotErrors int
	for _, obj := range objects {
		snap, err := snapshotService.CreateSnapshot(obj)
		if err != nil {
			log.Printf("Failed to create snapshot for %s: %v", obj.DN, err)
			snapshotErrors++
			continue
		}
		snapshots = append(snapshots, snap)
	}

	if snapshotErrors > 0 {
		log.Printf("Warning: %d snapshots failed to create", snapshotErrors)
	}

	if len(snapshots) == 0 {
		log.Println("No snapshots to save")
		return nil
	}

	log.Printf("Created %d snapshots", len(snapshots))

	// Fail-fast transaction
	if err := versioningService.ProcessSnapshots(ctx, snapshots, adInstance.DomainId); err != nil {
		return fmt.Errorf("failed to process snapshots: %w", err)
	}

	log.Printf("Successfully processed %d objects", len(snapshots))

	// Find the maximum USN from processed snapshots and update domain's last_processed_usn
	var maxUSN int64
	for _, snap := range snapshots {
		if snap.USNChanged > maxUSN {
			maxUSN = snap.USNChanged
		}
	}
	if err := dbClient.UpdateDomainLastProcessedUSN(ctx, adInstance.DomainId, maxUSN); err != nil {
		return fmt.Errorf("failed to update domain last processed USN: %w", err)
	}

	return nil
}
