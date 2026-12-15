package transformers

import (
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/f0oster/gontsd"
	"github.com/google/uuid"
)

type Normalizer interface {
	Normalize(values [][]byte) ([]string, error) // always string
}

type Interpreter interface {
	Interpret(values [][]byte) (interface{}, error) // native Go types
}

type SimpleStringFormatter struct{}

func (t SimpleStringFormatter) Normalize(values [][]byte) ([]string, error) {
	return t.transform(values)
}

func (t SimpleStringFormatter) Interpret(values [][]byte) (interface{}, error) {
	return t.transform(values)
}

// transform returns the values as strings. If any value is not valid UTF-8
// the attribute holds binary data, and every value is stored as tagged
// base64 instead so that nothing is dropped. See IsText and Base64Tag.
func (t SimpleStringFormatter) transform(values [][]byte) ([]string, error) {
	if !IsText(values) {
		return EncodeBase64Tagged(values), nil
	}
	result := make([]string, len(values))
	for i, b := range values {
		result[i] = string(b)
	}
	return result, nil
}

// IsText reports whether every value is valid UTF-8.
func IsText(values [][]byte) bool {
	for _, b := range values {
		if !utf8.Valid(b) {
			return false
		}
	}
	return true
}

// Base64Tag prefixes a value that had to be stored as base64 even though its
// attribute is not a binary one: a text attribute that turned out to hold
// binary data, or a value its formatter could not read. The tag lets readers
// tell such a value apart from ordinary text.
//
// Attributes whose syntax is binary (octet strings, security descriptors)
// are always base64 and carry no tag.
const Base64Tag = "base64:"

// EncodeBase64Tagged returns each value base64-encoded and prefixed with
// Base64Tag.
func EncodeBase64Tagged(values [][]byte) []string {
	encoded := make([]string, len(values))
	for i, b := range values {
		encoded[i] = Base64Tag + base64.StdEncoding.EncodeToString(b)
	}
	return encoded
}

// EncodeBase64 returns each value base64-encoded.
func EncodeBase64(values [][]byte) []string {
	encoded := make([]string, len(values))
	for i, b := range values {
		encoded[i] = base64.StdEncoding.EncodeToString(b)
	}
	return encoded
}

type SIDFormatter struct{}

func (t SIDFormatter) Normalize(values [][]byte) ([]string, error) {
	return t.transform(values)
}

func (t SIDFormatter) Interpret(values [][]byte) (interface{}, error) {
	return t.transform(values)
}

func (t SIDFormatter) transform(values [][]byte) ([]string, error) {
	if len(values) == 0 {
		return nil, nil
	}

	// A value that is not a well-formed SID is kept as tagged base64 rather
	// than discarding the attribute.
	sids := make([]string, 0, len(values))
	for _, sidBytes := range values {
		sid, err := ConvertSIDToString(sidBytes)
		if err != nil {
			sid = Base64Tag + base64.StdEncoding.EncodeToString(sidBytes)
		}
		sids = append(sids, sid)
	}

	return sids, nil
}

type ADGuidFormatter struct{}

// adGuidToRFC4122Uuid converts a slice of Active Directory GUIDs (little-endian format)
// into RFC4122-compliant uuid.UUID instances.
func adGuidToRFC4122Uuid(values [][]byte) ([]uuid.UUID, error) {
	if len(values) == 0 {
		return nil, nil
	}

	result := make([]uuid.UUID, 0, len(values))
	for i, adGuid := range values {
		u, err := ADGuidToUUID(adGuid)
		if err != nil {
			return nil, fmt.Errorf("invalid GUID at index %d: %w", i, err)
		}
		result = append(result, u)
	}

	return result, nil
}

// ADGuidToUUID converts one Active Directory GUID, as stored in the directory
// (first three fields little-endian), to an RFC 4122 UUID.
func ADGuidToUUID(adGuid []byte) (uuid.UUID, error) {
	if len(adGuid) != 16 {
		return uuid.Nil, fmt.Errorf("expected 16 bytes, got %d", len(adGuid))
	}

	rfcBytes := make([]byte, 16)
	copy(rfcBytes, adGuid)

	rfcBytes[0], rfcBytes[1], rfcBytes[2], rfcBytes[3] = rfcBytes[3], rfcBytes[2], rfcBytes[1], rfcBytes[0]
	rfcBytes[4], rfcBytes[5] = rfcBytes[5], rfcBytes[4]
	rfcBytes[6], rfcBytes[7] = rfcBytes[7], rfcBytes[6]

	return uuid.FromBytes(rfcBytes)
}

func (t ADGuidFormatter) Normalize(values [][]byte) ([]string, error) {
	uuids, err := adGuidToRFC4122Uuid(values)
	if err != nil {
		return nil, err
	}

	result := make([]string, len(uuids))
	for i, u := range uuids {
		result[i] = u.String()
	}
	return result, nil
}

func (t ADGuidFormatter) Interpret(values [][]byte) (interface{}, error) {
	uuids, err := adGuidToRFC4122Uuid(values)
	if err != nil {
		return nil, err
	}

	result := make([]interface{}, len(uuids))
	for i, u := range uuids {
		result[i] = u
	}
	return result, nil
}

// ADFiletimeFormatter handles Large Integer attributes that hold a point in
// time as a FILETIME: the number of 100-nanosecond intervals since
// 1601-01-01 UTC. Only some Large Integer attributes are FILETIMEs, so this
// formatter is applied by attribute name, not by syntax.
//
// A time is normalized to RFC 3339. Two values have a special meaning and
// are kept as words: 0, which means "not set", and the largest value, which
// means "never".
type ADFiletimeFormatter struct{}

