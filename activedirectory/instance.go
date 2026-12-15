package activedirectory

import (
	"errors"
	"fmt"
	"log/slog"
	"strconv"

	"f0oster/adspy/activedirectory/ldaphelpers"
	"f0oster/adspy/activedirectory/schema"
	"f0oster/adspy/activedirectory/transformers"
	"f0oster/adspy/config"
	"f0oster/adspy/internal/ldapconn"

	"github.com/go-ldap/ldap/v3"
	"github.com/google/uuid"
)

// NewActiveDirectoryInstance connects to the domain controller, reads its
// rootDSE and loads the attribute schema.
func NewActiveDirectoryInstance(cfg config.ADSpyConfiguration) (*ActiveDirectoryInstance, error) {
	client, err := ldapconn.Dial(ldapconn.Config{
		DCFQDN:     cfg.DcFQDN,
		Username:   cfg.Username,
		Realm:      cfg.Realm,
		Password:   cfg.Password,
		KeytabFile: cfg.KeytabFile,
		CAFile:     cfg.TLSCAFile,
		SkipVerify: cfg.TLSSkipVerify,
		StartTLS:   cfg.StartTLS,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to connect to the Active Directory domain: %w", err)
	}

	ad := &ActiveDirectoryInstance{
		BaseDn:               cfg.BaseDN,
		DomainControllerFQDN: cfg.DcFQDN,
		PageSize:             cfg.PageSize,
		SchemaRegistry:       schema.NewSchemaRegistry(),
		client:               client,
	}

	if err := ad.loadRootDSE(); err != nil {
		client.Close()
		return nil, fmt.Errorf("failed to read rootDSE: %w", err)
	}
	if err := ad.loadSchema(); err != nil {
		client.Close()
		return nil, fmt.Errorf("failed to load schema: %w", err)
	}

	// Initialize parser after schema is loaded
	ad.parser = NewParser(ad.SchemaRegistry)

	if err := ad.fetchDomainGUID(); err != nil {
		client.Close()
		return nil, fmt.Errorf("failed to fetch domain GUID: %w", err)
	}

	return ad, nil
}

// Close closes the LDAP connection.
func (ad *ActiveDirectoryInstance) Close() {
	ad.client.Close()
}

// ConnectionGeneration increases each time the LDAP connection is
// re-established.
func (ad *ActiveDirectoryInstance) ConnectionGeneration() int {
	return ad.client.Generation()
}

// readRootDSE returns the rootDSE entry with the requested attributes.
func (ad *ActiveDirectoryInstance) readRootDSE(attributes ...string) (*ldap.Entry, error) {
	req := ldap.NewSearchRequest(
		"", // Root DSE
		ldap.ScopeBaseObject,
		ldap.NeverDerefAliases,
		0, 0, false,
		"(objectClass=*)",
		attributes,
		nil,
	)
	res, err := ad.client.Search(req)
	if err != nil {
		return nil, err
	}
	if len(res.Entries) == 0 {
		return nil, errors.New("rootDSE search returned no entry")
	}
	return res.Entries[0], nil
}

// loadRootDSE reads the naming contexts the domain controller hosts. The
// schema and configuration partitions hang off the forest root, so their
// names cannot be derived from the configured base DN.
func (ad *ActiveDirectoryInstance) loadRootDSE() error {
	entry, err := ad.readRootDSE(
		"defaultNamingContext", "schemaNamingContext", "configurationNamingContext",
		"namingContexts", "dsServiceName",
	)
	if err != nil {
		return err
	}

	ad.RootDSE = RootDSE{
		DefaultNamingContext:       entry.GetAttributeValue("defaultNamingContext"),
		SchemaNamingContext:        entry.GetAttributeValue("schemaNamingContext"),
		ConfigurationNamingContext: entry.GetAttributeValue("configurationNamingContext"),
		NamingContexts:             entry.GetAttributeValues("namingContexts"),
		DSServiceName:              entry.GetAttributeValue("dsServiceName"),
	}
	if ad.RootDSE.DefaultNamingContext == "" || ad.RootDSE.SchemaNamingContext == "" {
		return errors.New("rootDSE did not return defaultNamingContext and schemaNamingContext")
	}
	return nil
}

// loadSchema loads attributeSchema objects from the schema partition into
// the registry. It can be called again to pick up schema changes.
// ListObjectGUIDs passes the objectGUID of every live object under baseDN to
// handle, one page at a time. Deleted objects are not included.
//
// Some objects can be listed but not read, such as CN=NTDS Quotas, and come
// back without an objectGUID. Their distinguished names are passed as
// unreadable, so the caller knows they exist.
func (ad *ActiveDirectoryInstance) ListObjectGUIDs(baseDN string, handle func(guids []uuid.UUID, unreadable []string) error) error {
	req := ldap.NewSearchRequest(
		baseDN,
		ldap.ScopeWholeSubtree,
		ldap.NeverDerefAliases,
		0, 0, false,
		"(objectClass=*)",
		[]string{"objectGUID"},
		nil,
	)
	return ad.searchPaged(req, func(entries []*ldap.Entry) error {
		guids := make([]uuid.UUID, 0, len(entries))
		var unreadable []string
		for _, entry := range entries {
			guid, err := transformers.ADGuidToUUID(entry.GetRawAttributeValue("objectGUID"))
			if err != nil {
				unreadable = append(unreadable, entry.DN)
				continue
			}
			guids = append(guids, guid)
		}
		return handle(guids, unreadable)
	})
}

// ReloadSchema reads the attribute schema again, picking up attributes that
// were added or changed since startup.
func (ad *ActiveDirectoryInstance) ReloadSchema() error {
	return ad.loadSchema()
}

func (ad *ActiveDirectoryInstance) loadSchema() error {
	req := ldap.NewSearchRequest(
		ad.RootDSE.SchemaNamingContext,
		ldap.ScopeWholeSubtree,
		ldap.NeverDerefAliases,
		0, 0, false,
		"(objectClass=attributeSchema)",
		[]string{"objectGUID", "cn", "lDAPDisplayName", "attributeID", "attributeSyntax", "oMSyntax", "isSingleValued"},
		nil,
	)

	return ad.searchPaged(req, func(entries []*ldap.Entry) error {
		for _, entry := range entries {
			if err := ad.registerAttributeSchema(entry); err != nil {
				return err
			}
		}
		return nil
	})
}

func (ad *ActiveDirectoryInstance) registerAttributeSchema(entry *ldap.Entry) error {
	objectGUID, err := transformers.ADGuidToUUID(entry.GetRawAttributeValue("objectGUID"))
	if err != nil {
		return fmt.Errorf("failed to parse objectGUID of %s: %w", entry.DN, err)
	}

	ldapDisplayName := entry.GetAttributeValue("lDAPDisplayName")
	attributeSyntax := entry.GetAttributeValue("attributeSyntax")
	oMSyntax := entry.GetAttributeValue("oMSyntax")
	isSingleValued := entry.GetAttributeValue("isSingleValued")

	if isSingleValued != "TRUE" && isSingleValued != "FALSE" {
		return fmt.Errorf("invalid isSingleValued value for %s: %q", ldapDisplayName, isSingleValued)
	}

	fieldType, err := ad.SchemaRegistry.Lookup(attributeSyntax, oMSyntax, ldapDisplayName)
	if err != nil {
		return fmt.Errorf("error mapping schema to types: %w", err)
	}

	ad.SchemaRegistry.RegisterAttributeSchema(&schema.AttributeSchema{
		ObjectGUID:              objectGUID,
		AttributeName:           entry.GetAttributeValue("cn"),
		AttributeLDAPName:       ldapDisplayName,
		AttributeID:             entry.GetAttributeValue("attributeID"),
		AttributeSyntax:         attributeSyntax,
		AttributeOMSyntax:       oMSyntax,
		AttributeFieldType:      *fieldType,
		AttributeIsSingleValued: isSingleValued == "TRUE",
	})
	return nil
}

// FetchHighestUSN returns the highest committed USN of the domain controller.
func (ad *ActiveDirectoryInstance) FetchHighestUSN() (int64, error) {
	entry, err := ad.readRootDSE("highestCommittedUSN")
	if err != nil {
		return 0, fmt.Errorf("failed to fetch highestCommittedUSN from rootDSE: %w", err)
	}
	value := entry.GetAttributeValue("highestCommittedUSN")
	if value == "" {
		return 0, errors.New("highestCommittedUSN not found in rootDSE")
	}
	usn, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("error converting highestCommittedUSN %q: %w", value, err)
	}
	return usn, nil
}

