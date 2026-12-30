// Package directory reads computers and accounts from Active Directory over
// LDAP. It never writes.
package directory

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strings"
	"time"

	"github.com/go-ldap/ldap/v3"

	"github.com/Keller-EC/HyperVHound/internal/auth"
)

// Errors that need different advice.
var (
	ErrLoginFailed     = errors.New("login failed")
	ErrSigningRequired = errors.New("the domain controller requires LDAP signing, which works only over LDAPS or StartTLS")
)

// Ways to connect, in the order in which SchemeAuto tries them.
const (
	SchemeAuto     = "auto"
	SchemeLDAPS    = "ldaps"
	SchemeStartTLS = "starttls"
	SchemeLDAP     = "ldap"
)

// Schemes lists the valid values of Options.Scheme.
var Schemes = []string{SchemeAuto, SchemeLDAPS, SchemeStartTLS, SchemeLDAP}

const requestTimeout = 30 * time.Second

// Options tells where and how to connect.
type Options struct {
	Servers        []string
	Scheme         string
	Credentials    auth.Credentials
	ConnectTimeout time.Duration
}

// Client is a connection to one domain controller.
type Client struct {
	conn    *ldap.Conn
	scheme  string
	baseDN  string
	domain  string
	netBIOS string
}

// Connect logs in to the first server that answers. A rejected password ends
// the search at once, because every attempt counts towards a lockout.
func Connect(ctx context.Context, opts Options) (*Client, error) {
	schemes := []string{opts.Scheme}
	if opts.Scheme == SchemeAuto {
		schemes = []string{SchemeLDAPS, SchemeStartTLS, SchemeLDAP}
	}
	var errs []error
	for _, server := range opts.Servers {
		for _, scheme := range schemes {
			c, err := connect(ctx, server, scheme, opts)
			if err == nil {
				return c, nil
			}
			err = fmt.Errorf("%s://%s: %w", scheme, server, err)
			if errors.Is(err, ErrLoginFailed) {
				return nil, err
			}
			errs = append(errs, err)
		}
	}
	if len(errs) == 0 {
		return nil, errors.New("no domain controller to connect to")
	}
	return nil, errors.Join(errs...)
}

func connect(ctx context.Context, server, scheme string, opts Options) (*Client, error) {
	c, err := open(ctx, server, scheme, opts.ConnectTimeout)
	if err != nil {
		return nil, err
	}
	err = classifyLogin(c.conn.NTLMBind("", opts.Credentials.Username, string(opts.Credentials.Password)))
	if err == nil {
		c.conn.SetTimeout(requestTimeout)
		err = c.readDomain()
	}
	if err != nil {
		_ = c.Close()
		return nil, err
	}
	return c, nil
}

func open(ctx context.Context, server, scheme string, timeout time.Duration) (*Client, error) {
	port := ldap.DefaultLdapPort
	if scheme == SchemeLDAPS {
		port = ldap.DefaultLdapsPort
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	raw, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(server, port))
	if err != nil {
		return nil, err
	}

	// Certificates of domain controllers come from a private CA that this
	// computer usually does not know. The login is NTLM on every scheme, so
	// the server never gets the password itself.
	config := &tls.Config{ServerName: server, InsecureSkipVerify: true}
	if scheme == SchemeLDAPS {
		secure := tls.Client(raw, config)
		if err := secure.HandshakeContext(ctx); err != nil {
			_ = raw.Close()
			return nil, fmt.Errorf("start TLS: %w", err)
		}
		raw = secure
	}
	conn := ldap.NewConn(raw, scheme == SchemeLDAPS)
	conn.SetTimeout(timeout)
	conn.Start()
	if scheme == SchemeStartTLS {
		if err := conn.StartTLS(config); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("start TLS: %w", plain(err))
		}
	}
	return &Client{conn: conn, scheme: scheme}, nil
}

// SEC_E_BAD_BINDINGS: the account is fine, but the server wants the login to
// be tied to the TLS connection, which go-ldap cannot do for NTLM.
const badBindings = "80090346"

