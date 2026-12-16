package config

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type ADSpyConfiguration struct {
	BaseDN        string
	DcFQDN        string
	Username      string
	Password      string
	KeytabFile    string // optional: Kerberos keytab, used instead of Password when set
	Realm         string // optional: Kerberos realm, defaults to the UPN suffix of Username
	TLSCAFile     string // optional: PEM CA bundle for LDAPS, defaults to the system trust store
	TLSSkipVerify bool   // optional: skip LDAP certificate verification
	StartTLS      bool   // optional: StartTLS on port 389 instead of LDAPS on 636
	ManagementDsn string
	AdSpyDsn      string
	PageSize      uint32        // optional: LDAP page size, defaults to 1000
	PollInterval  time.Duration // optional: delay between poll cycles, defaults to 5s
	LogLevel      slog.Level    // optional: debug, info, warn or error; defaults to info
	// Naming contexts to poll besides LDAP_BASEDN. The Configuration and
	// Schema partitions are polled by default; the DNS application
	// partitions are not, because DNS records change constantly.
	PollConfiguration bool // POLL_CONFIGURATION, defaults to true
	PollSchema        bool // POLL_SCHEMA, defaults to true
	PollDNSZones      bool // POLL_DNS_ZONES, defaults to false
	// DeletionSweepInterval is how often the poller lists the directory to
	// find objects that are gone. Zero turns the check off.
	DeletionSweepInterval time.Duration // DELETION_SWEEP_INTERVAL, defaults to 15m
	// RetentionDays is how long versions are kept. Zero keeps them forever.
	RetentionDays int // RETENTION_DAYS, defaults to 0
	// StaleAfter is how long the web UI waits without a poll before it
	// warns that the data may be out of date.
	StaleAfter time.Duration // STALE_AFTER, defaults to 2m
	// WebListenAddr is the address the web server listens on. The web UI has
	// no login, so by default only this machine can reach it.
	WebListenAddr string // WEB_LISTEN_ADDR, defaults to 127.0.0.1:8080
	// AttributeExclude lists attributes to leave out of snapshots and diffs.
	// Optional; nothing is excluded by default.
	AttributeExclude []string
}

func LoadEnvConfig(configName string) ADSpyConfiguration {
	// The settings file is optional: without it, settings are read from the
	// environment alone (as in the Docker images). Variables already set in
	// the environment take precedence over the file.
	err := godotenv.Load(configName)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Fatalf("Error loading %s: %v", configName, err)
	}

	pageSize := uint32(1000)
	if v := os.Getenv("LDAP_PAGESIZE"); v != "" {
		parsed, err := strconv.ParseUint(v, 10, 32)
		if err != nil || parsed == 0 {
			log.Fatalf("LDAP_PAGESIZE must be a positive integer, got %q", v)
		}
		pageSize = uint32(parsed)
	}

	return ADSpyConfiguration{
		BaseDN:                os.Getenv("LDAP_BASEDN"),
		DcFQDN:                os.Getenv("LDAP_DCFQDN"),
		Username:              os.Getenv("LDAP_USERNAME"),
		Password:              os.Getenv("LDAP_PASSWORD"),
		KeytabFile:            os.Getenv("LDAP_KEYTAB_FILE"),
		Realm:                 os.Getenv("LDAP_REALM"),
		TLSCAFile:             os.Getenv("LDAP_TLS_CA_FILE"),
		TLSSkipVerify:         boolEnv("LDAP_TLS_SKIP_VERIFY", false),
		StartTLS:              boolEnv("LDAP_STARTTLS", false),
		ManagementDsn:         os.Getenv("DB_MANAGEMENT_DSN"),
		AdSpyDsn:              os.Getenv("DB_ADSPY_DSN"),
		PageSize:              pageSize,
		PollInterval:          durationEnv("POLL_INTERVAL", 5*time.Second),
		LogLevel:              logLevelEnv("LOG_LEVEL", slog.LevelInfo),
		AttributeExclude:      listEnv("ATTRIBUTE_EXCLUDE"),
		PollConfiguration:     boolEnv("POLL_CONFIGURATION", true),
		PollSchema:            boolEnv("POLL_SCHEMA", true),
		PollDNSZones:          boolEnv("POLL_DNS_ZONES", false),
		RetentionDays:         intEnv("RETENTION_DAYS", 0),
		DeletionSweepInterval: durationOrOffEnv("DELETION_SWEEP_INTERVAL", 15*time.Minute),
		StaleAfter:            durationEnv("STALE_AFTER", 2*time.Minute),
		WebListenAddr:         stringEnv("WEB_LISTEN_ADDR", "127.0.0.1:8080"),
	}
}

// SetupLogging installs the process-wide structured logger.
func (c ADSpyConfiguration) SetupLogging() {
	handler := slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: c.LogLevel})
	slog.SetDefault(slog.New(handler))
}

func stringEnv(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

// listEnv reads a comma-separated list, dropping empty items.
func listEnv(name string) []string {
	var items []string
	for _, item := range strings.Split(os.Getenv(name), ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	return items
}

func intEnv(name string, fallback int) int {
	v := os.Getenv(name)
	if v == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(v)
	if err != nil || parsed < 0 {
		log.Fatalf("%s must be a whole number of zero or more, got %q", name, v)
	}
	return parsed
}

func boolEnv(name string, fallback bool) bool {
	v := os.Getenv(name)
	if v == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(v)
	if err != nil {
		log.Fatalf("%s must be true or false, got %q", name, v)
	}
	return parsed
}

func durationEnv(name string, fallback time.Duration) time.Duration {
	v := os.Getenv(name)
	if v == "" {
		return fallback
	}
	parsed, err := time.ParseDuration(v)
	if err != nil || parsed <= 0 {
		log.Fatalf("%s must be a positive duration such as 5s or 1m, got %q", name, v)
	}
	return parsed
}

// durationOrOffEnv is durationEnv for a setting that zero turns off.
func durationOrOffEnv(name string, fallback time.Duration) time.Duration {
	return parseDurationOrOff(name, os.Getenv(name), fallback, log.Fatalf)
}

func parseDurationOrOff(name, v string, fallback time.Duration, fail func(string, ...any)) time.Duration {
	if v == "" {
		return fallback
	}
	// A bare 0 has no unit, which time.ParseDuration also accepts.
	parsed, err := time.ParseDuration(v)
	if err != nil || parsed < 0 {
		fail("%s must be a duration such as 15m or 6h, or 0 to turn it off, got %q", name, v)
		return fallback
	}
	return parsed
}

func logLevelEnv(name string, fallback slog.Level) slog.Level {
	v := os.Getenv(name)
	if v == "" {
		return fallback
	}
	var level slog.Level
	if err := level.UnmarshalText([]byte(strings.ToUpper(v))); err != nil {
		log.Fatal(fmt.Sprintf("%s must be debug, info, warn or error, got %q", name, v))
	}
	return level
}