// FetchInvocationID returns the invocation ID of the domain controller's
// directory service. It changes when the domain controller is restored from
// a backup, which invalidates USNs recorded before the restore.
func (ad *ActiveDirectoryInstance) FetchInvocationID() (uuid.UUID, error) {
	if ad.RootDSE.DSServiceName == "" {
		return uuid.Nil, errors.New("rootDSE did not return dsServiceName")
	}
	req := ldap.NewSearchRequest(
		ad.RootDSE.DSServiceName,
		ldap.ScopeBaseObject,
		ldap.NeverDerefAliases,
		0, 0, false,
		"(objectClass=*)",
		[]string{"invocationId"},
		nil,
	)
	res, err := ad.client.Search(req)
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to read invocationId: %w", err)
	}
	if len(res.Entries) == 0 {
		return uuid.Nil, fmt.Errorf("no entry found for %s", ad.RootDSE.DSServiceName)
	}
	id, err := transformers.ADGuidToUUID(res.Entries[0].GetRawAttributeValue("invocationId"))
	if err != nil {
		return uuid.Nil, fmt.Errorf("failed to parse invocationId: %w", err)
	}
	return id, nil
}

// fetchDomainGUID reads the objectGUID of the domain's naming context head,
// which identifies the domain in the database.
func (ad *ActiveDirectoryInstance) fetchDomainGUID() error {
	req := ldap.NewSearchRequest(
		ad.RootDSE.DefaultNamingContext,
		ldap.ScopeBaseObject,
		ldap.NeverDerefAliases,
		0, 0, false,
		"(objectClass=*)",
		[]string{"objectGUID"},
		nil,
	)
	res, err := ad.client.Search(req)
	if err != nil {
		return fmt.Errorf("failed to read %s: %w", ad.RootDSE.DefaultNamingContext, err)
	}
	if len(res.Entries) == 0 {
		return fmt.Errorf("no entry found for %s", ad.RootDSE.DefaultNamingContext)
	}

	adObject, err := ad.parser.parseEntry(res.Entries[0])
	if err != nil {
		return fmt.Errorf("failed to parse %s: %w", ad.RootDSE.DefaultNamingContext, err)
	}
	if adObject.ObjectGUID == uuid.Nil {
		return fmt.Errorf("%s has no objectGUID", ad.RootDSE.DefaultNamingContext)
	}

	ad.DomainId = adObject.ObjectGUID
	slog.Info("resolved domain", "naming_context", ad.RootDSE.DefaultNamingContext, "guid", adObject.ObjectGUID.String())
	return nil
}

