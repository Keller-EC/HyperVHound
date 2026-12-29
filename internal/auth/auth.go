// Package auth holds the account used to log in to remote hosts.
package auth

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"github.com/oiweiwei/go-msrpc/dcerpc"
	"github.com/oiweiwei/go-msrpc/smb2"
	"github.com/oiweiwei/go-msrpc/ssp"
	"github.com/oiweiwei/go-msrpc/ssp/credential"
	"github.com/oiweiwei/go-msrpc/ssp/gssapi"
)

const redacted = "[redacted]"

// Secret is a string that is hidden when printed, logged or encoded.
type Secret string

func (Secret) String() string               { return redacted }
func (Secret) GoString() string             { return redacted }
func (Secret) LogValue() slog.Value         { return slog.StringValue(redacted) }
func (Secret) MarshalText() ([]byte, error) { return []byte(redacted), nil }

// Credentials is an account with a password.
type Credentials struct {
	Username string
	Password Secret
}

// NewCredentials joins the user name with the domain. The name may already
// contain a domain: CONTOSO\user or user@contoso.local.
func NewCredentials(username, domain string, password Secret) (Credentials, error) {
	switch qualified := strings.ContainsAny(username, `\@`); {
	case username == "":
		return Credentials{}, errors.New("user name is empty")
	case qualified && domain != "":
		return Credentials{}, errors.New("the domain is given twice, in the user name and separately")
	case !qualified && domain == "":
		return Credentials{}, errors.New(`user name needs a domain or a host, for example CONTOSO\user`)
	case !qualified:
		username = domain + `\` + username
	}
	return Credentials{Username: username, Password: password}, nil
}

// DNSDomain returns the domain of the account if it is a DNS name. A short
// name like CONTOSO cannot be used to find a domain controller.
func (c Credentials) DNSDomain() string {
	domain, _, ok := strings.Cut(c.Username, `\`)
	if !ok {
		_, domain, _ = strings.Cut(c.Username, "@")
	}
	if !strings.Contains(domain, ".") {
		return ""
	}
	return domain
}

// SMBOption makes RPC over named pipes log in to SMB with this account.
func (c Credentials) SMBOption() dcerpc.Option {
	return dcerpc.WithSMBDialer(smb2.NewDialer(smb2.WithSign(), smb2.WithSecurity(c.options()...)))
}

// SecurityContext returns the state of one RPC login. Every call on that
// connection needs the same context, another connection needs a new one.
func (c Credentials) SecurityContext() context.Context {
	return gssapi.NewSecurityContext(context.Background(), c.options()...)
}

func (c Credentials) options() []gssapi.ContextOption {
	return []gssapi.ContextOption{
		gssapi.WithCredential(credential.NewFromPassword(c.Username, string(c.Password))),
		gssapi.WithMechanismFactory(ssp.SPNEGO),
		gssapi.WithMechanismFactory(ssp.NTLM),
	}
}
