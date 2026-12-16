package schema

import (
	"fmt"
	"reflect"
	"time"

	"f0oster/adspy/activedirectory/transformers"

	"github.com/f0oster/gontsd"
	"github.com/google/uuid"
)

type SchemaRegistry struct {
	attributeSchemas map[string]*AttributeSchema
	typeMap          map[string]map[string]*AttributeFieldType // syntax -> omsyntax
	attributeHooks   map[string]*AttributeFieldType            // ldapDisplayName -> handler
}

func NewSchemaRegistry() *SchemaRegistry {
	r := &SchemaRegistry{
		typeMap:          make(map[string]map[string]*AttributeFieldType),
		attributeHooks:   make(map[string]*AttributeFieldType),
		attributeSchemas: make(map[string]*AttributeSchema),
	}
	r.init()
	return r
}

func (r *SchemaRegistry) Register(attributeSyntax, oMSyntax string, goType reflect.Type, normalizer transformers.Normalizer, interpreter transformers.Interpreter, syntaxName string) {
	if _, ok := r.typeMap[attributeSyntax]; !ok {
		r.typeMap[attributeSyntax] = make(map[string]*AttributeFieldType)
	}
	r.typeMap[attributeSyntax][oMSyntax] = &AttributeFieldType{
		GoType:      goType,
		SyntaxName:  syntaxName,
		Normalizer:  normalizer,
		Interpreter: interpreter,
	}
}

func (r *SchemaRegistry) OverrideAttribute(ldapName string, fieldType *AttributeFieldType) {
	r.attributeHooks[ldapName] = fieldType
}

func (r *SchemaRegistry) Lookup(attributeSyntax, oMSyntax, ldapName string) (*AttributeFieldType, error) {
	if ft, ok := r.attributeHooks[ldapName]; ok {
		return ft, nil
	}
	if omMap, ok := r.typeMap[attributeSyntax]; ok {
		if ft, ok := omMap[oMSyntax]; ok {
			return ft, nil
		}
	}
	return nil, fmt.Errorf("no type mapping for syntax=%s oMSyntax=%s ldapName=%s", attributeSyntax, oMSyntax, ldapName)
}

func (r *SchemaRegistry) GetAttributeSchema(ldapName string) (*AttributeSchema, bool) {
	schema, ok := r.attributeSchemas[ldapName]
	return schema, ok
}

func (r *SchemaRegistry) RegisterAttributeSchema(schema *AttributeSchema) {
	r.attributeSchemas[schema.AttributeLDAPName] = schema
}

func (r *SchemaRegistry) GetAllSchemas() []*AttributeSchema {
	schemas := make([]*AttributeSchema, 0, len(r.attributeSchemas))
	for _, schema := range r.attributeSchemas {
		schemas = append(schemas, schema)
	}
	return schemas
}

