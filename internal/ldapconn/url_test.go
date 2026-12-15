package ldapconn

import "testing"

func TestURL(t *testing.T) {
	if got := URL("dc1.example.com", false); got != "ldaps://dc1.example.com:636" {
		t.Errorf("LDAPS: got %q", got)
	}
	if got := URL("dc1.example.com", true); got != "ldap://dc1.example.com:389" {
		t.Errorf("StartTLS: got %q", got)
	}
}
