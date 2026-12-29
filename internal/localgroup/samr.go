package localgroup

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/oiweiwei/go-msrpc/dcerpc"
	"github.com/oiweiwei/go-msrpc/msrpc/dtyp"
	_ "github.com/oiweiwei/go-msrpc/msrpc/erref/ntstatus" // names for SAMR status codes
	"github.com/oiweiwei/go-msrpc/msrpc/samr/samr/v1"

	"github.com/Keller-EC/HyperVHound/internal/auth"
	"github.com/Keller-EC/HyperVHound/internal/model"
)

// Access rights from [MS-SAMR] 2.2.1, read-only and as few as possible.
const (
	serverConnect          = 0x00000001
	serverEnumerateDomains = 0x00000010
	serverLookupDomain     = 0x00000020
	domainLookup           = 0x00000200
	aliasListMembers       = 0x00000004
)

const (
	smbPort     = "445"
	callTimeout = 30 * time.Second
)

// ReadSAMR reads the group over the SAMR protocol. Member servers offer it only
// on a named pipe, so TCP port 445 must be open.
func ReadSAMR(ctx context.Context, host string, creds auth.Credentials, connectTimeout time.Duration) (members []model.Principal, err error) {
	defer func() {
		if p := recover(); p != nil {
			members, err = nil, fmt.Errorf("decode answer: panic: %v", p)
		}
	}()

	probe, err := (&net.Dialer{Timeout: connectTimeout}).DialContext(ctx, "tcp", net.JoinHostPort(host, smbPort))
	if err != nil {
		return nil, err
	}
	_ = probe.Close()

	ctx = auth.WithDeadline(ctx, creds.SecurityContext())
	conn, err := dcerpc.Dial(ctx, host, dcerpc.WithEndpoint("ncacn_np:[samr]"), creds.SMBOption(), dcerpc.WithTimeout(callTimeout))
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	client, err := samr.NewSamrClient(ctx, conn, dcerpc.WithSeal(), dcerpc.WithTargetName("host/"+host))
	if err != nil {
		return nil, fmt.Errorf("log in: %w", err)
	}

	server, err := client.Connect(ctx, &samr.ConnectRequest{DesiredAccess: serverConnect | serverEnumerateDomains | serverLookupDomain})
	if err != nil {
		return nil, fmt.Errorf("open server: %w", err)
	}
	machine, err := machineSID(ctx, client, server.Server)
	if err != nil {
		return nil, err
	}
	builtin := new(dtyp.SID)
	if err := builtin.Parse(builtinDomain); err != nil {
		return nil, fmt.Errorf("parse %s: %w", builtinDomain, err)
	}
	domain, err := client.OpenDomain(ctx, &samr.OpenDomainRequest{Server: server.Server, DesiredAccess: domainLookup, DomainID: builtin})
	if err != nil {
		return nil, fmt.Errorf("open domain %s: %w", builtinDomain, err)
	}
	group, err := client.OpenAlias(ctx, &samr.OpenAliasRequest{Domain: domain.Domain, DesiredAccess: aliasListMembers, AliasID: hyperVAdminRID})
	if err != nil {
		return nil, fmt.Errorf("open group %s-%d: %w", builtinDomain, hyperVAdminRID, err)
	}
	list, err := client.GetMembersInAlias(ctx, &samr.GetMembersInAliasRequest{AliasHandle: group.AliasHandle})
	if err != nil {
		return nil, fmt.Errorf("list members: %w", err)
	}
	if list.Members == nil {
		return nil, errors.New("list members: empty answer")
	}
	var sids []string
	for _, m := range list.Members.SIDs {
		if m != nil && m.SIDPointer != nil {
			sids = append(sids, m.SIDPointer.String())
		}
	}
	return principals(sids, machine), nil
}

// machineSID returns the SID that all local accounts of the host start with.
func machineSID(ctx context.Context, client samr.SamrClient, server *samr.Handle) (string, error) {
	domains, err := client.EnumerateDomainsInSAMServer(ctx, &samr.EnumerateDomainsInSAMServerRequest{
		Server: server, PreferredMaximumLength: 4096,
	})
	if err != nil {
		return "", fmt.Errorf("list domains: %w", err)
	}
	if domains.Buffer != nil {
		for _, d := range domains.Buffer.Buffer {
			if d == nil || d.Name == nil {
				continue
			}
			found, err := client.LookupDomainInSAMServer(ctx, &samr.LookupDomainInSAMServerRequest{
				Server: server, Name: &dtyp.UnicodeString{Buffer: d.Name.Buffer},
			})
			if err != nil {
				return "", fmt.Errorf("look up domain: %w", err)
			}
			if sid := found.DomainID.String(); sid != builtinDomain {
				return sid, nil
			}
		}
	}
	return "", errors.New("the host did not tell its own SID")
}

func principals(sids []string, machine string) []model.Principal {
	members := make([]model.Principal, 0, len(sids))
	for _, sid := range sids {
		members = append(members, model.Principal{SID: sid, Local: strings.HasPrefix(sid, machine+"-")})
	}
	return members
}
