// Package ldapconn owns adSpy's connection to a domain controller: LDAPS,
// a channel-bound Kerberos bind, and reconnecting when the connection is
// lost.
package ldapconn

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/f0oster/gokrb5/gssapi"
	"github.com/go-ldap/ldap/v3"
)

// Config describes how to reach and authenticate to a domain controller.
type Config struct {
	DCFQDN     string
	Username   string
	Realm      string // optional, defaults to the UPN suffix of Username
	Password   string
	KeytabFile string // optional, used instead of Password when set
	CAFile     string // optional PEM bundle, defaults to the system trust store
	SkipVerify bool
	// StartTLS connects on port 389 and upgrades the connection to TLS,
	// instead of using LDAPS on port 636. The same certificate checks and
	// the same channel-bound Kerberos bind apply.
	StartTLS bool
	// Timeout bounds each LDAP request. Zero means 60 seconds.
	Timeout time.Duration
}

// Client is an LDAP connection that is re-established when it is lost.
// It is safe for concurrent use.
type Client struct {
	cfg Config

	mu         sync.Mutex
	conn       *ldap.Conn
	generation int
	closed     bool
}

// Dial connects and binds to the domain controller.
func Dial(cfg Config) (*Client, error) {
	if cfg.Timeout == 0 {
		cfg.Timeout = 60 * time.Second
	}
	conn, err := connect(cfg)
	if err != nil {
		return nil, err
	}
	return &Client{cfg: cfg, conn: conn, generation: 1}, nil
}

// connect opens a TLS-protected LDAP connection (LDAPS, or StartTLS on port
// 389 when configured) and performs a Kerberos SASL/GSSAPI bind tied to the
// TLS channel (RFC 5929 tls-server-end-point).
func connect(cfg Config) (*ldap.Conn, error) {
	user, realm, err := splitPrincipal(cfg.Username, cfg.Realm)
	if err != nil {
		return nil, fmt.Errorf("invalid LDAP username: %w", err)
	}

	krb5Client, err := newKerberosClient(user, realm, cfg.Password, cfg.KeytabFile, cfg.DCFQDN)
	if err != nil {
		return nil, fmt.Errorf("setting up Kerberos: %w", err)
	}
	if err := krb5Client.Login(); err != nil {
		return nil, fmt.Errorf("obtaining a Kerberos TGT for %s@%s: %w", user, realm, err)
	}
	// The tickets are only needed for the bind.
	defer krb5Client.Destroy()

	if cfg.SkipVerify {
		slog.Warn("LDAP certificate verification is disabled (LDAP_TLS_SKIP_VERIFY)")
	}
	tlsConfig, err := newTLSConfig(cfg.DCFQDN, cfg.CAFile, cfg.SkipVerify)
	if err != nil {
		return nil, fmt.Errorf("setting up TLS: %w", err)
	}

	url := URL(cfg.DCFQDN, cfg.StartTLS)
	conn, err := ldap.DialURL(url, ldap.DialWithTLSConfig(tlsConfig))
	if err != nil {
		return nil, fmt.Errorf("connecting to %s: %w", url, err)
	}
	conn.SetTimeout(cfg.Timeout)
	if cfg.StartTLS {
		// Nothing is sent before this succeeds, so a server that cannot do
		// TLS is never spoken to in the clear.
		if err := conn.StartTLS(tlsConfig); err != nil {
			conn.Close()
			return nil, fmt.Errorf("starting TLS on %s: %w", url, err)
		}
	}

	tlsState, ok := conn.TLSConnectionState()
	if !ok {
		conn.Close()
		return nil, errors.New("reading the TLS state of the LDAP connection")
	}
	bindings, err := gssapi.NewTLSChannelBindingsFromState(&tlsState)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("building TLS channel bindings: %w", err)
	}

	gssClient := &gssapiClient{krb5Client: krb5Client, bindings: bindings}
	if err := conn.GSSAPIBind(gssClient, "ldap/"+cfg.DCFQDN, ""); err != nil {
		conn.Close()
		return nil, fmt.Errorf("binding to %s: %w", url, err)
	}

	res, err := conn.WhoAmI(nil)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("calling WhoAmI: %w", err)
	}
	slog.Info("authenticated to domain controller", "url", url, "identity", res.AuthzID)

	return conn, nil
}

// URL is the address used to reach a domain controller: LDAPS on port 636,
// or plain LDAP on port 389 when the connection is upgraded with StartTLS.
func URL(dcFQDN string, startTLS bool) string {
	if startTLS {
		return fmt.Sprintf("ldap://%s:389", dcFQDN)
	}
	return fmt.Sprintf("ldaps://%s:636", dcFQDN)
}

// Search runs a search. If the connection has been lost it is re-established
// and the search is retried once.
//
// A request that continues a paged search (one carrying a paging cookie) is
// not retried, because the cookie belongs to the lost connection. The caller
// gets the error and must restart the paged search from its first page.
func (c *Client) Search(req *ldap.SearchRequest) (*ldap.SearchResult, error) {
	conn, err := c.liveConn(nil)
	if err != nil {
		return nil, err
	}
	res, err := conn.Search(req)
	if err == nil || !connectionLost(conn, err) {
		return res, err
	}

	slog.Warn("LDAP connection lost, reconnecting", "error", err)
	conn, rerr := c.liveConn(conn)
	if rerr != nil {
		return nil, fmt.Errorf("%w (after: %v)", rerr, err)
	}
	if continuesPagedSearch(req) {
		return nil, fmt.Errorf("connection lost during a paged search: %w", err)
	}
	return conn.Search(req)
}

// Generation increases each time the connection is re-established. Callers
// use it to notice that state tied to a connection needs to be re-checked.
func (c *Client) Generation() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.generation
}

// Close closes the connection. The client cannot be used afterwards.
func (c *Client) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	c.closed = true
	c.conn.Close()
}

// liveConn returns the current connection, replacing it first if it is
// closing or is the connection the caller saw fail.
func (c *Client) liveConn(failed *ldap.Conn) (*ldap.Conn, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.closed {
		return nil, errors.New("LDAP client is closed")
	}
	if c.conn != failed && !c.conn.IsClosing() {
		return c.conn, nil
	}

	conn, err := connect(c.cfg)
	if err != nil {
		return nil, fmt.Errorf("reconnecting to LDAP server: %w", err)
	}
	c.conn.Close()
	c.conn = conn
	c.generation++
	return conn, nil
}

// connectionLost reports whether err means the connection itself is gone or
// no longer authenticated, rather than the request being at fault.
func connectionLost(conn *ldap.Conn, err error) bool {
	if conn.IsClosing() || ldap.IsErrorWithCode(err, ldap.ErrorNetwork) {
		return true
	}
	// AD answers a search on an unauthenticated connection with an
	// operations error carrying ERROR_DS_NOT_LOGGED_ON (0x4DC).
	return ldap.IsErrorWithCode(err, ldap.LDAPResultOperationsError) &&
		strings.Contains(strings.ToUpper(err.Error()), "000004DC")
}

func continuesPagedSearch(req *ldap.SearchRequest) bool {
	for _, control := range req.Controls {
		if paging, ok := control.(*ldap.ControlPaging); ok && len(paging.Cookie) > 0 {
			return true
		}
	}
	return false
}
