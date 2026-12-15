package main

import (
	"context"
	"flag"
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
	resetDB := flag.Bool("reset-db", false, "Reset database on startup (drops and recreates)")
	flag.Parse()

	cfg := config.LoadEnvConfig(".env")
	cfg.SetupLogging()

	// Stop cleanly on Ctrl+C or a termination signal: the cycle in progress
	// is abandoned and its transaction rolled back.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, cfg, *resetDB); err != nil {
		slog.Error("poller stopped", "error", err)
		os.Exit(1)
	}
	slog.Info("poller stopped")
}

func run(ctx context.Context, cfg config.ADSpyConfiguration, resetDB bool) error {
	if resetDB {
		database.ResetDatabase(ctx, cfg.ManagementDsn, cfg.AdSpyDsn)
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

	p := &poller.Poller{Source: source, Store: store, Interval: cfg.PollInterval}
	return p.Run(ctx)
}
