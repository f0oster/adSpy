package transformers

import (
	"encoding/base64"
	"reflect"
	"testing"
)

// S-1-5-21-1-2-3-500
var testSID = []byte{
	1, 5, 0, 0, 0, 0, 0, 5,
	21, 0, 0, 0,
	1, 0, 0, 0,
	2, 0, 0, 0,
	3, 0, 0, 0,
	0xF4, 0x01, 0, 0,
}

func TestSimpleStringFormatter_Text(t *testing.T) {
	got, err := SimpleStringFormatter{}.Normalize([][]byte{[]byte("alice"), []byte("b\u00f6b")})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{"alice", "b\u00f6b"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestSimpleStringFormatter_BinaryIsKeptAsBase64(t *testing.T) {
	binary := []byte{0xff, 0xfe, 0x00, 0x01}
	text := []byte("text")

	got, err := SimpleStringFormatter{}.Normalize([][]byte{text, binary})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// One binary value means the whole attribute is encoded, so its values
	// are never a mix of plain text and base64.
	want := []string{
		base64.StdEncoding.EncodeToString(text),
		base64.StdEncoding.EncodeToString(binary),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestSIDFormatter(t *testing.T) {
	got, err := SIDFormatter{}.Normalize([][]byte{testSID})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{"S-1-5-21-1-2-3-500"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestSIDFormatter_MalformedIsKeptAsBase64(t *testing.T) {
	malformed := []byte{1, 5, 0}

	got, err := SIDFormatter{}.Normalize([][]byte{testSID, malformed})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := []string{"S-1-5-21-1-2-3-500", base64.StdEncoding.EncodeToString(malformed)}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestBase64Formatter(t *testing.T) {
	blob := []byte{0x00, 0x9c, 0xff}
	got, err := Base64Formatter{}.Normalize([][]byte{blob})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := []string{base64.StdEncoding.EncodeToString(blob)}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
