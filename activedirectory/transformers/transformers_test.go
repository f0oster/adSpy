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
		Base64Tag + base64.StdEncoding.EncodeToString(text),
		Base64Tag + base64.StdEncoding.EncodeToString(binary),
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
	want := []string{"S-1-5-21-1-2-3-500", Base64Tag + base64.StdEncoding.EncodeToString(malformed)}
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

func normalize(t *testing.T, n Normalizer, values ...string) []string {
	t.Helper()
	raw := make([][]byte, len(values))
	for i, v := range values {
		raw[i] = []byte(v)
	}
	got, err := n.Normalize(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return got
}

func TestADFiletimeFormatter(t *testing.T) {
	got := normalize(t, ADFiletimeFormatter{},
		"133485408000000000",  // 2024-01-01T00:00:00Z
		"0",                   // not set
		"9223372036854775807", // never
	)
	want := []string{"2024-01-01T00:00:00Z", "0", "never"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestADFiletimeFormatter_RejectsNonNumbers(t *testing.T) {
	if _, err := (ADFiletimeFormatter{}).Normalize([][]byte{[]byte("abc")}); err == nil {
		t.Error("expected an error for a non-numeric value")
	}
}

func TestADIntervalFormatter(t *testing.T) {
	got := normalize(t, ADIntervalFormatter{},
		"-36288000000000",      // 42 days (default maxPwdAge)
		"-18000000000",         // 30 minutes (default lockoutDuration)
		"-54000000000",         // 1 hour 30 minutes
		"0",                    // none
		"-9223372036854775808", // never
	)
	want := []string{"42d", "30m", "1h30m", "0", "never"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestLDAPTimeFormatter(t *testing.T) {
	got := normalize(t, LDAPTimeFormatter{Layout: "20060102150405.0Z"}, "20240115093000.0Z")
	want := []string{"2024-01-15T09:30:00Z"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestADGuidToUUID(t *testing.T) {
	// The first three fields are little-endian in the directory.
	raw := []byte{0x04, 0x03, 0x02, 0x01, 0x06, 0x05, 0x08, 0x07, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f, 0x10}
	got, err := ADGuidToUUID(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := "01020304-0506-0708-090a-0b0c0d0e0f10"; got.String() != want {
		t.Errorf("got %s, want %s", got, want)
	}
	if _, err := ADGuidToUUID(raw[:8]); err == nil {
		t.Error("expected an error for a short GUID")
	}
}
