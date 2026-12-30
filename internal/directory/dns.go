package directory

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/go-ldap/ldap/v3"
)

// LookupHost returns the addresses of a host. The DNS zone of a domain is
// normally stored in the directory. It is read there first, because a computer
// outside the domain often uses a DNS server that does not know the zone.
func (c *Client) LookupHost(ctx context.Context, name string) ([]string, error) {
	if net.ParseIP(name) != nil {
		return []string{name}, nil
	}
	full := strings.TrimSuffix(name, ".")
	if !strings.Contains(full, ".") {
		full += "." + c.domain
	}
	addresses, zoneErr := c.lookupZone(full)
	if len(addresses) > 0 {
		return addresses, nil
	}
	addresses, err := net.DefaultResolver.LookupHost(ctx, name)
	if err != nil {
		return nil, errors.Join(zoneErr, err)
	}
	return addresses, nil
}

func (c *Client) lookupZone(name string) ([]string, error) {
	host, zone, _ := strings.Cut(name, ".")
	dn := fmt.Sprintf("DC=%s,DC=%s,CN=MicrosoftDNS,DC=DomainDnsZones,%s", ldap.EscapeDN(host), ldap.EscapeDN(zone), c.baseDN)
	result, err := c.conn.Search(ldap.NewSearchRequest(dn, ldap.ScopeBaseObject, ldap.NeverDerefAliases, 0, 0, false,
		"(&(objectClass=dnsNode)(!(dNSTombstoned=TRUE)))", []string{"dnsRecord"}, nil))
	if ldap.IsErrorWithCode(err, ldap.LDAPResultNoSuchObject) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the DNS record of %s: %w", name, plain(err))
	}
	var addresses []string
	for _, e := range result.Entries {
		for _, record := range e.GetRawAttributeValues("dnsRecord") {
			if ip := parseARecord(record); ip != nil {
				addresses = append(addresses, ip.String())
			}
		}
	}
	return addresses, nil
}

// parseARecord returns nil for records of other types. The layout is in
// [MS-DNSP] 2.3.2.2: the length and the type of the data, 20 more bytes of
// header, then the data.
func parseARecord(b []byte) net.IP {
	const header, typeA = 24, 1
	if len(b) != header+net.IPv4len ||
		binary.LittleEndian.Uint16(b) != net.IPv4len || binary.LittleEndian.Uint16(b[2:]) != typeA {
		return nil
	}
	return net.IP(b[header:])
}
