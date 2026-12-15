package activedirectory

import (
	"f0oster/adspy/activedirectory/schema"
	"f0oster/adspy/internal/ldapconn"

	"github.com/f0oster/gontsd"
	"github.com/google/uuid"
)

// RootDSE holds the rootDSE attributes adSpy relies on.
type RootDSE struct {
	DefaultNamingContext       string
	SchemaNamingContext        string
	ConfigurationNamingContext string
	NamingContexts             []string
	// DSServiceName is the DN of the domain controller's NTDS Settings
	// object, which carries its invocation ID.
	DSServiceName string
}

type ActiveDirectoryInstance struct {
	BaseDn               string
	DomainControllerFQDN string
	PageSize             uint32
	SchemaRegistry       *schema.SchemaRegistry
	RootDSE              RootDSE
	DomainId             uuid.UUID
	parser               *Parser // Internal parser for LDAP entries
	client               *ldapconn.Client
}

type ActiveDirectoryObject struct {
	DN                   string
	ObjectGUID           uuid.UUID
	PrimaryObjectClass   string
	NTSecurityDescriptor *gontsd.SecurityDescriptor
	AttributeValues      map[string]*schema.AttributeValue
}

type ADSnapshot struct {
	DN          string              `json:"dn"`
	ObjectGUID  string              `json:"object_guid"`
	ObjectClass string              `json:"object_class"`
	Attributes  map[string][]string `json:"attributes"`
}
