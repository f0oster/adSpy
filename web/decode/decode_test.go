package decode

import (
	"reflect"
	"testing"
)

func TestValue(t *testing.T) {
	tests := []struct {
		attribute, value, want string
		ok                     bool
	}{
		{"userAccountControl", "512", "NORMAL_ACCOUNT", true},
		{"userAccountControl", "514", "ACCOUNTDISABLE | NORMAL_ACCOUNT", true},
		{"userAccountControl", "66048", "NORMAL_ACCOUNT | DONT_EXPIRE_PASSWORD", true},
		{"userAccountControl", "4096", "WORKSTATION_TRUST_ACCOUNT", true},
		{"userAccountControl", "532480", "SERVER_TRUST_ACCOUNT | TRUSTED_FOR_DELEGATION", true},
		{"USERACCOUNTCONTROL", "512", "NORMAL_ACCOUNT", true},
		{"userAccountControl", "536871424", "NORMAL_ACCOUNT | 0x20000000", true}, // unnamed bit kept
		{"userAccountControl", "abc", "", false},

		{"groupType", "-2147483646", "GLOBAL | SECURITY", true},
		{"groupType", "-2147483644", "DOMAIN_LOCAL | SECURITY", true},
		{"groupType", "-2147483640", "UNIVERSAL | SECURITY", true},
		{"groupType", "-2147483643", "SYSTEM_CREATED | DOMAIN_LOCAL | SECURITY", true},
		{"groupType", "2", "GLOBAL | DISTRIBUTION", true},
		{"groupType", "8", "UNIVERSAL | DISTRIBUTION", true},

		{"sAMAccountType", "805306368", "USER_OBJECT", true},
		{"sAMAccountType", "805306369", "MACHINE_ACCOUNT", true},
		{"sAMAccountType", "268435456", "GROUP_OBJECT", true},
		{"sAMAccountType", "536870912", "ALIAS_OBJECT", true},
		{"sAMAccountType", "12345", "0x00003039", true},

		{"description", "512", "", false},
	}
	for _, tt := range tests {
		got, ok := Value(tt.attribute, tt.value)
		if got != tt.want || ok != tt.ok {
			t.Errorf("Value(%q, %q) = (%q, %v), want (%q, %v)", tt.attribute, tt.value, got, ok, tt.want, tt.ok)
		}
	}
}

func TestValues(t *testing.T) {
	if got := Values("userAccountControl", []string{"512", "514"}); !reflect.DeepEqual(got,
		[]string{"NORMAL_ACCOUNT", "ACCOUNTDISABLE | NORMAL_ACCOUNT"}) {
		t.Errorf("got %v", got)
	}
	if got := Values("description", []string{"512"}); got != nil {
		t.Errorf("an attribute without a decoder should give nil, got %v", got)
	}
	if got := Values("userAccountControl", nil); got != nil {
		t.Errorf("no values should give nil, got %v", got)
	}
}

func TestValue_ConsistencyGuid(t *testing.T) {
	// The bytes of objectGUID b964503f-6d7f-4d35-bbc3-b7403374cd24.
	got, ok := Value("mS-DS-ConsistencyGuid", "P1BkuX9tNU27w7dAM3TNJA==")
	if !ok || got != "b964503f-6d7f-4d35-bbc3-b7403374cd24" {
		t.Errorf("got %q (%v)", got, ok)
	}
	if _, ok := Value("mS-DS-ConsistencyGuid", "base64:AAEC"); ok {
		t.Error("a value that is not 16 bytes was decoded as a GUID")
	}
}