func classifyLogin(err error) error {
	switch {
	case err == nil:
		return nil
	case ldap.IsErrorWithCode(err, ldap.LDAPResultStrongAuthRequired):
		return fmt.Errorf("%w: %w", ErrSigningRequired, plain(err))
	case strings.Contains(err.Error(), badBindings):
		return fmt.Errorf("the domain controller requires LDAP channel binding, which is not supported: %w", plain(err))
	case ldap.IsErrorWithCode(err, ldap.LDAPResultInvalidCredentials):
		if reason := rejection(err); reason != "" {
			return fmt.Errorf("%w: %s: %w", ErrLoginFailed, reason, plain(err))
		}
		return fmt.Errorf("%w: %w", ErrLoginFailed, plain(err))
	}
	return fmt.Errorf("log in: %w", plain(err))
}

// The error text of Active Directory ends with a Windows error code, for
// example "AcceptSecurityContext error, data 775, v4f7c".
var rejectionCode = regexp.MustCompile(`\bdata ([0-9a-f]+)\b`)

func rejection(err error) string {
	m := rejectionCode.FindStringSubmatch(err.Error())
	if m == nil {
		return ""
	}
	switch m[1] {
	case "52f": // ERROR_ACCOUNT_RESTRICTION
		return "the account is restricted, members of Protected Users cannot use NTLM"
	case "530": // ERROR_INVALID_LOGON_HOURS
		return "the account may not log in at this time"
	case "532": // ERROR_PASSWORD_EXPIRED
		return "the password has expired"
	case "533": // ERROR_ACCOUNT_DISABLED
		return "the account is disabled"
	case "701": // ERROR_ACCOUNT_EXPIRED
		return "the account has expired"
	case "773": // ERROR_PASSWORD_MUST_CHANGE
		return "the password must be changed first"
	case "775": // ERROR_ACCOUNT_LOCKED_OUT
		return "the account is locked"
	}
	return ""
}

// plain removes the zero byte that Active Directory puts at the end of its
// error messages. Terminals and grep take the output for binary data.
func plain(err error) error {
	return errors.New(strings.TrimRight(err.Error(), "\x00 "))
}

func (c *Client) readDomain() error {
	root, err := c.conn.Search(ldap.NewSearchRequest("", ldap.ScopeBaseObject, ldap.NeverDerefAliases, 0, 0, false,
		"(objectClass=*)", []string{"defaultNamingContext", "configurationNamingContext"}, nil))
	if err != nil {
		return fmt.Errorf("read the root entry: %w", plain(err))
	}
	if len(root.Entries) != 1 || root.Entries[0].GetAttributeValue("defaultNamingContext") == "" {
		return errors.New("the server is not a domain controller")
	}
	c.baseDN = root.Entries[0].GetAttributeValue("defaultNamingContext")
	partitions, err := c.conn.Search(ldap.NewSearchRequest(
		"CN=Partitions,"+root.Entries[0].GetAttributeValue("configurationNamingContext"),
		ldap.ScopeSingleLevel, ldap.NeverDerefAliases, 0, 0, false,
		"(nCName="+ldap.EscapeFilter(c.baseDN)+")", []string{"nETBIOSName", "dnsRoot"}, nil))
	if err != nil {
		return fmt.Errorf("read the domain name: %w", plain(err))
	}
	if len(partitions.Entries) != 1 {
		return fmt.Errorf("read the domain name: expected one entry, got %d", len(partitions.Entries))
	}
	c.netBIOS = partitions.Entries[0].GetAttributeValue("nETBIOSName")
	c.domain = strings.ToLower(partitions.Entries[0].GetAttributeValue("dnsRoot"))
	return nil
}

// Close ends the connection.
func (c *Client) Close() error { return c.conn.Close() }

// Scheme tells which way of connecting worked.
func (c *Client) Scheme() string { return c.scheme }

// Domain is the DNS name of the domain in lower case.
func (c *Client) Domain() string { return c.domain }

// NetBIOS is the short name of the domain.
func (c *Client) NetBIOS() string { return c.netBIOS }

// FindControllers looks up the domain controllers of a domain in DNS.
func FindControllers(ctx context.Context, domain string) ([]string, error) {
	_, records, err := net.DefaultResolver.LookupSRV(ctx, "ldap", "tcp", "dc._msdcs."+domain)
	if err != nil {
		return nil, fmt.Errorf("find domain controllers: %w", err)
	}
	var servers []string
	for _, r := range records {
		servers = append(servers, strings.TrimSuffix(r.Target, "."))
	}
	return servers, nil
}
