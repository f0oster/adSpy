package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"f0oster/adspy/activedirectory"
	"f0oster/adspy/config"
	"f0oster/adspy/database"
	"f0oster/adspy/internal/poller"
	"f0oster/adspy/snapshot"
	"f0oster/adspy/versioning"
)

func main() {
	resetDB := flag.Bool("reset-db", false, "Drop and recreate the database named in DB_ADSPY_DSN on startup. Deletes the recorded history.")
	checkDeleted := flag.Bool("check-deleted", false,
		"Report whether deleted objects are visible to the service account, then exit. Reads from the directory only.")
	flag.Parse()

	cfg := config.LoadEnvConfig(".env")
	cfg.SetupLogging()

	// Stop cleanly on Ctrl+C or a termination signal: the cycle in progress
	// is abandoned and its transaction rolled back.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if *checkDeleted {
		ad, err := activedirectory.NewActiveDirectoryInstance(cfg)
		if err != nil {
			slog.Error("could not connect to the directory", "error", err)
			os.Exit(1)
		}
		defer ad.Close()
		ad.DiagnoseDeletedObjects(os.Stdout, ad.BaseDn, cfg.Username)
		return
	}

	if err := run(ctx, cfg, *resetDB); err != nil {
		slog.Error("poller stopped", "error", err)
		os.Exit(1)
	}
	slog.Info("poller stopped")
}

func run(ctx context.Context, cfg config.ADSpyConfiguration, resetDB bool) error {
	if resetDB {
		if err := database.ResetDatabase(ctx, cfg.ManagementDsn, cfg.AdSpyDsn); err != nil {
			return fmt.Errorf("resetting the database: %w", err)
		}
	}
	db := database.NewDatabase(cfg.AdSpyDsn, cfg.ManagementDsn)
	if err := db.Connect(ctx); err != nil {
		return err
	}
	defer db.Close()

	ad, err := activedirectory.NewActiveDirectoryInstance(cfg)
	if err != nil {
		return err
	}
	defer ad.Close()

	snapshots := snapshot.NewService(cfg.AttributeExclude...)
	if len(cfg.AttributeExclude) > 0 {
		slog.Info("excluding attributes from snapshots", "attributes", cfg.AttributeExclude)
	}
	store := &poller.PGStore{
		Pool:       db.Pool(),
		Versioning: versioning.NewService(ad.DomainId, ad.SchemaRegistry),
		DomainID:   ad.DomainId,
		DomainName: ad.RootDSE.DefaultNamingContext,
		// A few missed cycles are normal; a longer silence is a gap in which
		// several changes to one object may have been collapsed into one.
		GapThreshold: max(time.Minute, 6*cfg.PollInterval),
	}
	source := &poller.ADSource{
		AD:        ad,
		Snapshots: snapshots,
		NamingContexts: poller.SelectNamingContexts(
			ad.BaseDn, ad.RootDSE, cfg.PollConfiguration, cfg.PollSchema, cfg.PollDNSZones),
		SchemaChanged: func(ctx context.Context) error {
			return store.PersistSchemas(ctx, ad.SchemaRegistry.GetAllSchemas())
		},
	}

	identity, err := source.Identity(ctx)
	if err != nil {
		return err
	}
	if err := store.EnsureDomain(ctx, identity); err != nil {
		return err
	}
	if err := store.PersistSchemas(ctx, ad.SchemaRegistry.GetAllSchemas()); err != nil {
		return err
	}

	if cfg.RetentionDays > 0 {
		slog.Info("retention enabled", "days", cfg.RetentionDays)
		go store.RunRetention(ctx, time.Duration(cfg.RetentionDays)*24*time.Hour)
	}

	slog.Info("adSpy poller initialized - monitoring AD for changes",
		"domain_controller", ad.DomainControllerFQDN, "naming_contexts", source.NamingContexts, "interval", cfg.PollInterval)

	// Without sight of the Deleted Objects container a poll never shows a
	// deletion, and nothing in the directory says so. Say it here.
	if !ad.BaseDNIsDomain() {
		if cfg.DeletionSweepInterval <= 0 {
			slog.Warn("LDAP_BASEDN is not the domain reported by the domain controller, so the Deleted Objects container is not polled. The periodic "+
				"check for missing objects is turned off (DELETION_SWEEP_INTERVAL=0), so deletions are not recorded at all.",
				"base_dn", ad.BaseDn, "domain", ad.RootDSE.DefaultNamingContext)
		} else {
			slog.Info("LDAP_BASEDN is not the domain reported by the domain controller, so the Deleted Objects container is not polled. Deletions are "+
				"only noticed by the periodic check for missing objects.",
				"base_dn", ad.BaseDn, "domain", ad.RootDSE.DefaultNamingContext, "check_interval", cfg.DeletionSweepInterval)
		}
	} else if ok, err := ad.CanReadDeletedObjects(); err != nil {
		slog.Warn("could not check access to the Deleted Objects container", "error", err)
	} else if !ok && cfg.DeletionSweepInterval <= 0 {
		slog.Warn("the service account cannot read the Deleted Objects container and the periodic check for missing objects "+
			"is turned off (DELETION_SWEEP_INTERVAL=0), so deletions are not recorded at all. "+
			"Run the poller with -check-deleted for details.",
			"account", cfg.Username)
	} else if !ok {
		slog.Warn("the service account cannot read the Deleted Objects container, so deletions are not seen as they happen; "+
			"they are only noticed by the periodic check for missing objects. Run the poller with -check-deleted for details.",
			"account", cfg.Username, "check_interval", cfg.DeletionSweepInterval)
	}

	p := &poller.Poller{
		Source:        source,
		Store:         store,
		Interval:      cfg.PollInterval,
		SweepInterval: cfg.DeletionSweepInterval,
		// A fallback for deletions the poll did not see as a tombstone, for
		// example when the tombstone is outside the base DN.
		Sweep: func(ctx context.Context) error {
			startedAt := time.Now()
			present, err := source.PresentObjects(ctx)
			if err != nil {
				return err
			}
			result, err := store.MarkMissingDeleted(ctx, present, startedAt)
			if err != nil {
				return err
			}
			if result.Deleted > 0 || result.Restored > 0 {
				slog.Info("checked the directory for missing objects",
					"marked_deleted", result.Deleted, "marked_restored", result.Restored)
			}
			return nil
		},
	}
	return p.Run(ctx)
}
