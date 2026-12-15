package ldaphelpers

import (
	"f0oster/adspy/activedirectory/schema"
	"f0oster/adspy/activedirectory/schema/accessors"
	"f0oster/adspy/activedirectory/transformers"
	"fmt"
	"log"
	"sync"

	"github.com/go-ldap/ldap/v3"
)

// warned holds the attributes a normalization warning has been logged for,
// so that each is reported once and not for every object on every poll.
var warned sync.Map

func warnOnce(attrName, format string, args ...any) {
	if _, seen := warned.LoadOrStore(attrName, struct{}{}); !seen {
		log.Printf(format, args...)
	}
}

func ParseAttribute(
	attr *ldap.EntryAttribute,
	attributeSchema schema.AttributeSchema,
) (*schema.AttributeValue, error) {
	byteValues := attr.ByteValues

	fieldType := attributeSchema.AttributeFieldType
	if fieldType.Normalizer == nil {
		return nil, fmt.Errorf("normalizer not defined for attribute %s", attributeSchema.AttributeLDAPName)
	}

	// --- Normalize ---
	// A value is never dropped: if it cannot be normalized, or a text syntax
	// turns out to hold binary data, it is stored as tagged base64 instead
	// (see transformers.Base64Tag).
	normalizedStrings, normErr := fieldType.Normalizer.Normalize(byteValues)
	if normErr != nil {
		warnOnce(attr.Name, "Could not normalize %s (%s), storing it base64-encoded: %v",
			attr.Name, fieldType.SyntaxName, normErr)
		normalizedStrings = transformers.EncodeBase64Tagged(byteValues)
	} else if _, isText := fieldType.Normalizer.(transformers.SimpleStringFormatter); isText && !transformers.IsText(byteValues) {
		warnOnce(attr.Name, "%s (%s) is mapped as text but holds binary data, storing it base64-encoded",
			attr.Name, fieldType.SyntaxName)
	}
	normalized := &accessors.NormalizedValue{Values: normalizedStrings}

	/*
		log.Printf("%s %v (%s / %s / %s / SingleValued: %v): %s",

			attr.Name,
			normalizedStrings,
			attributeSchema.AttributeFieldType.SyntaxName,
			attributeSchema.AttributeSyntax,
			attributeSchema.AttributeOMSyntax,
			attributeSchema.AttributeIsSingleValued,
			attributeSchema.AttributeFieldType.GoType.String(),
		)
	*/
	// --- Interpret ---
	interpreted := &accessors.InterpretedValue{}
	interpretedVal, interpErr := fieldType.Interpreter.Interpret(byteValues)
	if interpErr != nil {
		// log.Printf("Failed to interpret %s: %v", attr.Name, interpErr)
	} else {
		switch v := interpretedVal.(type) {
		case []interface{}:
			interpreted.Values = v
		default:
			interpreted.Values = []interface{}{v} // wrap the result in a slice
		}
	}

	return schema.NewAttributeValue(
		attr.Name,
		normalized,
		interpreted,
		attr.Values,
		attr.ByteValues,
		&attributeSchema,
	), nil
}
