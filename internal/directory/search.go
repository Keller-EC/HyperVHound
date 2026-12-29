package directory

import (
	"encoding/binary"
	"fmt"
	"slices"
	"strings"

	"github.com/go-ldap/ldap/v3"
)

const (
	pageSize = 500
	// Names per request. A filter with thousands of conditions is rejected.
	batchSize = 100
)

// Records that Windows creates below a computer.
const (
	hostRecord  = "Microsoft Hyper-V"
	guestRecord = "Windows Virtual Machine"
)

const accountDisabled = 0x2 // userAccountControl

// Computer is a computer account.
type Computer struct {
	DN  string
	SID string
	// Name is the account name without the dollar sign.
	Name     string
	DNSName  string
	Disabled bool
}

func (c *Client) search(filter string, attributes ...string) ([]*ldap.Entry, error) {
	result, err := c.conn.SearchWithPaging(ldap.NewSearchRequest(c.baseDN, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases,
		0, 0, false, filter, attributes, nil), pageSize)
	if err != nil {
		return nil, plain(err)
	}
	return result.Entries, nil
}

// searchAny finds objects of a class that meet at least one condition.
func (c *Client) searchAny(class string, conditions []string, attributes ...string) ([]*ldap.Entry, error) {
	var entries []*ldap.Entry
	for batch := range slices.Chunk(conditions, batchSize) {
		found, err := c.search("(&"+class+"(|"+strings.Join(batch, "")+"))", attributes...)
		if err != nil {
			return nil, err
		}
		entries = append(entries, found...)
	}
	return entries, nil
}

func equals(attribute, value string) string {
	return "(" + attribute + "=" + ldap.EscapeFilter(value) + ")"
}

func (c *Client) computers(conditions []string) ([]Computer, error) {
	entries, err := c.searchAny("(objectCategory=computer)", conditions, "sAMAccountName", "dNSHostName", "objectSid", "userAccountControl")
	if err != nil {
		return nil, fmt.Errorf("search computers: %w", err)
	}
	var computers []Computer
	seen := map[string]bool{}
	for _, e := range entries {
		sid, err := formatSID(e.GetRawAttributeValue("objectSid"))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.DN, err)
		}
		// One computer can match conditions of two batches.
		if seen[sid] {
			continue
		}
		seen[sid] = true
		var flags int64
		if _, err := fmt.Sscan(e.GetAttributeValue("userAccountControl"), &flags); err != nil {
			return nil, fmt.Errorf("%s: read userAccountControl: %w", e.DN, err)
		}
		computers = append(computers, Computer{
			DN:       e.DN,
			SID:      sid,
			Name:     strings.TrimSuffix(e.GetAttributeValue("sAMAccountName"), "$"),
			DNSName:  e.GetAttributeValue("dNSHostName"),
			Disabled: flags&accountDisabled != 0,
		})
	}
	return computers, nil
}

// Computers finds computers by their full DNS names or by account names
// without the dollar sign.
func (c *Client) Computers(dnsNames, accountNames []string) ([]Computer, error) {
	var conditions []string
	for _, name := range dnsNames {
		conditions = append(conditions, equals("dNSHostName", name))
	}
	for _, name := range accountNames {
		conditions = append(conditions, equals("sAMAccountName", name+"$"))
	}
	return c.computers(conditions)
}

// HyperVHosts finds the computers on which Hyper-V has registered itself.
// The record stays when the role is removed or the server is gone.
func (c *Client) HyperVHosts() ([]Computer, error) {
	records, err := c.search("(&(objectClass=serviceConnectionPoint)"+equals("cn", hostRecord)+")", "cn")
	if err != nil {
		return nil, fmt.Errorf("search Hyper-V hosts: %w", err)
	}
	var conditions []string
	for _, r := range records {
		if _, parent, ok := strings.Cut(r.DN, ","); ok {
			conditions = append(conditions, equals("distinguishedName", parent))
		}
	}
	return c.computers(conditions)
}

// HaveGuestRecord tells which of the computers, by DN, registered themselves
// as a Hyper-V guest. Only the computer itself and administrators of the
// domain can create that record.
func (c *Client) HaveGuestRecord(computers []Computer) (map[string]bool, error) {
	var conditions []string
	for _, computer := range computers {
		conditions = append(conditions, equals("distinguishedName", "CN="+guestRecord+","+computer.DN))
	}
	records, err := c.searchAny("(objectClass=serviceConnectionPoint)", conditions, "cn")
	if err != nil {
		return nil, fmt.Errorf("search guest records: %w", err)
	}
	parents := map[string]bool{}
	for _, r := range records {
		_, parent, _ := strings.Cut(r.DN, ",")
		parents[strings.ToLower(parent)] = true
	}
	found := map[string]bool{}
	for _, computer := range computers {
		found[computer.DN] = parents[strings.ToLower(computer.DN)]
	}
	return found, nil
}

// AccountSIDs finds users, groups and computers by account name. The keys of
// the result are in lower case.
func (c *Client) AccountSIDs(names []string) (map[string]string, error) {
	var conditions []string
	for _, name := range names {
		conditions = append(conditions, equals("sAMAccountName", name))
	}
	entries, err := c.searchAny("(objectSid=*)", conditions, "sAMAccountName", "objectSid")
	if err != nil {
		return nil, fmt.Errorf("search accounts: %w", err)
	}
	sids := map[string]string{}
	for _, e := range entries {
		sid, err := formatSID(e.GetRawAttributeValue("objectSid"))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.DN, err)
		}
		sids[strings.ToLower(e.GetAttributeValue("sAMAccountName"))] = sid
	}
	return sids, nil
}

// formatSID decodes the binary form from [MS-DTYP] 2.4.2.2.
func formatSID(b []byte) (string, error) {
	if len(b) < 8 || b[0] != 1 || len(b) != 8+4*int(b[1]) {
		return "", fmt.Errorf("invalid SID %x", b)
	}
	authority := binary.BigEndian.Uint64(append([]byte{0, 0}, b[2:8]...))
	sid := fmt.Sprintf("S-1-%d", authority)
	for part := range slices.Chunk(b[8:], 4) {
		sid += fmt.Sprintf("-%d", binary.LittleEndian.Uint32(part))
	}
	return sid, nil
}
