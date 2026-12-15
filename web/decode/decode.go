// Package decode explains attribute values that are stored as numbers but
// mean something else: bit flags and enumerations.
package decode

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"
)

type flag struct {
	bit  uint32
	name string
}

// https://learn.microsoft.com/en-us/troubleshoot/windows-server/active-directory/useraccountcontrol-manipulate-account-properties
var userAccountControlFlags = []flag{
	{0x00000001, "SCRIPT"},
	{0x00000002, "ACCOUNTDISABLE"},
	{0x00000008, "HOMEDIR_REQUIRED"},
	{0x00000010, "LOCKOUT"},
	{0x00000020, "PASSWD_NOTREQD"},
	{0x00000040, "PASSWD_CANT_CHANGE"},
	{0x00000080, "ENCRYPTED_TEXT_PWD_ALLOWED"},
	{0x00000100, "TEMP_DUPLICATE_ACCOUNT"},
	{0x00000200, "NORMAL_ACCOUNT"},
	{0x00000800, "INTERDOMAIN_TRUST_ACCOUNT"},
	{0x00001000, "WORKSTATION_TRUST_ACCOUNT"},
	{0x00002000, "SERVER_TRUST_ACCOUNT"},
	{0x00010000, "DONT_EXPIRE_PASSWORD"},
	{0x00020000, "MNS_LOGON_ACCOUNT"},
	{0x00040000, "SMARTCARD_REQUIRED"},
	{0x00080000, "TRUSTED_FOR_DELEGATION"},
	{0x00100000, "NOT_DELEGATED"},
	{0x00200000, "USE_DES_KEY_ONLY"},
	{0x00400000, "DONT_REQ_PREAUTH"},
	{0x00800000, "PASSWORD_EXPIRED"},
	{0x01000000, "TRUSTED_TO_AUTH_FOR_DELEGATION"},
	{0x04000000, "PARTIAL_SECRETS_ACCOUNT"},
}

// https://learn.microsoft.com/en-us/windows/win32/adschema/a-grouptype
var groupTypeFlags = []flag{
	{0x00000001, "SYSTEM_CREATED"},
	{0x00000002, "GLOBAL"},
	{0x00000004, "DOMAIN_LOCAL"},
	{0x00000008, "UNIVERSAL"},
	{0x00000010, "APP_BASIC"},
	{0x00000020, "APP_QUERY"},
	{0x80000000, "SECURITY"},
}

// https://learn.microsoft.com/en-us/windows/win32/adschema/a-samaccounttype
var samAccountTypes = map[uint32]string{
	0x00000000: "DOMAIN_OBJECT",
	0x10000000: "GROUP_OBJECT",
	0x10000001: "NON_SECURITY_GROUP_OBJECT",
	0x20000000: "ALIAS_OBJECT",
	0x20000001: "NON_SECURITY_ALIAS_OBJECT",
	0x30000000: "USER_OBJECT",
	0x30000001: "MACHINE_ACCOUNT",
	0x30000002: "TRUST_ACCOUNT",
	0x40000000: "APP_BASIC_GROUP",
	0x40000001: "APP_QUERY_GROUP",
}

// Value explains value if attribute is one this package knows. ok is false
// for any other attribute and for a value that is not a number.
func Value(attribute, value string) (decoded string, ok bool) {
	switch strings.ToLower(attribute) {
	case "useraccountcontrol", "msds-user-account-control-computed":
		return flags(value, userAccountControlFlags, "")
	case "grouptype":
		// A group without the security bit is a distribution group.
		decoded, ok := flags(value, groupTypeFlags, "")
		if ok && !strings.Contains(decoded, "SECURITY") {
			decoded = strings.TrimPrefix(decoded+" | DISTRIBUTION", " | ")
		}
		return decoded, ok
	case "ms-ds-consistencyguid":
		return guid(value)
	case "samaccounttype":
		n, ok := parse(value)
		if !ok {
			return "", false
		}
		if name, known := samAccountTypes[n]; known {
			return name, true
		}
		return fmt.Sprintf("0x%08X", n), true
	}
	return "", false
}

// guid reads a base64 value of 16 bytes as a GUID in the byte order the
// directory stores them in, which is how objectGUID is written.
func guid(value string) (string, bool) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(value, "base64:"))
	if err != nil || len(raw) != 16 {
		return "", false
	}
	return fmt.Sprintf("%08x-%04x-%04x-%x-%x",
		binary.LittleEndian.Uint32(raw[0:4]), binary.LittleEndian.Uint16(raw[4:6]),
		binary.LittleEndian.Uint16(raw[6:8]), raw[8:10], raw[10:16]), true
}

// Values explains every value of an attribute. It returns nil when there is
// nothing to explain.
func Values(attribute string, values []string) []string {
	var decoded []string
	for i, value := range values {
		text, ok := Value(attribute, value)
		if !ok {
			return nil
		}
		if decoded == nil {
			decoded = make([]string, len(values))
		}
		decoded[i] = text
	}
	return decoded
}

// parse reads a number the way the directory writes 32-bit values: as a
// signed decimal, so a value with the top bit set is negative.
func parse(value string) (uint32, bool) {
	n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	if err != nil || n < -1<<31 || n > 1<<32-1 {
		return 0, false
	}
	return uint32(n), true
}

// flags names the bits set in value. Bits without a name are shown in hex.
func flags(value string, known []flag, empty string) (string, bool) {
	n, ok := parse(value)
	if !ok {
		return "", false
	}
	var names []string
	for _, f := range known {
		if n&f.bit != 0 {
			names = append(names, f.name)
			n &^= f.bit
		}
	}
	if n != 0 {
		names = append(names, fmt.Sprintf("0x%X", n))
	}
	if len(names) == 0 {
		return empty, empty != ""
	}
	return strings.Join(names, " | "), true
}
