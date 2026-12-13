package activedirectory

import "testing"

func TestSplitPrincipal(t *testing.T) {
	tests := []struct {
		name      string
		username  string
		realm     string
		wantUser  string
		wantRealm string
		wantErr   bool
	}{
		{name: "upn", username: "svc-ldap@lab.dc.com", wantUser: "svc-ldap", wantRealm: "LAB.DC.COM"},
		{name: "upn with explicit realm", username: "svc-ldap@alias.com", realm: "lab.dc.com", wantUser: "svc-ldap", wantRealm: "LAB.DC.COM"},
		{name: "down-level with realm", username: `LAB\svc-ldap`, realm: "LAB.DC.COM", wantUser: "svc-ldap", wantRealm: "LAB.DC.COM"},
		{name: "bare with realm", username: "svc-ldap", realm: "LAB.DC.COM", wantUser: "svc-ldap", wantRealm: "LAB.DC.COM"},
		{name: "down-level without realm", username: `LAB\svc-ldap`, wantErr: true},
		{name: "bare without realm", username: "svc-ldap", wantErr: true},
		{name: "empty user", username: "@lab.dc.com", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			user, realm, err := splitPrincipal(tt.username, tt.realm)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if err != nil {
				return
			}
			if user != tt.wantUser || realm != tt.wantRealm {
				t.Errorf("got %s@%s, want %s@%s", user, realm, tt.wantUser, tt.wantRealm)
			}
		})
	}
}
