package schema_test

import (
	"reflect"
	"testing"
	"time"

	"f0oster/adspy/activedirectory/schema"
	"f0oster/adspy/activedirectory/transformers"

	"github.com/f0oster/gontsd"
	"github.com/google/uuid"
)

func TestSchemaRegistry_Lookup_BuiltIn(t *testing.T) {
	r := schema.NewSchemaRegistry()

	type testCase struct {
		attributeSyntax string
		oMSyntax        string
		ldapName        string
		expectedType    reflect.Type
		expectedSyntax  string
	}

	tests := []testCase{
		{"2.5.5.8", "1", "someBoolean", reflect.TypeOf(true), "Boolean"},
		{"2.5.5.9", "2", "someInteger", reflect.TypeOf(int(0)), "Integer"},
		{"2.5.5.16", "65", "uSNChanged", reflect.TypeOf(int64(0)), "Large Integer"},
		{"2.5.5.16", "65", "msDS-SomeCounter", reflect.TypeOf(int64(0)), "Large Integer"},
		{"2.5.5.16", "65", "pwdLastSet", reflect.TypeOf((*time.Time)(nil)), "Large Integer (FILETIME)"},
		{"2.5.5.16", "65", "maxPwdAge", reflect.TypeOf(int64(0)), "Large Integer (interval)"},
		{"2.5.5.15", "66", "ntSecurityDescriptor", reflect.TypeOf(&gontsd.SecurityDescriptor{}), "NT-Sec-Desc"},
	}

	for _, test := range tests {
		fieldType, err := r.Lookup(test.attributeSyntax, test.oMSyntax, test.ldapName)
		if err != nil {
			t.Fatalf("Lookup failed for %s/%s: %v", test.attributeSyntax, test.oMSyntax, err)
		}
		if fieldType.GoType != test.expectedType {
			t.Errorf("Unexpected GoType for %s: got %v, want %v", test.ldapName, fieldType.GoType, test.expectedType)
		}
		if fieldType.SyntaxName != test.expectedSyntax {
			t.Errorf("Unexpected SyntaxName for %s: got %s, want %s", test.ldapName, fieldType.SyntaxName, test.expectedSyntax)
		}
	}
}

func TestSchemaRegistry_Lookup_Override(t *testing.T) {
	r := schema.NewSchemaRegistry()

	fieldType, err := r.Lookup("", "", "objectGUID")
	if err != nil {
		t.Fatalf("Expected override for objectGUID, got error: %v", err)
	}
	if fieldType.GoType != reflect.TypeOf([]uuid.UUID{}) {
		t.Errorf("Unexpected GoType for objectGUID: got %v", fieldType.GoType)
	}
	if _, ok := fieldType.Normalizer.(transformers.ADGuidFormatter); !ok {
		t.Errorf("objectGUID Normalizer is not ADGuidFormatter")
	}
	if _, ok := fieldType.Interpreter.(transformers.ADGuidFormatter); !ok {
		t.Errorf("objectGUID Interpreter is not ADGuidFormatter")
	}
}

func TestSchemaRegistry_Lookup_BinarySyntaxes(t *testing.T) {
	r := schema.NewSchemaRegistry()

	// Every SID-syntax attribute is decoded as a SID, not only objectSid.
	for _, name := range []string{"objectSid", "sIDHistory", "securityIdentifier", "tokenGroups"} {
		fieldType, err := r.Lookup("2.5.5.17", "4", name)
		if err != nil {
			t.Fatalf("Lookup failed for %s: %v", name, err)
		}
		if _, ok := fieldType.Normalizer.(transformers.SIDFormatter); !ok {
			t.Errorf("%s Normalizer is %T, want SIDFormatter", name, fieldType.Normalizer)
		}
	}

	// Replica-Link attributes (repsFrom, repsTo) are binary.
	fieldType, err := r.Lookup("2.5.5.10", "127", "repsFrom")
	if err != nil {
		t.Fatalf("Lookup failed for repsFrom: %v", err)
	}
	if _, ok := fieldType.Normalizer.(transformers.Base64Formatter); !ok {
		t.Errorf("repsFrom Normalizer is %T, want Base64Formatter", fieldType.Normalizer)
	}
}

