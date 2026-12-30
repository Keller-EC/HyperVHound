package localgroup

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/Keller-EC/HyperVHound/internal/model"
	"github.com/Keller-EC/HyperVHound/internal/wmi"
)

const namespace = `root\cimv2`

// A reference to a member, for example
// \\HV01\root\cimv2:Win32_Group.Domain="CONTOSO",Name="HyperV-Operators"
var memberPattern = regexp.MustCompile(`:(Win32_\w+)\.Domain="((?:[^"\\]|\\.)*)",Name="((?:[^"\\]|\\.)*)"$`)

var (
	escaper   = strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	unescaper = strings.NewReplacer(`\\`, `\`, `\"`, `"`)
)

func readWMI(ctx context.Context, q Querier) ([]model.Principal, error) {
	// Without LocalAccount the host would go through the groups of its domain.
	groups, err := q.Query(ctx, namespace, fmt.Sprintf(
		`SELECT Domain, Name FROM Win32_Group WHERE LocalAccount = TRUE AND SID = "%s-%d"`, builtinDomain, hyperVAdminRID))
	if err != nil {
		return nil, fmt.Errorf("find group: %w", err)
	}
	if len(groups) != 1 {
		return nil, fmt.Errorf("find group: expected one, got %d", len(groups))
	}
	domain, _ := groups[0].String("Domain")
	name, _ := groups[0].String("Name")
	if domain == "" || name == "" {
		return nil, errors.New("find group: the name is empty")
	}
	path := fmt.Sprintf(`Win32_Group.Domain="%s",Name="%s"`, escaper.Replace(domain), escaper.Replace(name))
	rows, err := q.Query(ctx, namespace, fmt.Sprintf(
		`SELECT PartComponent FROM Win32_GroupUser WHERE GroupComponent = "%s"`, escaper.Replace(path)))
	if err != nil {
		return nil, fmt.Errorf("list members: %w", err)
	}

	members := make([]model.Principal, 0, len(rows))
	for _, row := range rows {
		ref, _ := row.String("PartComponent")
		m := memberPattern.FindStringSubmatch(ref)
		if m == nil {
			return nil, fmt.Errorf("list members: unexpected reference %q", ref)
		}
		class, memberDomain, memberName := m[1], m[2], m[3]
		p := model.Principal{Name: wmi.CleanText(unescaper.Replace(memberDomain) + `\` + unescaper.Replace(memberName))}
		// The host knows the SIDs of its own accounts and of well-known groups.
		// For domain accounts this query returns nothing.
		found, err := q.Query(ctx, namespace, fmt.Sprintf(
			`SELECT SID FROM %s WHERE Domain = "%s" AND Name = "%s"`, class, memberDomain, memberName))
		if err != nil {
			return nil, fmt.Errorf("look up %s: %w", p.Name, err)
		}
		if len(found) == 1 {
			sid, _ := found[0].String("SID")
			p.SID = wmi.CleanText(sid)
			p.Local = strings.EqualFold(memberDomain, escaper.Replace(domain)) && class != "Win32_SystemAccount"
		}
		members = append(members, p)
	}
	return members, nil
}