// Security descriptor parts selectable with the LDAP_SERVER_SD_FLAGS control
// (MS-ADTS 3.1.1.3.4.1.11).
const (
	sdFlagOwner int32 = 0x1
	sdFlagGroup int32 = 0x2
	sdFlagDACL  int32 = 0x4
)

// SearchChanges finds the objects under baseDN, live or deleted, whose
// uSNChanged lies in [fromUSN, toUSN], and passes them to handle one page at
// a time. Every attribute is requested.
func (ad *ActiveDirectoryInstance) SearchChanges(
	baseDN string, fromUSN, toUSN int64, handle func(entries []*ldap.Entry) error,
) error {
	filter := ldaphelpers.And(
		ldaphelpers.Or(
			ldaphelpers.Eq("objectCategory", "*"), // Live objects
			ldaphelpers.Eq("isDeleted", "TRUE"),   // Deleted objects
		),
		ldaphelpers.Ge("uSNChanged", fromUSN),
		ldaphelpers.Le("uSNChanged", toUSN),
	).String()
	slog.Debug("searching for changes", "base", baseDN, "filter", filter)

	// Request the owner, group and DACL parts of nTSecurityDescriptor. Leaving
	// the flags at zero asks for the SACL as well, which needs
	// SeSecurityPrivilege; without it AD omits the whole attribute.
	sdFlagsControl := ldap.NewControlMicrosoftSDFlags()
	sdFlagsControl.ControlValue = sdFlagOwner | sdFlagGroup | sdFlagDACL

	req := ldap.NewSearchRequest(
		baseDN,
		ldap.ScopeWholeSubtree,
		ldap.NeverDerefAliases,
		0, 0, false,
		filter,
		[]string{}, // Fetch all attributes
		[]ldap.Control{sdFlagsControl, ldap.NewControlMicrosoftShowDeleted()},
	)
	return ad.searchPaged(req, func(entries []*ldap.Entry) error {
		// Attributes with more values than the server returns at once come
		// back partially; fetch the rest before the entries are parsed.
		for _, entry := range entries {
			if err := expandRangedAttributes(entry, ad.fetchRange); err != nil {
				return fmt.Errorf("range retrieval for %s: %w", entry.DN, err)
			}
		}
		return handle(entries)
	})
}

// searchPaged runs req with the paged results control and passes each page
// of entries to handle. A connection lost part-way fails the whole search,
// because a paging cookie does not survive a reconnect.
func (ad *ActiveDirectoryInstance) searchPaged(req *ldap.SearchRequest, handle func(entries []*ldap.Entry) error) error {
	pageSize := ad.PageSize
	if pageSize == 0 {
		pageSize = 1000
	}
	pageControl := ldap.NewControlPaging(pageSize)
	req.Controls = append(req.Controls, pageControl)

	for {
		res, err := ad.client.Search(req)
		if err != nil {
			return fmt.Errorf("LDAP search failed: %w", err)
		}

		if err := handle(res.Entries); err != nil {
			return err
		}

		returned, ok := ldap.FindControl(res.Controls, ldap.ControlTypePaging).(*ldap.ControlPaging)
		if !ok || len(returned.Cookie) == 0 {
			return nil // No more pages
		}
		pageControl.SetCookie(returned.Cookie)
	}
}

// ParseEntries converts LDAP entries to ActiveDirectoryObjects.
func (ad *ActiveDirectoryInstance) ParseEntries(entries []*ldap.Entry) []*ParseResult {
	return ad.parser.ParseEntries(entries)
}

func (obj *ActiveDirectoryObject) GetNormalizedAttribute(attrName string) (string, bool) {
	attr, ok := obj.AttributeValues[attrName]
	if !ok || attr == nil || attr.NormalizedValue == nil {
		return "", false
	}
	val, err := attr.NormalizedValue.AsString()
	if err != nil {
		return "", false
	}
	return val, true
}
