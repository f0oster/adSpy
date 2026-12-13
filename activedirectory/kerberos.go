package activedirectory

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/f0oster/gokrb5/client"
	krb5config "github.com/f0oster/gokrb5/config"
	"github.com/f0oster/gokrb5/gssapi"
	"github.com/f0oster/gokrb5/keytab"
	"github.com/go-ldap/ldap/v3"
)

// TODO: this file duplicates the Kerberos bind in github.com/f0oster/gontsd
// (kerberos.go and ldap_client.go there), which the web server already uses.
// Centralize it so the poller and gontsd share one implementation.

// splitPrincipal resolves the Kerberos account name and realm from the
// configured username. Accepted forms are user@domain, DOMAIN\user and a
// bare user. An explicit realm always wins; without one the realm is taken
// from the UPN suffix.
func splitPrincipal(username, realm string) (string, string, error) {
	user := username
	if i := strings.LastIndex(username, "@"); i >= 0 {
		user = username[:i]
		if realm == "" {
			realm = username[i+1:]
		}
	} else if i := strings.Index(username, `\`); i >= 0 {
		user = username[i+1:]
	}

	if user == "" {
		return "", "", errors.New("username is empty")
	}
	if realm == "" {
		return "", "", fmt.Errorf("cannot determine the Kerberos realm for %q: use user@domain or set LDAP_REALM", username)
	}
	return user, strings.ToUpper(realm), nil
}

// newKerberosClient builds a Kerberos client that uses the domain controller
// as its KDC. The client's keys come from keytabFile when it is set and from
// password otherwise.
func newKerberosClient(user, realm, password, keytabFile, kdc string) (*client.Client, error) {
	if keytabFile == "" && password == "" {
		return nil, errors.New("no credentials configured: set LDAP_PASSWORD or LDAP_KEYTAB_FILE")
	}

	cfg, err := krb5config.NewFromString(fmt.Sprintf(`
[libdefaults]
  default_realm = %s
  udp_preference_limit = 1
[realms]
  %s = {
    kdc = %s
  }
`, realm, realm, kdc))
	if err != nil {
		return nil, fmt.Errorf("building Kerberos configuration: %w", err)
	}

	if keytabFile == "" {
		return client.NewWithPassword(user, realm, password, cfg), nil
	}

	kt, err := keytab.Load(keytabFile)
	if err != nil {
		return nil, fmt.Errorf("loading keytab: %w", err)
	}
	return client.NewWithKeytab(user, realm, kt, cfg), nil
}

// newTLSConfig returns the TLS configuration for the LDAPS connection. The
// server certificate is verified against serverName unless skipVerify is
// set. caFile, when set, replaces the system trust store with the PEM
// certificates it holds.
func newTLSConfig(serverName, caFile string, skipVerify bool) (*tls.Config, error) {
	tlsConfig := &tls.Config{
		ServerName:         serverName,
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: skipVerify,
	}
	if skipVerify || caFile == "" {
		return tlsConfig, nil
	}

	pem, err := os.ReadFile(caFile)
	if err != nil {
		return nil, fmt.Errorf("reading CA file: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("no certificates found in CA file %s", caFile)
	}
	tlsConfig.RootCAs = pool
	return tlsConfig, nil
}

// gssapiClient implements ldap.GSSAPIClient on top of gssapi.Initiator. It
// binds the Kerberos context to the TLS channel and negotiates no SASL
// security layer, because TLS already protects the connection.
type gssapiClient struct {
	krb5Client *client.Client
	bindings   *gssapi.ChannelBindings
	initiator  *gssapi.Initiator
	secCtx     *gssapi.SecurityContext
}

var _ ldap.GSSAPIClient = (*gssapiClient)(nil)

func (c *gssapiClient) InitSecContext(target string, token []byte) ([]byte, bool, error) {
	return c.InitSecContextWithOptions(target, token, nil)
}

func (c *gssapiClient) InitSecContextWithOptions(target string, token []byte, _ []int) ([]byte, bool, error) {
	if token == nil {
		initiator, err := gssapi.NewInitiator(c.krb5Client.Credentials, target,
			gssapi.WithTicketSource(c.krb5Client),
			gssapi.WithMutualAuth(),
			gssapi.WithChannelBindings(c.bindings),
		)
		if err != nil {
			return nil, false, fmt.Errorf("creating GSSAPI initiator: %w", err)
		}
		c.initiator = initiator

		apReq, err := initiator.Step(nil)
		if err != nil {
			return nil, false, fmt.Errorf("building AP-REQ: %w", err)
		}
		return apReq, true, nil
	}

	if c.initiator == nil {
		return nil, false, errors.New("server token received before the security context was initiated")
	}
	if _, err := c.initiator.Step(token); err != nil {
		return nil, false, fmt.Errorf("verifying AP-REP: %w", err)
	}
	secCtx, err := c.initiator.SecurityContext()
	if err != nil {
		return nil, false, err
	}
	c.secCtx = secCtx
	return nil, false, nil
}

func (c *gssapiClient) NegotiateSaslAuth(token []byte, authzid string) ([]byte, error) {
	if c.secCtx == nil {
		return nil, errors.New("security context not established")
	}

	offer, err := gssapi.ParseSASLServerToken(c.secCtx, token)
	if err != nil {
		return nil, fmt.Errorf("parsing SASL server offer: %w", err)
	}
	if !offer.SupportsLayer(gssapi.SASLSecurityNone) {
		return nil, fmt.Errorf("server does not offer a SASL bind without a security layer over TLS (offers %s)",
			gssapi.DescribeSASLLayers(offer.SupportedLayers))
	}

	return gssapi.BuildSASLClientToken(c.secCtx, gssapi.SASLClientResponse{
		ChosenLayer: gssapi.SASLSecurityNone,
		AuthzID:     authzid,
	})
}

func (c *gssapiClient) DeleteSecContext() error {
	var err error
	if c.secCtx != nil {
		err = c.secCtx.Close()
	}
	c.secCtx = nil
	c.initiator = nil
	return err
}