// registerSchemaSyntax maps every attribute syntax Active Directory has. The
// set is fixed: a schema can add attributes, but not syntaxes. See MS-ADTS,
// "LDAP Representations":
// https://learn.microsoft.com/openspecs/windows_protocols/ms-adts/7cda533e-d7a4-4aec-a517-91d02ff4a1aa
func (r *SchemaRegistry) registerSchemaSyntax() {
	// Boolean
	r.Register("2.5.5.8", "1", reflect.TypeOf(true), transformers.SimpleStringFormatter{}, transformers.SimpleStringFormatter{}, "Boolean")

	// Integer types
	r.Register("2.5.5.9", "2", reflect.TypeOf(int(0)), transformers.SimpleStringFormatter{}, transformers.SimpleStringFormatter{}, "Integer")
	r.Register("2.5.5.9", "10", reflect.TypeOf(int(0)), transformers.SimpleStringFormatter{}, transformers.SimpleStringFormatter{}, "Enumeration")

	// Large Integer. A plain 64-bit number unless the attribute is known to
	// hold a time or an interval; see registerAttributeOverrides.
	r.Register("2.5.5.16", "65", reflect.TypeOf(int64(0)), transformers.SimpleStringFormatter{}, transformers.SimpleStringFormatter{}, "Large Integer")

	// String representations
	r.Register("2.5.5.13", "127", reflect.TypeOf(""), transformers.SimpleStringFormatter{}, transformers.SimpleStringFormatter{}, "Presentation Address")
	r.Register("2.5.5.14", "127", reflect.TypeOf(""), transformers.SimpleStringFormatter{}, transformers.SimpleStringFormatter{}, "Access Point / DN-String")
	r.Register("2.5.5.7", "127", reflect.TypeOf(""), transformers.SimpleStringFormatter{}, transformers.SimpleStringFormatter{}, "DN-Binary / OR-Name")
	r.Register("2.5.5.1", "127", reflect.TypeOf(""), transformers.SimpleStringFormatter{}, transformers.SimpleStringFormatter{}, "DS-DN")
	r.Register("2.5.5.5", "19", reflect.TypeOf(""), transformers.SimpleStringFormatter{}, transformers.SimpleStringFormatter{}, "Printable String")
	r.Register("2.5.5.5", "22", reflect.TypeOf(""), transformers.SimpleStringFormatter{}, transformers.SimpleStringFormatter{}, "IA5 String")
	r.Register("2.5.5.6", "18", reflect.TypeOf(""), transformers.SimpleStringFormatter{}, transformers.SimpleStringFormatter{}, "Numeric String")
	r.Register("2.5.5.2", "6", reflect.TypeOf(""), transformers.SimpleStringFormatter{}, transformers.SimpleStringFormatter{}, "Object Identifier")
	r.Register("2.5.5.3", "27", reflect.TypeOf(""), transformers.SimpleStringFormatter{}, transformers.SimpleStringFormatter{}, "Case-Sensitive String")
	r.Register("2.5.5.4", "20", reflect.TypeOf(""), transformers.SimpleStringFormatter{}, transformers.SimpleStringFormatter{}, "Teletex String")
	r.Register("2.5.5.12", "64", reflect.TypeOf(""), transformers.SimpleStringFormatter{}, transformers.SimpleStringFormatter{}, "Unicode String")

	// Octet / Binary blobs
	r.Register("2.5.5.10", "4", reflect.TypeOf([]byte{}), transformers.Base64Formatter{}, transformers.SimpleStringFormatter{}, "Octet String")
	r.Register("2.5.5.10", "127", reflect.TypeOf([]byte{}), transformers.Base64Formatter{}, transformers.Base64Formatter{}, "Replica-Link")

	// Time
	r.Register("2.5.5.11", "23", reflect.TypeOf(""), transformers.SimpleStringFormatter{}, transformers.SimpleStringFormatter{}, "UTC-Time") // kept as string
	r.Register("2.5.5.11", "24", reflect.TypeOf(time.Time{}), transformers.LDAPTimeFormatter{
		Layout: "20060102150405.0Z",
	}, transformers.SimpleStringFormatter{}, "Generalized-Time")

	// Security descriptor and SID
	r.Register("2.5.5.15", "66", reflect.TypeOf(&gontsd.SecurityDescriptor{}), transformers.NTSecurityDescriptorFormatter{}, transformers.NTSecurityDescriptorFormatter{}, "NT-Sec-Desc")
	r.Register("2.5.5.17", "4", reflect.TypeOf(""), transformers.SIDFormatter{}, transformers.SIDFormatter{}, "SID")
}

// filetimeAttributes are the Large Integer attributes that hold a point in
// time as a FILETIME.
var filetimeAttributes = []string{
	"accountExpires",
	"badPasswordTime",
	"creationTime",
	"lastLogoff",
	"lastLogon",
	"lastLogonTimestamp",
	"lastSetTime",
	"lockoutTime",
	"ms-Mcs-AdmPwdExpirationTime",
	"msDS-ApproximateLastLogonTimeStamp",
	"msDS-Cached-Membership-Time-Stamp",
	"msDS-LastFailedInteractiveLogonTime",
	"msDS-LastSuccessfulInteractiveLogonTime",
	"msDS-UserPasswordExpiryTimeComputed",
	"msLAPS-PasswordExpirationTime",
	"priorSetTime",
	"pwdLastSet",
}

// intervalAttributes are the Large Integer attributes that hold a length of
// time as a negative count of 100-nanosecond intervals.
var intervalAttributes = []string{
	"forceLogoff",
	"lockOutObservationWindow",
	"lockoutDuration",
	"maxPwdAge",
	"minPwdAge",
	"msDS-LockoutDuration",
	"msDS-LockoutObservationWindow",
	"msDS-MaximumPasswordAge",
	"msDS-MinimumPasswordAge",
}

func (r *SchemaRegistry) registerAttributeOverrides() {
	for _, name := range filetimeAttributes {
		r.OverrideAttribute(name, &AttributeFieldType{
			GoType:      reflect.TypeOf((*time.Time)(nil)),
			SyntaxName:  "Large Integer (FILETIME)",
			Interpreter: transformers.ADFiletimeFormatter{},
			Normalizer:  transformers.ADFiletimeFormatter{},
		})
	}

	for _, name := range intervalAttributes {
		r.OverrideAttribute(name, &AttributeFieldType{
			GoType:      reflect.TypeOf(int64(0)),
			SyntaxName:  "Large Integer (interval)",
			Interpreter: transformers.ADIntervalFormatter{},
			Normalizer:  transformers.ADIntervalFormatter{},
		})
	}

	r.OverrideAttribute("objectGUID", &AttributeFieldType{
		GoType:      reflect.TypeOf([]uuid.UUID{}),
		SyntaxName:  "Octet String",
		Interpreter: transformers.ADGuidFormatter{},
		Normalizer:  transformers.ADGuidFormatter{},
	})
}

func (r *SchemaRegistry) init() {
	r.registerSchemaSyntax()
	r.registerAttributeOverrides()
}