const (
	filetimeEpochOffset = 116444736000000000
	filetimeNever       = int64(9223372036854775807)

	// FiletimeNotSet and FiletimeNever are the normalized forms of the two
	// special FILETIME values.
	FiletimeNotSet = "0"
	FiletimeNever  = "never"
)

// filetimeToTime converts a FILETIME to a time. ok is false for the special
// values and for anything before the FILETIME epoch.
func filetimeToTime(ft int64) (t time.Time, ok bool) {
	if ft <= 0 || ft == filetimeNever {
		return time.Time{}, false
	}
	sinceUnix := ft - filetimeEpochOffset
	return time.Unix(sinceUnix/10_000_000, (sinceUnix%10_000_000)*100).UTC(), true
}

func (t ADFiletimeFormatter) Interpret(values [][]byte) (interface{}, error) {
	times := make([]*time.Time, len(values))
	for i, b := range values {
		ft, err := strconv.ParseInt(string(b), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid FILETIME integer: %w", err)
		}
		if parsed, ok := filetimeToTime(ft); ok {
			times[i] = &parsed
		}
	}
	return times, nil
}

func (t ADFiletimeFormatter) Normalize(values [][]byte) ([]string, error) {
	result := make([]string, len(values))
	for i, b := range values {
		ft, err := strconv.ParseInt(string(b), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid FILETIME integer: %w", err)
		}
		switch parsed, ok := filetimeToTime(ft); {
		case ok:
			result[i] = parsed.Format(time.RFC3339)
		case ft == 0:
			result[i] = FiletimeNotSet
		case ft == filetimeNever:
			result[i] = FiletimeNever
		default:
			result[i] = string(b) // negative: not a time, keep the number
		}
	}
	return result, nil
}

// ADIntervalFormatter handles Large Integer attributes that hold a length of
// time, such as maxPwdAge and lockoutDuration. The directory stores these as
// a negative count of 100-nanosecond intervals.
//
// An interval is normalized to days, hours, minutes and seconds, for example
// "42d" or "1h30m". The most negative value means "never" (for example, a
// password that never expires), and 0 is kept as "0".
type ADIntervalFormatter struct{}

const intervalNever = int64(-9223372036854775808)

func (t ADIntervalFormatter) Interpret(values [][]byte) (interface{}, error) {
	durations := make([]interface{}, len(values))
	for i, b := range values {
		raw, err := strconv.ParseInt(string(b), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid interval integer: %w", err)
		}
		durations[i] = raw
	}
	return durations, nil
}

func (t ADIntervalFormatter) Normalize(values [][]byte) ([]string, error) {
	result := make([]string, len(values))
	for i, b := range values {
		raw, err := strconv.ParseInt(string(b), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid interval integer: %w", err)
		}
		switch {
		case raw == intervalNever:
			result[i] = "never"
		case raw >= 0:
			result[i] = string(b) // 0, or not an interval: keep the number
		default:
			result[i] = formatInterval(-(raw / 10_000_000))
		}
	}
	return result, nil
}

// formatInterval renders a number of seconds as days, hours, minutes and
// seconds, leaving out the units that are zero.
func formatInterval(seconds int64) string {
	if seconds == 0 {
		return "0s"
	}
	var b strings.Builder
	for _, unit := range []struct {
		suffix  string
		seconds int64
	}{{"d", 86400}, {"h", 3600}, {"m", 60}, {"s", 1}} {
		if n := seconds / unit.seconds; n > 0 {
			fmt.Fprintf(&b, "%d%s", n, unit.suffix)
			seconds -= n * unit.seconds
		}
	}
	return b.String()
}

type NTSecurityDescriptorFormatter struct{}

func (t NTSecurityDescriptorFormatter) Interpret(values [][]byte) (interface{}, error) {

	if len(values) == 0 {
		return nil, fmt.Errorf("nTSecurityDescriptor has no value")
	}

	ntSecurityDescriptor, err := gontsd.Parse(values[0], nil)

	if err != nil {
		return nil, fmt.Errorf("failed to interpret nTSecurityDescriptor: %w", err)
	}

	return ntSecurityDescriptor, nil
}

func (t NTSecurityDescriptorFormatter) Normalize(values [][]byte) ([]string, error) {

	b64EncodednTSecurityDescriptor := make([]string, len(values))
	for i, b := range values {
		if utf8.Valid(b) {
			return nil, fmt.Errorf("ntSecurityDescriptor field should not contain a valid utf8 string")
		}
		b64EncodednTSecurityDescriptor[i] = base64.StdEncoding.EncodeToString(b)
	}

	// return as []string
	return b64EncodednTSecurityDescriptor, nil
}

// LDAPTimeFormatter handles Generalized-Time attributes such as whenCreated
// and whenChanged, normalizing them to RFC 3339 in UTC.
type LDAPTimeFormatter struct {
	Layout string
}

func (t LDAPTimeFormatter) Normalize(values [][]byte) ([]string, error) {
	result := make([]string, len(values))
	for i, b := range values {
		parsed, err := time.Parse(t.Layout, string(b))
		if err != nil {
			return nil, fmt.Errorf("failed to parse LDAP time %q: %w", string(b), err)
		}
		result[i] = parsed.UTC().Format(time.RFC3339)
	}
	return result, nil
}

type Base64Formatter struct {
	Layout string
}

func (t Base64Formatter) Normalize(values [][]byte) ([]string, error) {
	return EncodeBase64(values), nil
}

func (t Base64Formatter) Interpret(values [][]byte) (interface{}, error) {
	return values, nil
}
