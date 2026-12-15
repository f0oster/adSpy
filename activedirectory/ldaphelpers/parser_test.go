package ldaphelpers

import (
	"encoding/base64"
	"errors"
	"reflect"
	"testing"

	"f0oster/adspy/activedirectory/schema"
	"f0oster/adspy/activedirectory/transformers"

	"github.com/go-ldap/ldap/v3"
)

type failingNormalizer struct{}

func (failingNormalizer) Normalize([][]byte) ([]string, error) {
	return nil, errors.New("cannot normalize")
}

func attributeSchema(name string, normalizer transformers.Normalizer) schema.AttributeSchema {
	return schema.AttributeSchema{
		AttributeLDAPName: name,
		AttributeFieldType: schema.AttributeFieldType{
			SyntaxName:  "Test",
			Normalizer:  normalizer,
			Interpreter: transformers.SimpleStringFormatter{},
		},
	}
}

func TestParseAttribute_NormalizerErrorKeepsValueAsBase64(t *testing.T) {
	raw := []byte{0x01, 0x02, 0xff}
	attr := &ldap.EntryAttribute{Name: "testFailing", ByteValues: [][]byte{raw}}

	parsed, err := ParseAttribute(attr, attributeSchema("testFailing", failingNormalizer{}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{transformers.Base64Tag + base64.StdEncoding.EncodeToString(raw)}
	if !reflect.DeepEqual(parsed.NormalizedValue.Values, want) {
		t.Errorf("got %v, want %v", parsed.NormalizedValue.Values, want)
	}
}

func TestParseAttribute_BinaryInTextSyntaxKeepsValue(t *testing.T) {
	raw := []byte{0xff, 0xfe, 0xfd}
	attr := &ldap.EntryAttribute{Name: "testBinaryText", ByteValues: [][]byte{raw}}

	parsed, err := ParseAttribute(attr, attributeSchema("testBinaryText", transformers.SimpleStringFormatter{}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{transformers.Base64Tag + base64.StdEncoding.EncodeToString(raw)}
	if !reflect.DeepEqual(parsed.NormalizedValue.Values, want) {
		t.Errorf("got %v, want %v", parsed.NormalizedValue.Values, want)
	}
}
