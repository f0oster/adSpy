package config

import (
	"errors"
	"io/fs"
	"log"
	"os"
	"strconv"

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
	TLSSkipVerify bool   // optional: skip LDAPS certificate verification
	ManagementDsn string
	AdSpyDsn      string
	PageSize      uint32
}

func LoadEnvConfig(configName string) ADSpyConfiguration {
	// The settings file is optional: without it, settings are read from the
	// environment alone (as in the Docker images). Variables already set in
	// the environment take precedence over the file.
	err := godotenv.Load(configName)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Fatalf("Error loading %s: %v", configName, err)
	}

	baseDN := string(os.Getenv("LDAP_BASEDN"))
	dcFQDN := string(os.Getenv("LDAP_DCFQDN"))
	username := string(os.Getenv("LDAP_USERNAME"))
	password := string(os.Getenv("LDAP_PASSWORD"))
	managementDsn := string(os.Getenv("DB_MANAGEMENT_DSN"))
	adSpyDsn := string(os.Getenv("DB_ADSPY_DSN"))

	pageSize, err := strconv.ParseUint(os.Getenv("LDAP_PAGESIZE"), 10, 32)

	if err != nil {
		log.Fatalf("failed to parse integer for LDAP_PAGESIZE: %v", err)
	}

	tlsSkipVerify := false
	if v := os.Getenv("LDAP_TLS_SKIP_VERIFY"); v != "" {
		tlsSkipVerify, err = strconv.ParseBool(v)
		if err != nil {
			log.Fatalf("failed to parse boolean for LDAP_TLS_SKIP_VERIFY: %v", err)
		}
	}

	return ADSpyConfiguration{
		BaseDN:        baseDN,
		DcFQDN:        dcFQDN,
		Username:      username,
		Password:      password,
		KeytabFile:    os.Getenv("LDAP_KEYTAB_FILE"),
		Realm:         os.Getenv("LDAP_REALM"),
		TLSCAFile:     os.Getenv("LDAP_TLS_CA_FILE"),
		TLSSkipVerify: tlsSkipVerify,
		ManagementDsn: managementDsn,
		AdSpyDsn:      adSpyDsn,
		PageSize:      uint32(pageSize),
	}

}