// An attribute whose syntax is not mapped stops the schema from loading, so
// every syntax in MS-ADTS, "LDAP Representations", has to be. Where two
// syntaxes share their identifiers, the sample is tried for both.
func TestSchemaRegistry_MapsEverySyntax(t *testing.T) {
	r := schema.NewSchemaRegistry()

	sid := string([]byte{1, 1, 0, 0, 0, 0, 0, 5, 18, 0, 0, 0})
	binary := string([]byte{0x00, 0x9c, 0xff})
	for _, c := range []struct {
		name, attributeSyntax, oMSyntax string
		value, want                     string
	}{
		{"Boolean", "2.5.5.8", "1", "TRUE", "TRUE"},
		{"Enumeration", "2.5.5.9", "10", "3", "3"},
		{"Integer", "2.5.5.9", "2", "-12", "-12"},
		{"LargeInteger", "2.5.5.16", "65", "9007199254740993", "9007199254740993"},
		{"Object(Access-Point)", "2.5.5.14", "127", "addr#X500:CN=a,DC=x", "addr#X500:CN=a,DC=x"},
		{"Object(DN-String)", "2.5.5.14", "127", "S:2:ab:CN=a,DC=x", "S:2:ab:CN=a,DC=x"},
		{"Object(OR-Name)", "2.5.5.7", "127", "CN=a,DC=x", "CN=a,DC=x"},
		{"Object(DN-Binary)", "2.5.5.7", "127", "B:4:0A0B:CN=a,DC=x", "B:4:0A0B:CN=a,DC=x"},
		{"Object(DS-DN)", "2.5.5.1", "127", "CN=a,DC=x", "CN=a,DC=x"},
		{"Object(Presentation-Address)", "2.5.5.13", "127", "ncacn_ip_tcp:host", "ncacn_ip_tcp:host"},
		{"Object(Replica-Link)", "2.5.5.10", "127", binary, "AJz/"},
		{"String(Case)", "2.5.5.3", "27", "MixedCase", "MixedCase"},
		{"String(IA5)", "2.5.5.5", "22", "text", "text"},
		{"String(NT-Sec-Desc)", "2.5.5.15", "66", binary, "AJz/"},
		{"String(Numeric)", "2.5.5.6", "18", "0123", "0123"},
		{"String(Object-Identifier)", "2.5.5.2", "6", "1.2.840.113556.1.4.1", "1.2.840.113556.1.4.1"},
		{"String(Octet)", "2.5.5.10", "4", binary, "AJz/"},
		{"String(Printable)", "2.5.5.5", "19", "text", "text"},
		{"String(Sid)", "2.5.5.17", "4", sid, "S-1-5-18"},
		{"String(Teletex)", "2.5.5.4", "20", "text", "text"},
		{"String(Unicode)", "2.5.5.12", "64", "b\u00f6b", "b\u00f6b"},
		{"String(UTC-Time)", "2.5.5.11", "23", "240115093000Z", "240115093000Z"},
		{"String(Generalized-Time)", "2.5.5.11", "24", "20240115093000.0Z", "2024-01-15T09:30:00Z"},
	} {
		fieldType, err := r.Lookup(c.attributeSyntax, c.oMSyntax, "someAttribute")
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		got, err := fieldType.Normalizer.Normalize([][]byte{[]byte(c.value)})
		if err != nil || len(got) != 1 || got[0] != c.want {
			t.Errorf("%s: normalized to %q, %v; want %q", c.name, got, err, c.want)
		}
	}
}

func TestSchemaRegistry_UnknownMapping(t *testing.T) {
	r := schema.NewSchemaRegistry()

	_, err := r.Lookup("2.5.5.99", "999", "nonExistent")
	if err == nil {
		t.Errorf("Expected error for unknown mapping, got nil")
	}
}

func TestSchemaRegistry_GetAttributeSchema(t *testing.T) {
	r := schema.NewSchemaRegistry()

	schemaEntry := &schema.AttributeSchema{AttributeLDAPName: "testAttribute"}
	r.RegisterAttributeSchema(schemaEntry)

	fetched, ok := r.GetAttributeSchema("testAttribute")
	if !ok {
		t.Fatal("Expected attribute schema to be found")
	}
	if fetched != schemaEntry {
		t.Error("Fetched schema does not match registered one")
	}
}

func TestSchemaRegistry_OverrideAttribute(t *testing.T) {
	r := schema.NewSchemaRegistry()

	override := &schema.AttributeFieldType{
		GoType:      reflect.TypeOf(""),
		SyntaxName:  "OverrideTest",
		Normalizer:  transformers.SimpleStringFormatter{},
		Interpreter: transformers.SimpleStringFormatter{},
	}

	r.OverrideAttribute("customAttribute", override)

	resolved, err := r.Lookup("", "", "customAttribute")
	if err != nil {
		t.Fatalf("OverrideAttribute failed: %v", err)
	}
	if resolved.SyntaxName != "OverrideTest" {
		t.Errorf("Expected OverrideTest, got %s", resolved.SyntaxName)
	}
}

func TestSchemaRegistry_AttributeNotFound(t *testing.T) {
	r := schema.NewSchemaRegistry()

	_, ok := r.GetAttributeSchema("notRegistered")
	if ok {
		t.Errorf("Expected false for unregistered attribute schema, got true")
	}
}
